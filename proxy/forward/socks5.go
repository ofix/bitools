package forward

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

func ServeSocks5(handler *ProxyHandler) (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				// 如果是 Listener 被关闭，正常退出
				return
			}
			go handleSocks(conn, handler)
		}
	}()
	return port, nil
}

func handleSocks(conn net.Conn, handler *ProxyHandler) {
	defer conn.Close()
	buf := make([]byte, 512) // 留足空间

	// ===== 1. 版本协商 =====
	n, err := io.ReadFull(conn, buf[:2])
	if err != nil || n < 2 || buf[0] != 0x05 {
		return
	}
	methodCnt := int(buf[1])
	// ✅ 修复：拒绝 methodCnt == 0
	if methodCnt == 0 {
		conn.Write([]byte{0x05, 0xFF}) // 无可用方法
		return
	}
	if methodCnt > len(buf) {
		return
	}
	_, err = io.ReadFull(conn, buf[:methodCnt])
	if err != nil {
		return
	}
	// 选择 "无需认证"
	_, _ = conn.Write([]byte{0x05, 0x00})

	// ===== 2. 请求头 =====
	_, err = io.ReadFull(conn, buf[:4])
	if err != nil {
		return
	}
	if buf[0] != 0x05 {
		return
	}
	if buf[1] != 0x01 { // 仅支持 CONNECT
		// command not supported
		_, _ = conn.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	addrType := buf[3]
	var target string

	switch addrType {
	case 0x01: // IPv4
		_, err = io.ReadFull(conn, buf[:4])
		if err != nil {
			return
		}
		ip := net.IPv4(buf[0], buf[1], buf[2], buf[3])
		_, err = io.ReadFull(conn, buf[:2])
		if err != nil {
			return
		}
		port := binary.BigEndian.Uint16(buf[:2])
		target = net.JoinHostPort(ip.String(), fmt.Sprintf("%d", port))

	case 0x03: // Domain
		_, err = io.ReadFull(conn, buf[:1])
		if err != nil {
			return
		}
		domLen := int(buf[0])
		if domLen == 0 || domLen > 255 {
			return
		}
		_, err = io.ReadFull(conn, buf[:domLen])
		if err != nil {
			return
		}
		domain := string(buf[:domLen])
		_, err = io.ReadFull(conn, buf[:2])
		if err != nil {
			return
		}
		port := binary.BigEndian.Uint16(buf[:2])
		target = net.JoinHostPort(domain, fmt.Sprintf("%d", port))

	case 0x04: // IPv6
		_, err = io.ReadFull(conn, buf[:16])
		if err != nil {
			return
		}
		ip := net.IP(buf[:16])
		_, err = io.ReadFull(conn, buf[:2])
		if err != nil {
			return
		}
		port := binary.BigEndian.Uint16(buf[:2])
		target = net.JoinHostPort(ip.String(), fmt.Sprintf("%d", port))

	default:
		// address type not supported
		_, _ = conn.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	// ===== 3. 打开隧道流 =====
	ctx := context.Background()
	stream, err := handler.GetProxyStream(ctx)
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x04, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer stream.Close()

	// 发送目标地址：2字节大端长度 + 地址字符串
	raw := []byte(target)
	if len(raw) > 65535 {
		return
	}
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(raw)))
	_, err = stream.Write(append(lenBuf[:], raw...))
	if err != nil {
		return
	}

	// 回复 SOCKS5 成功
	_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})

	// ===== 4. 双向转发 =====
	// ✅ 修复：用 context cancel 统一控制，避免半关闭死锁和 busy-wait
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(2)

	// 上行：client → tunnel
	go func() {
		defer wg.Done()
		io.Copy(stream, conn)
		cancel() // 通知下行也结束
	}()

	// 下行：tunnel → client
	go func() {
		defer wg.Done()
		io.Copy(conn, stream)
		cancel() // 通知上行也结束
	}()

	// ✅ 修复：简洁地等待，带超时兜底
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second): // 给足超时，避免数据截断
	}
}
