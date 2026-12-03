package main

import (
	"net"
	"time"

	"golang.org/x/net/ipv4"
)

func test_something() {
	mcastDst, _ := net.ResolveUDPAddr("udp4", "239.255.0.1:10086")
	// 重点：udp4，强制IPv4 socket，不再是双栈v6
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		panic(err)
	}
	defer conn.Close()
	pc := ipv4.NewPacketConn(conn)

	iface, err := net.InterfaceByName("en1")
	if err != nil {
		panic(err)
	}
	println("ifIndex:", iface.Index)

	data := []byte("test multicast pkt")
	for {
		cm := &ipv4.ControlMessage{IfIndex: iface.Index}
		_, err = pc.WriteTo(data, cm, mcastDst)
		if err != nil {
			println("write err:", err.Error())
		} else {
			println("send ok")
		}
		time.Sleep(2 * time.Second)
	}
}
