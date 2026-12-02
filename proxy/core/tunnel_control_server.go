package core

import (
	"encoding/json"
	"net/http"
	"proxy/core/discovery"
	"sync"
)

type ControlServer struct {
	mu           sync.RWMutex
	nodeList     []*discovery.TunnelAnnounce
	currentAddr  string
	currentType  string
	switcher     *TunnelSwitcher
	discoverFunc func() ([]*discovery.TunnelAnnounce, error)

	defaultSSHUser string
	defaultSSHPass string
	defaultSSHKey  string
}

func NewControlServer(switcher *TunnelSwitcher, discoverFunc func() ([]*discovery.TunnelAnnounce, error), defUser, defPass, defKey string) *ControlServer {
	return &ControlServer{
		switcher:       switcher,
		discoverFunc:   discoverFunc,
		defaultSSHUser: defUser,
		defaultSSHPass: defPass,
		defaultSSHKey:  defKey,
	}
}

func (s *ControlServer) SetNodeList(list []*discovery.TunnelAnnounce) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nodeList = list
}

func (s *ControlServer) Start(addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/nodes", s.getNodes)
	mux.HandleFunc("POST /api/set-tunnel", s.setTunnel)
	mux.HandleFunc("POST /api/refresh", s.refresh)
	go func() {
		_ = http.ListenAndServe(addr, mux)
	}()
	return nil
}

func (s *ControlServer) getNodes(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"nodes":        s.nodeList,
		"current_addr": s.currentAddr,
		"current_type": s.currentType,
		"default_ssh": map[string]string{
			"user": s.defaultSSHUser,
			"pass": s.defaultSSHPass,
			"key":  s.defaultSSHKey,
		},
	})
}

type SetTunnelReq struct {
	Addr    string `json:"addr"`
	Type    string `json:"type"`
	SSHUser string `json:"ssh_user,omitempty"`
	SSHPass string `json:"ssh_pass,omitempty"`
	SSHKey  string `json:"ssh_key,omitempty"`
}

func (s *ControlServer) setTunnel(w http.ResponseWriter, r *http.Request) {
	var req SetTunnelReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", 400)
		return
	}

	s.mu.Lock()
	// 核心逻辑：前端传入非空，更新全局默认ssh
	if req.SSHUser != "" {
		s.defaultSSHUser = req.SSHUser
	}
	if req.SSHPass != "" {
		s.defaultSSHPass = req.SSHPass
	}
	if req.SSHKey != "" {
		s.defaultSSHKey = req.SSHKey
	}
	// 本次连接使用最新全局默认
	useUser := s.defaultSSHUser
	usePass := s.defaultSSHPass
	useKey := s.defaultSSHKey
	s.mu.Unlock()

	err := s.switcher.SetTarget(req.Addr, req.Type, useUser, usePass, useKey)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "msg": err.Error()})
		return
	}

	s.mu.Lock()
	s.currentAddr = req.Addr
	s.currentType = req.Type
	s.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func (s *ControlServer) refresh(w http.ResponseWriter, r *http.Request) {
	list, err := s.discoverFunc()
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "msg": err.Error()})
		return
	}
	s.mu.Lock()
	s.nodeList = list
	s.currentAddr = ""
	s.currentType = ""
	s.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "count": len(list)})
}

func (s *ControlServer) SetCurrent(addr, typ string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.currentAddr = addr
	s.currentType = typ
}
