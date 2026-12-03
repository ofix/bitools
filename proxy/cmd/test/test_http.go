package main

import (
	"fmt"
	"net"
)

func test_http() {
	conn, err := net.Dial("tcp", "127.0.0.1:59372")
	if err != nil {
		fmt.Println("dial err:", err)
		return
	}
	defer conn.Close()

	req := "CONNECT www.baidu.com:443 HTTP/1.1\r\nHost: www.baidu.com:443\r\n\r\n"
	n, err := conn.Write([]byte(req))
	if err != nil {
		fmt.Printf("write err, n=%d, err=%v\n", n, err)
		return
	}
	fmt.Println("write request ok")

	buf := make([]byte, 1024)
	n, err = conn.Read(buf)
	if err != nil {
		fmt.Printf("read resp err: %v\n", err)
		return
	}
	fmt.Printf("response:\n%s\n", buf[:n])
}
