package forward

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"proxy/core"
	"sync"
	"time"
)

func ServeSocks5(tr core.Transport) (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go handleSocks(conn, tr)
		}
	}()
	return port, nil
}

func handleSocks(conn net.Conn, tr core.Transport) {
	defer conn.Close()
	buf := make([]byte, 256)

	// 1. 版本协商
	n, err := io.ReadFull(conn, buf[:2])
	if err != nil || n < 2 || buf[0] != 0x05 {
		return
	}
	methodCnt := int(buf[1])
	_, err = io.ReadFull(conn, buf[:methodCnt])
	if err != nil {
		return
	}
	_, _ = conn.Write([]byte{0x05, 0x00})

	// 2. 请求头
	_, err = io.ReadFull(conn, buf[:4])
	if err != nil || buf[0] != 0x05 || buf[1] != 0x01 {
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
	case 0x03: // domain
		_, err = io.ReadFull(conn, buf[:1])
		if err != nil {
			return
		}
		domLen := int(buf[0])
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

	ctx := context.Background()
	stream, err := GetProxyStream(ctx, tr)
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x04, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer stream.Close()

	// ✅ 关键：把 target 发给隧道服务端，服务端去拨号
	// 简易协议：先写 2字节大端长度 + 目标字符串
	raw := []byte(target)
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(raw)))
	pkt := append(lenBuf[:], raw...)
	_, err = stream.Write(pkt)
	if err != nil {
		return
	}

	// 回复socks5成功
	_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})

	var once sync.Once
	done := make(chan struct{})
	// 两个标记，记录两条copy是否完成
	upDone := make(chan struct{})
	downDone := make(chan struct{})

	go func() {
		// curl -> tunnel 上行
		_ = copyIO(stream, conn)
		_ = stream.Close()
		close(upDone)
		once.Do(func() { close(done) })
	}()
	go func() {
		// tunnel -> curl 下行
		_ = copyIO(conn, stream)
		close(downDone)
		once.Do(func() { close(done) })
	}()

	// 等待第一个EOF到达
	<-done

	// 兜底超时：最多再等 300ms，给另一侧收尾
	timeout := time.After(300 * time.Millisecond)
waitBoth:
	for {
		select {
		case <-upDone:
		case <-downDone:
		case <-timeout:
			break waitBoth
		default:
			// 两个都完成就退出循环
			select {
			case <-upDone:
				select {
				case <-downDone:
					break waitBoth
				default:
				}
			default:
			}
		}
	}

	// 两个方向都跑完 / 超时到点，再关闭本地socks连接
	_ = conn.Close()

	// 等其中一个方向退出，另外一边继续跑；defer stream.Close()作为兜底
}

func copyIO(dst io.Writer, src io.Reader) error {
	_, err := io.Copy(dst, src)
	return err
}
