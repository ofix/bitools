package core

import (
	"crypto/tls"
	"fmt"
	"sync"
)

type TunnelSwitcher struct {
	mu      sync.RWMutex
	current Tunnel
}

func NewTunnelSwitcher() *TunnelSwitcher {
	return &TunnelSwitcher{}
}

func (s *TunnelSwitcher) GetTunnel() Tunnel {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

func (s *TunnelSwitcher) SetTarget(addr string, tunnelType string, sshUser, sshPass, sshKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.current != nil {
		_ = s.current.Close()
		s.current = nil
	}
	if addr == "" {
		return nil
	}

	var t Tunnel
	var err error
	switch tunnelType {
	case "quic":
		tlsCfg := &tls.Config{InsecureSkipVerify: true}
		t, err = NewQuicClientTunnel(addr, tlsCfg)
	case "http2":
		tlsCfg := &tls.Config{InsecureSkipVerify: true}
		t, err = NewHttp2ClientTunnel(addr, true, tlsCfg)
	case "ssh2":
		t, err = NewSsh2ClientTunnel(addr, sshUser, sshPass, sshKey)
	default:
		return fmt.Errorf("unsupported tunnel type %s", tunnelType)
	}
	if err != nil {
		return err
	}
	s.current = t
	return nil
}

func (s *TunnelSwitcher) CloseCurrent() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return nil
	}
	err := s.current.Close()
	s.current = nil
	return err
}
