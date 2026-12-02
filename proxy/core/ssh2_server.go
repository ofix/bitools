package core

import (
	"context"
	"fmt"
	"io"
	"net"

	"golang.org/x/crypto/ssh"
)

func NewSsh2Server(ctx context.Context, listen string, signer ssh.Signer) error {
	conf := &ssh.ServerConfig{
		NoClientAuth: true,
	}
	conf.AddHostKey(signer)

	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	// 协程监听ctx，取消时关闭listener，唤醒Accept
	go func() {
		<-ctx.Done()
		_ = listener.Close()
	}()

	for {
		conn, err := listener.Accept()
		if err != nil {
			// ctx已经取消，属于正常退出
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}

		go func(rawConn net.Conn) {
			defer rawConn.Close()
			defer func() {
				if r := recover(); r != nil {
					fmt.Printf("[ssh2 conn] panic recovered: %v\n", r)
				}
			}()

			_, chans, reqs, err := ssh.NewServerConn(rawConn, conf)
			if err != nil {
				return
			}
			go ssh.DiscardRequests(reqs)

			for ch := range chans {
				if ch.ChannelType() != "tunnel" {
					_ = ch.Reject(ssh.UnknownChannelType, "unknown channel type")
					continue
				}
				channel, chReqs, err := ch.Accept()
				if err != nil {
					continue
				}
				go ssh.DiscardRequests(chReqs)
				// stream处理也加recover，和quic/http2保持一致
				go func(ch io.ReadWriteCloser) {
					defer func() {
						if r := recover(); r != nil {
							fmt.Printf("[ssh2 tunnel stream] panic recovered: %v\n", r)
						}
					}()
					handleTunnelStream(ch)
				}(channel)
			}
		}(conn)
	}
}
