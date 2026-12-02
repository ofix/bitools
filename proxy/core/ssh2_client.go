package core

import (
	"context"
	"errors"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
)

type Ssh2Tunnel struct {
	client *ssh.Client
}

// SSH2 代理隧道
func NewSsh2ClientTunnel(addr, user, pass, keyPath string) (Tunnel, error) {
	var auth []ssh.AuthMethod
	if keyPath != "" {
		keyContent, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, err
		}
		signer, err := ssh.ParsePrivateKey(keyContent)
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
	return &Ssh2Tunnel{client: cli}, nil
}

// OpenStream 返回 net.Conn
func (s *Ssh2Tunnel) OpenStream(ctx context.Context) (net.Conn, error) {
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

// AcceptStream 返回 net.Conn
func (s *Ssh2Tunnel) AcceptStream(ctx context.Context) (net.Conn, error) {
	return nil, errors.New("ssh client cannot accept stream")
}

func (s *Ssh2Tunnel) Multiplexable() bool { return true }

func (s *Ssh2Tunnel) Close() error {
	return s.client.Close()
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
