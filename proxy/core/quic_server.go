package core

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"io"
	"net"

	"github.com/quic-go/quic-go"
)

func handleTunnelStream(st io.ReadWriteCloser) {
	defer st.Close()
	var lenBuf [2]byte
	_, err := io.ReadFull(st, lenBuf[:])
	if err != nil {
		return
	}
	addrLen := binary.BigEndian.Uint16(lenBuf[:])
	const maxAddrLen = 256
	if addrLen == 0 || addrLen > maxAddrLen {
		return
	}
	addrBuf := make([]byte, addrLen)
	_, err = io.ReadFull(st, addrBuf)
	if err != nil {
		return
	}
	target := string(addrBuf)

	remote, err := net.Dial("tcp", target)
	if err != nil {
		return
	}
	defer remote.Close()

	go io.Copy(st, remote)
	io.Copy(remote, st)
}

func NewQUICServer(listen string, cert tls.Certificate) error {
	tlsConf := &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"quic-tunnel"},
	}
	l, err := quic.ListenAddr(listen, tlsConf, nil)
	if err != nil {
		return err
	}

	for {
		conn, err := l.Accept(context.Background())
		if err != nil {
			continue
		}
		go func(c *quic.Conn) {
			defer c.CloseWithError(0, "")
			for {
				s, err := c.AcceptStream(context.Background())
				if err != nil {
					return
				}
				go handleTunnelStream(s)
			}
		}(conn)
	}
}
