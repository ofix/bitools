package forward

import (
	"context"
	"io"
	"net"
	"sync"
	"time"
)

func ServeConnect(handler *ProxyHandler) (int, error) {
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
			go handleConnect(conn, handler)
		}
	}()
	return port, nil
}

func handleConnect(client net.Conn, handler *ProxyHandler) {
	defer client.Close()

	// 读取 CONNECT 请求行，直到 \r\n\r\n
	// 简化处理：读足够多的字节找到空行
	buf := make([]byte, 4096)
	n, err := client.Read(buf)
	if err != nil || n < 4 {
		return
	}

	// 简单校验是否以 "CONNECT " 开头（不区分大小写可选）
	// 这里只做最基本的：找到 \r\n\r\n 表示请求头结束
	// 更严谨可以用 bufio.Reader 逐行读
	reqEnd := findHeaderEnd(buf[:n])
	if reqEnd < 0 {
		// 可能请求头还没读完，继续读
		for {
			nn, err := client.Read(buf[n:])
			if err != nil || nn <= 0 {
				return
			}
			n += nn
			reqEnd = findHeaderEnd(buf[:n])
			if reqEnd >= 0 {
				break
			}
			if n >= len(buf) {
				return // 请求头过大
			}
		}
	}

	// 回复 200 连接建立成功
	_, _ = client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))

	// 打开隧道流
	ctx := context.Background()
	stream, err := handler.GetProxyStream(ctx)
	if err != nil {
		return
	}
	defer stream.Close()

	// 如果 CONNECT 请求头后面已经带了数据，先转发出去
	if n > reqEnd {
		_, _ = stream.Write(buf[reqEnd:n])
	}

	// 双向转发，任一方向结束即关闭两端
	_, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		io.Copy(stream, client)
		cancel()
	}()

	go func() {
		defer wg.Done()
		io.Copy(client, stream)
		cancel()
	}()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

// findHeaderEnd 在 buf 中查找 \r\n\r\n 的位置，返回其后第一个字节的索引
func findHeaderEnd(buf []byte) int {
	for i := 0; i <= len(buf)-4; i++ {
		if buf[i] == '\r' && buf[i+1] == '\n' && buf[i+2] == '\r' && buf[i+3] == '\n' {
			return i + 4
		}
	}
	return -1
}
