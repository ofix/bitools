package core

import (
	"context"
	"fmt"
	"io"
	"net"

	"golang.org/x/crypto/ssh"
)

func NewSsh2Server(ctx context.Context, listen string, signer ssh.Signer) (port int, err error) {
	conf := &ssh.ServerConfig{
		NoClientAuth: true,
	}
	conf.AddHostKey(signer)

	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return 0, err
	}
	// 只提取端口，不再返回完整地址字符串
	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("ssh listener addr is not TCPAddr")
	}
	port = tcpAddr.Port

	// 后台协程跑Accept循环，原有逻辑原样保留
	go func() {
		// ctx取消时关闭listener
		go func() {
			<-ctx.Done()
			_ = listener.Close()
		}()

		for {
			conn, err := listener.Accept()
			if err != nil {
				if ctx.Err() != nil {
					return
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
	}()

	return port, nil
}
