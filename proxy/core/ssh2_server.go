package core

import (
	"net"
	"golang.org/x/crypto/ssh"
)

func ServeSSH2(listen string, signer ssh.Signer) error {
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
		sshConn, chans, reqs, err := ssh.NewServerConn(conn, conf)
		if err != nil {
			continue
		}
		_ = sshConn // ✅ 消除 declared and not used
		go ssh.DiscardRequests(reqs)
		go func() {
			for ch := range chans {
				if ch.ChannelType() != "tunnel" {
					ch.Reject(ssh.UnknownChannelType, "unknown")
					continue
				}
				channel, reqs, err := ch.Accept()
				if err != nil {
					continue
				}
				go ssh.DiscardRequests(reqs)
				stream := &sshStream{ch: channel}
				go func(s Stream) {
					for {
						f, err := DecodeFrame(s)
						if err != nil {
							return
						}
						raw := EncodeFrame(f)
						_, err = s.Write(raw)
						if err != nil {
							return
						}
					}
				}(stream)
			}
		}()
	}
}