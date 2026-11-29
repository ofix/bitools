package core

import (
	"net"

	"golang.org/x/crypto/ssh"
)

func NewSSH2Server(listen string, signer ssh.Signer) error {
	conf := &ssh.ServerConfig{
		NoClientAuth: true,
	}
	conf.AddHostKey(signer)

	l, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}

	for {
		conn, err := l.Accept()
		if err != nil {
			continue
		}
		_, chans, reqs, err := ssh.NewServerConn(conn, conf)
		if err != nil {
			_ = conn.Close()
			continue
		}
		go ssh.DiscardRequests(reqs)

		go func() {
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
				go handleTunnelStream(channel)
			}
		}()
	}
}
