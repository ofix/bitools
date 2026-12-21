package forward

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
)

func ServeSocks5(handler *ProxyHandler, portArg int) (int, net.Listener, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", portArg)
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return 0, nil, err
	}
	port := l.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				// 如果是 Listener 被关闭，正常退出
				return
			}
			go handleSocks5(conn, handler)
		}
	}()
	fmt.Printf("SOCK5_LISTEN_PORT=%d\n", port)
	return port, l, nil
}

func handleSocks5(conn net.Conn, handler *ProxyHandler) {
	defer conn.Close()
	buf := make([]byte, 512)

	// ===== 1. 版本协商 =====
	n, err := io.ReadFull(conn, buf[:2])
	if err != nil || n < 2 || buf[0] != 0x05 {
		return
	}
	methodCnt := int(buf[1])
	if methodCnt == 0 {
		conn.Write([]byte{0x05, 0xFF})
		return
	}
	if methodCnt > len(buf) {
		return
	}
	_, err = io.ReadFull(conn, buf[:methodCnt])
	if err != nil {
		return
	}
	_, _ = conn.Write([]byte{0x05, 0x00})

	// ===== 2. 请求头 =====
	_, err = io.ReadFull(conn, buf[:4])
	if err != nil {
		return
	}
	if buf[0] != 0x05 {
		return
	}
	if buf[1] != 0x01 {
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
		_, _ = conn.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	// ===== 打开流 =====
	ctx := context.Background()
	stream, err := handler.GetProxyStream(ctx, target)
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x04, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	// 标记判断：直通流跳过隧道私有前置包头
	isDirect := false
	if dm, ok := stream.(StreamDirectMarker); ok {
		isDirect = dm.IsDirectStream()
	}

	if !isDirect {
		raw := []byte(target)
		if len(raw) > 65535 {
			_ = stream.Close()
			return
		}
		var lenBuf [2]byte
		binary.BigEndian.PutUint16(lenBuf[:], uint16(len(raw)))
		_, err = stream.Write(append(lenBuf[:], raw...))
		if err != nil {
			_ = stream.Close()
			return
		}
	}

	// 回复 SOCKS5 连接成功（这个必须发，和直通/隧道无关）
	_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})

	// 双向转发，沿用你原有安全关闭逻辑
	var once sync.Once
	closeStream := func() {
		once.Do(func() {
			_ = stream.Close()
		})
	}

	var wg sync.WaitGroup
	wg.Add(2)

	// 上行：client → tunnel
	go func() {
		defer wg.Done()
		io.Copy(stream, conn)
		closeStream()
	}()

	// 下行：tunnel → client
	go func() {
		defer wg.Done()
		io.Copy(conn, stream)
		closeStream()
	}()

	wg.Wait()
}
