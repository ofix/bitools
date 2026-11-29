package core

import (
	"encoding/binary"
	"errors"
	"io"
)

const (
	FrameSYN  uint8 = 0x01
	FrameDATA uint8 = 0x02
	FrameFIN  uint8 = 0x03
)

var ErrInvalidFrameType = errors.New("invalid frame type")
var ErrFrameTooLarge = errors.New("frame data too large")

type Frame struct {
	Type uint8
	SID  uint32
	Data []byte
}

func EncodeFrame(f *Frame) []byte {
	header := make([]byte, 9)
	header[0] = f.Type
	binary.BigEndian.PutUint32(header[1:5], f.SID)
	binary.BigEndian.PutUint32(header[5:9], uint32(len(f.Data)))
	return append(header, f.Data...)
}

func DecodeFrame(r io.Reader) (*Frame, error) {
	header := make([]byte, 9)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, err
	}

	typ := header[0]
	switch typ {
	case FrameSYN, FrameDATA, FrameFIN:
	default:
		return nil, ErrInvalidFrameType
	}

	sid := binary.BigEndian.Uint32(header[1:5])
	dataLen := binary.BigEndian.Uint32(header[5:9])

	const maxFrameSize = 4 * 1024 * 1024
	if dataLen > maxFrameSize {
		return nil, ErrFrameTooLarge
	}

	var data []byte
	if dataLen > 0 {
		data = make([]byte, dataLen)
		if _, err := io.ReadFull(r, data); err != nil {
			return nil, err
		}
	}

	return &Frame{
		Type: typ,
		SID:  sid,
		Data: data,
	}, nil
}
