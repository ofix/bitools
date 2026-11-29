package core

import (
	"context"
	"errors"
	"io"
	"sync"
)

type StreamMux struct {
	transport Transport
	ctx       context.Context
	cancel    context.CancelFunc
	streams   map[uint32]*muxStream
	mu        sync.Mutex
	nextID    uint32
}

type muxStream struct {
	id     uint32
	rxChan chan []byte
	closed bool
}

// core/mux.go
func NewStreamMux(t Transport) *StreamMux {
	return &StreamMux{
		transport: t,
	}
}

func (m *StreamMux) BindTransport(t Transport) {
	m.transport = t
	go m.recvLoop()
}

func (m *StreamMux) OpenMuxStream() (Stream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sid := m.nextID
	m.nextID++
	ms := &muxStream{
		id:     sid,
		rxChan: make(chan []byte, 16),
	}
	m.streams[sid] = ms
	if err := m.sendFrame(ms.id, FrameTypeSYN, nil); err != nil {
		delete(m.streams, sid)
		return nil, err
	}
	return &muxStreamWrapper{mux: m, inner: ms, id: sid}, nil
}

func (m *StreamMux) recvLoop() {
	for {
		stream, err := m.transport.AcceptStream(m.ctx)
		if err != nil {
			return
		}
		go m.handleTransportStream(stream)
	}
}

func (m *StreamMux) handleTransportStream(s Stream) {
	defer s.Close()
	for {
		f, err := DecodeFrame(s)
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
		case FrameTypeDATA:
			select {
			case ms.rxChan <- f.Data:
			default:
			}
		case FrameTypeFIN:
			_ = m.closeStream(ms.id)
			return
		case FrameTypeSYN:
		}
	}
}

func (m *StreamMux) sendFrame(sid uint32, typ uint8, data []byte) error {
	stream, err := m.transport.OpenStream(m.ctx)
	if err != nil {
		return err
	}
	defer stream.Close()
	raw := EncodeFrame(&Frame{
		Type: typ,
		SID:  sid,
		Data: data,
	})
	_, err = stream.Write(raw)
	return err
}

func (m *StreamMux) closeStream(sid uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ms, ok := m.streams[sid]
	if !ok {
		return nil
	}
	delete(m.streams, sid)
	close(ms.rxChan)
	return nil
}

type muxStreamWrapper struct {
	mux   *StreamMux
	inner *muxStream
	id    uint32
}

func (w *muxStreamWrapper) Read(b []byte) (int, error) {
	select {
	case <-w.mux.ctx.Done():
		return 0, errors.New("mux closed")
	case data, ok := <-w.inner.rxChan:
		if !ok {
			return 0, io.EOF
		}
		copy(b, data)
		return len(data), nil
	}
}

func (w *muxStreamWrapper) Write(b []byte) (int, error) {
	err := w.mux.sendFrame(w.id, FrameTypeDATA, b)
	if err != nil {
		return 0, err
	}
	return len(b), nil
}

func (w *muxStreamWrapper) Close() error {
	_ = w.mux.sendFrame(w.id, FrameTypeFIN, nil)
	return w.mux.closeStream(w.id)
}
