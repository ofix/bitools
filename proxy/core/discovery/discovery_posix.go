//go:build linux || darwin
// +build linux darwin

package discovery

import (
	"net"
	"syscall"
)

func setBroadcast(conn *net.UDPConn, enable bool) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var opErr error
	val := 0
	if enable {
		val = 1
	}
	err = raw.Control(func(fd uintptr) {
		opErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, val)
	})
	if err != nil {
		return err
	}
	return opErr
}
