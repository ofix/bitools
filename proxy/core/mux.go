package core

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// StreamMux 单管道帧多路复用器
// 仅用于 Multiplexable=false 的隧道（POST /tunnel）
type StreamMux struct {
	transport Transport
	ctx       context.Context
	cancel    context.CancelFunc
	conn      net.Conn // 唯一底层承载连接
	streams   map[uint32]*muxStream
	mu        sync.Mutex
	nextID    uint32
}

type muxStream struct {
	id      uint32
	readBuf []byte
	cond    *sync.Cond
	closed  bool
}

type muxStreamWrapper struct {
	mux   *StreamMux
	inner *muxStream
}

func NewStreamMux(t Transport) *StreamMux {
	ctx, cancel := context.WithCancel(context.Background())
	return &StreamMux{
		transport: t,
		ctx:       ctx,
		cancel:    cancel,
		streams:   make(map[uint32]*muxStream),
	}
}

func (m *StreamMux) BindTransport(t Transport) error {
	m.mu.Lock()
	m.transport = t
	m.mu.Unlock()

	c, err := t.OpenStream(m.ctx)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.conn = c
	m.mu.Unlock()

	go m.recvLoop()
	return nil
}

func (m *StreamMux) recvLoop() {
	defer m.Close()
	for {
		f, err := DecodeFrame(m.conn)
		if err != nil {
			return
		}
		m.mu.Lock()
		ms, ok := m.streams[f.SID]
		m.mu.Unlock()
		if !ok {
			continue
		}

		switch f.Type {
		case FrameDATA:
			ms.cond.L.Lock()
			ms.readBuf = append(ms.readBuf, f.Data...)
			ms.cond.L.Unlock()
			ms.cond.Signal()
		case FrameFIN:
			_ = m.closeStream(f.SID)
		case FrameSYN:
			// 对端主动建流，按需扩展
		}
	}
}

func (m *StreamMux) OpenMuxStream() (net.Conn, error) {
	m.mu.Lock()
	sid := m.nextID
	m.nextID++
	ms := &muxStream{
		id:     sid,
		cond:   sync.NewCond(&sync.Mutex{}),
		closed: false,
	}
	m.streams[sid] = ms
	m.mu.Unlock()

	if err := m.sendFrame(FrameSYN, sid, nil); err != nil {
		m.mu.Lock()
		delete(m.streams, sid)
		m.mu.Unlock()
		return nil, err
	}
	return &muxStreamWrapper{mux: m, inner: ms}, nil
}

func (m *StreamMux) sendFrame(typ uint8, sid uint32, data []byte) error {
	m.mu.Lock()
	c := m.conn
	m.mu.Unlock()
	if c == nil {
		return errors.New("mux conn not ready")
	}
	raw := EncodeFrame(&Frame{
		Type: typ,
		SID:  sid,
		Data: data,
	})
	_, err := c.Write(raw)
	return err
}

func (m *StreamMux) closeStream(sid uint32) error {
	m.mu.Lock()
	ms, ok := m.streams[sid]
	if !ok {
		m.mu.Unlock()
		return nil
	}
	delete(m.streams, sid)
	m.mu.Unlock()

	ms.cond.L.Lock()
	ms.closed = true
	ms.cond.L.Unlock()
	ms.cond.Signal()
	return nil
}

func (m *StreamMux) Close() error {
	m.cancel()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn != nil {
		_ = m.conn.Close()
	}
	for _, s := range m.streams {
		s.cond.L.Lock()
		s.closed = true
		s.cond.L.Unlock()
		s.cond.Signal()
	}
	m.streams = make(map[uint32]*muxStream)
	return nil
}

// muxStreamWrapper 实现 net.Conn
func (w *muxStreamWrapper) Read(b []byte) (int, error) {
	ms := w.inner
	ms.cond.L.Lock()
	defer ms.cond.L.Unlock()

	for len(ms.readBuf) == 0 && !ms.closed {
		ms.cond.Wait()
	}
	if ms.closed && len(ms.readBuf) == 0 {
		return 0, io.EOF
	}
	n := copy(b, ms.readBuf)
	ms.readBuf = ms.readBuf[n:]
	return n, nil
}

func (w *muxStreamWrapper) Write(b []byte) (int, error) {
	err := w.mux.sendFrame(FrameDATA, w.inner.id, b)
	if err != nil {
		return 0, err
	}
	return len(b), nil
}

func (w *muxStreamWrapper) Close() error {
	_ = w.mux.sendFrame(FrameFIN, w.inner.id, nil)
	return w.mux.closeStream(w.inner.id)
}

func (w *muxStreamWrapper) LocalAddr() net.Addr {
	return nil
}
func (w *muxStreamWrapper) RemoteAddr() net.Addr {
	return nil
}
func (w *muxStreamWrapper) SetDeadline(t time.Time) error {
	return nil
}
func (w *muxStreamWrapper) SetReadDeadline(t time.Time) error {
	return nil
}
func (w *muxStreamWrapper) SetWriteDeadline(t time.Time) error {
	return nil
}
