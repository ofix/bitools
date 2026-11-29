package forward

import (
	"io"
	"net"
	"proxy/core"
)

func ServeConnect(mux *core.StreamMux) (int, error) {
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
				stream, err := mux.OpenMuxStream()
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

func copyIO(dst io.Writer, src io.Reader) error {
	_, err := io.Copy(dst, src)
	return err
}
