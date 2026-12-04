package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"proxy/core"
	"proxy/core/discovery"
	"proxy/forward"
)

func main() {
	proxyMethod := flag.String("proxy", "connect-tls", "socks5 / connect / connect-tls")
	serverAddr := flag.String("server", "", "remote tunnel server address, empty when -discover=true")
	tunnelName := flag.String("tunnel", "quic", "http2 / ssh2 / quic")
	discover := flag.Bool("discover", true, "auto discover tunnel server via multicast")
	discoverMode := flag.String("discover.mode", string(discovery.ModeUDP), "discover mode: udp / mdns")
	discoverTimeout := flag.Int("discover.timeout", 5, "multicast discover timeout(seconds)")
	ctrlListen := flag.String("ctrl", "127.0.0.1:20000", "control api listen addr")

	sshUser := flag.String("ssh.user", "greatwall", "ssh username")
	sshPass := flag.String("ssh.pass", "~1qa12ws", "ssh password")
	sshKeyPath := flag.String("ssh.key", "", "ssh private key file path")

	flag.Parse()

	switcher := core.NewTunnelSwitcher()

	doDiscover := func() ([]*discovery.TunnelAnnounce, error) {
		fmt.Printf("Run discover, mode=%s, timeout: %d s\n", *discoverMode, *discoverTimeout)
		var finder discovery.Finder
		var err error
		switch *discoverMode {
		case string(discovery.ModeUDP):
			finder, err = discovery.NewUDPFinder()
		case string(discovery.ModeMDNS):
			finder, err = discovery.NewMdnsFinder()
		default:
			return nil, fmt.Errorf("unknown discover mode: %s, support udp/mdns", *discoverMode)
		}
		if err != nil {
			return nil, err
		}
		defer finder.Stop()

		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*discoverTimeout)*time.Second)
		defer cancel()

		annCh, err := finder.Start(ctx)
		if err != nil {
			return nil, err
		}

		nodeMap := make(map[string]*discovery.TunnelAnnounce)
	collect:
		for {
			select {
			case <-ctx.Done():
				break collect
			case ann, ok := <-annCh:
				if !ok {
					break collect
				}
				if ann.QUICAddr != "" {
					nodeMap[ann.QUICAddr] = ann
				}
			}
		}
		var list []*discovery.TunnelAnnounce
		for _, v := range nodeMap {
			list = append(list, v)
		}
		fmt.Printf("Discover finished, found %d nodes\n", len(list))
		return list, nil
	}

	// 证书变量，给 connect-tls 使用
	var proxyCert *core.ProxyCertBundle

	ctrlSrv := core.NewControlServer(switcher, doDiscover, *sshUser, *sshPass, *sshKeyPath)
	if err := ctrlSrv.Start(*ctrlListen); err != nil {
		fmt.Fprintf(os.Stderr, "start control api failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Control API listen on %s\n", *ctrlListen)

	if !*discover {
		if *serverAddr == "" {
			fmt.Fprintf(os.Stderr, "Must set -server when -discover=false\n")
			os.Exit(1)
		}
		err := switcher.SetTarget(*serverAddr, *tunnelName, *sshUser, *sshPass, *sshKeyPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "cli create tunnel failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("CLI mode: tunnel=%s target=%s\n", *tunnelName, *serverAddr)
	} else {
		initNodes, err := doDiscover()
		if err != nil {
			fmt.Fprintf(os.Stderr, "discover failed: %v\n", err)
		} else {
			ctrlSrv.SetNodeList(initNodes)
			if len(initNodes) > 0 {
				firstNode := initNodes[0]
				fmt.Printf("[discover] selected first node, QUICAddr=%s, CertServerAddr=%s\n",
					firstNode.QUICAddr, firstNode.CertServerAddr)

				// 拉代理证书，只有 connect-tls 需要
				if *proxyMethod == "connect-tls" && firstNode.CertServerAddr != "" {
					fmt.Printf("[cert] fetch proxy cert from %s\n", firstNode.CertServerAddr)
					bundle, err := core.FetchProxyCerts(firstNode.CertServerAddr)
					if err != nil {
						fmt.Fprintf(os.Stderr, "fetch proxy cert failed: %v\n", err)
						os.Exit(1)
					}
					proxyCert = bundle
					fmt.Println("[cert] proxy cert loaded")
				}

				defaultAddr := firstNode.QUICAddr
				if defaultAddr != "" {
					errSet := switcher.SetTarget(defaultAddr, "quic", *sshUser, *sshPass, *sshKeyPath)
					if errSet != nil {
						fmt.Fprintf(os.Stderr, "auto select default quic tunnel failed: %v\n", errSet)
					} else {
						ctrlSrv.SetCurrent(defaultAddr, "quic")
						fmt.Printf("auto select first node QUIC tunnel: %s\n", defaultAddr)
					}
				}
			}
		}
		fmt.Println("Discover done, you can change tunnel in UI")
	}

	// 关键修复：不为 nil 才取证书
	if *proxyMethod == "connect-tls" && proxyCert == nil {
		fmt.Fprintf(os.Stderr, "Get Proxy Tls Cert failed!\n")
		os.Exit(1)
	}
	forward.SetHttpsProxyTLSCert(proxyCert)

	port, err := forward.ServeProxy(*proxyMethod, switcher)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Start local proxy failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Proxy Method: %s\n", *proxyMethod)
	fmt.Printf("LISTEN_PORT=%d\n", port)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	fmt.Println("\nShutting down...")
	_ = switcher.CloseCurrent()
}
