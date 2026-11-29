package core

import (
	"context"
	"errors"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
)

type SSH2Transport struct {
	client *ssh.Client
}

// ✅ 修正函数名：不是QUIC！并且返回 Transport, error
func NewSSH2ClientTransport(addr, user, keyPath, pass string) (Transport, error) {
	var auth []ssh.AuthMethod
	if keyPath != "" {
		b, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, err
		}
		signer, err := ssh.ParsePrivateKey(b)
		if err != nil {
			return nil, err
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if pass != "" {
		auth = append(auth, ssh.Password(pass))
	}

	conf := &ssh.ClientConfig{
		User:            user,
		Auth:            auth,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}
	cli, err := ssh.Dial("tcp", addr, conf)
	if err != nil {
		return nil, err
	}
	return &SSH2Transport{client: cli}, nil
}

// sshChannelConn：把 ssh.Channel 包装成 net.Conn
type sshChannelConn struct {
	ch ssh.Channel
}

func (sc *sshChannelConn) Read(p []byte) (int, error)         { return sc.ch.Read(p) }
func (sc *sshChannelConn) Write(p []byte) (int, error)        { return sc.ch.Write(p) }
func (sc *sshChannelConn) Close() error                       { return sc.ch.Close() }
func (sc *sshChannelConn) LocalAddr() net.Addr                { return nil }
func (sc *sshChannelConn) RemoteAddr() net.Addr               { return nil }
func (sc *sshChannelConn) SetDeadline(t time.Time) error      { return nil }
func (sc *sshChannelConn) SetReadDeadline(t time.Time) error  { return nil }
func (sc *sshChannelConn) SetWriteDeadline(t time.Time) error { return nil }

// ✅ OpenStream 返回 net.Conn
func (s *SSH2Transport) OpenStream(ctx context.Context) (net.Conn, error) {
	ch, req, err := s.client.OpenChannel("tunnel", nil)
	if err != nil {
		return nil, err
	}
	go func() {
		for range req {
		}
	}()
	return &sshChannelConn{ch: ch}, nil
}

// ✅ AcceptStream 返回 net.Conn
func (s *SSH2Transport) AcceptStream(ctx context.Context) (net.Conn, error) {
	return nil, errors.New("ssh client cannot accept stream")
}

func (s *SSH2Transport) Multiplexable() bool { return true }

func (s *SSH2Transport) Close() error {
	return s.client.Close()
}
