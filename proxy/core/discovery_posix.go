//go:build !windows
// +build !windows

package core

import (
	"net"
	"syscall"
)

func setBroadcast(conn *net.UDPConn, enable bool) error {
	f, err := conn.File()
	if err != nil {
		return err
	}
	defer f.Close()
	fd := int(f.Fd())
	val := 0
	if enable {
		val = 1
	}
	return syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_BROADCAST, val)
}
