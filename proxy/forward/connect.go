package forward

import (
	"context"
	"net"
	"proxy/core"
)

func ServeConnect(tr core.Transport) (int, error) {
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
			go func(c net.Conn) {
				defer c.Close()
				ctx := context.Background()
				stream, err := GetProxyStream(ctx, tr)
				if err != nil {
					return
				}
				defer stream.Close()

				go copyIO(stream, c)
				copyIO(c, stream)
			}(conn)
		}
	}()
	return port, nil
}
