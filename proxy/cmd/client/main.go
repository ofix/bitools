package main

import (
	"crypto/tls"
	"flag"
	"fmt"
	"os"
	"time"

	"proxy/core"
	"proxy/forward"
)

func main() {
	proto := flag.String("proto", "socks5", "socks5 / connect")
	serverAddr := flag.String("server", "", "remote tunnel server address, empty when -discover=true")
	transportName := flag.String("transport", "http2", "http2 / ssh2 / quic")
	discover := flag.Bool("discover", false, "auto discover tunnel server via multicast")
	discoverTimeout := flag.Int("discover-timeout", 5, "multicast discover timeout(seconds)")

	// ssh 连接参数
	sshUser := flag.String("ssh-user", "", "ssh username")
	sshKeyPath := flag.String("ssh-key", "", "ssh private key file path")
	sshPass := flag.String("ssh-pass", "", "ssh password")

	flag.Parse()

	var targetAddr string
	if *discover {
		fmt.Printf("Start multicast discover, timeout: %d s\n", *discoverTimeout)
		finder, err := core.NewFinder(nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Create finder failed: %v\n", err)
			os.Exit(1)
		}
		defer finder.Close()

		annCh := make(chan *core.TunnelAnnounce, 1)
		errCh := make(chan error, 1)

		go func() {
			ann, err := finder.WaitAnnounce()
			if err != nil {
				errCh <- err
				return
			}
			annCh <- ann
		}()

		select {
		case <-time.After(time.Duration(*discoverTimeout) * time.Second):
			fmt.Fprintf(os.Stderr, "Discover timeout, no tunnel server found\n")
			os.Exit(1)
		case err := <-errCh:
			fmt.Fprintf(os.Stderr, "Discover error: %v\n", err)
			os.Exit(1)
		case ann := <-annCh:
			switch *transportName {
			case "http2":
				targetAddr = ann.HTTP2Addr
			case "ssh2":
				targetAddr = ann.SSH2Addr
			case "quic":
				targetAddr = ann.QUICAddr
			default:
				fmt.Fprintf(os.Stderr, "unknown transport: %s\n", *transportName)
				os.Exit(1)
			}
			if targetAddr == "" {
				fmt.Fprintf(os.Stderr, "announce does not contain addr for transport [%s]\n", *transportName)
				os.Exit(1)
			}
			fmt.Printf("✅ Found tunnel server: %s\n", targetAddr)
		}
	} else {
		if *serverAddr == "" {
			fmt.Fprintf(os.Stderr, "Must set -server or enable -discover=true\n")
			os.Exit(1)
		}
		targetAddr = *serverAddr
		fmt.Printf("Use manual tunnel server addr: %s\n", targetAddr)
	}

	// 建立底层隧道 transport
	var t core.Transport
	var err error
	switch *transportName {
	case "http2":
		// 标准库 tls.Config，移除不存在的 core.TLSConfig
		tlsCfg := &tls.Config{InsecureSkipVerify: true}
		t, err = core.NewHTTP2ClientTransport(targetAddr, true, tlsCfg)
	case "ssh2":
		t, err = core.NewSSH2ClientTransport(targetAddr, *sshUser, *sshKeyPath, *sshPass)
	case "quic":
		tlsCfg := &tls.Config{InsecureSkipVerify: true}
		t, err = core.NewQUICClientTransport(targetAddr, tlsCfg)
	default:
		fmt.Fprintf(os.Stderr, "unknown transport %s\n", *transportName)
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Create tunnel transport failed: %v\n", err)
		os.Exit(1)
	}

	// 交给 forward 层：自动判断 Multiplexable，false 自动包装 StreamMux
	port, err := forward.ServeProxy(*proto, t)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Start local %s proxy failed: %v\n", *proto, err)
		os.Exit(1)
	}

	fmt.Printf("Local %s proxy listening on 127.0.0.1:%d\n", *proto, port)

	// 永久阻塞
	select {}
}
