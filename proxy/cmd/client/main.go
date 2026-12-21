package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"proxy/core"
	"proxy/core/discovery"
	"proxy/forward"
)

func parseProxyArg(s string) ([]forward.ProxySpec, error) {
	var out []forward.ProxySpec
	parts := strings.Split(s, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		protoPort := strings.SplitN(p, ":", 2)
		spec := forward.ProxySpec{Proto: protoPort[0], Port: 0}
		if len(protoPort) == 2 {
			var port int
			if _, err := fmt.Sscan(protoPort[1], &port); err != nil {
				return nil, fmt.Errorf("invalid port for %q: %w", p, err)
			}
			spec.Port = port
		}
		switch spec.Proto {
		case "socks5", "connect", "connect-tls":
		default:
			return nil, fmt.Errorf("unsupported proxy proto: %s", spec.Proto)
		}
		out = append(out, spec)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no proxy specified")
	}
	return out, nil
}

func main() {
	proxyArg := flag.String("proxy", "connect-tls,socks5",
		`socks5,connect or socks5:1080,connect:8000,connect-tls:8443`)
	serverAddr := flag.String("server", "", "remote tunnel server address, empty when -discover=true")
	tunnelName := flag.String("tunnel", "quic", "http2 / ssh2 / quic")
	discover := flag.Bool("discover", true, "auto discover tunnel server via multicast")
	discoverMode := flag.String("discover.mode", string(discovery.ModeUDP), "discover mode: udp / mdns")
	discoverTimeout := flag.Int("discover.timeout", 5, "multicast discover timeout(seconds)")
	ctrlListen := flag.String("ctrl", "127.0.0.1:20000", "control api listen addr")

	sshUser := flag.String("ssh.user", "greatwall", "ssh username")
	sshPass := flag.String("ssh.pass", "~1qa12ws", "ssh password")
	sshKeyPath := flag.String("ssh.key", "", "ssh private key file path")

	userDirectWhitelist := flag.String("direct.whitelist", "",
		`additional direct whitelist, comma separated: 10.0.0.0/8,*.test.com.cn,192.168.*`)

	flag.Parse()

	proxyList, err := parseProxyArg(*proxyArg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse -proxy failed: %v\n", err)
		os.Exit(1)
	}

	needCert := false
	for _, sp := range proxyList {
		if sp.Proto == "connect-tls" {
			needCert = true
			break
		}
	}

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

				if needCert && firstNode.CertServerAddr != "" {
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

	if needCert && proxyCert == nil {
		fmt.Fprintf(os.Stderr, "connect-tls requires proxy certificate, but cert not available\n")
		os.Exit(1)
	}

	// 内置基础白名单
	baseWhitelist := []string{
		"10.46.*",
		"192.168.*",
		"172.26.*",
		"1.1.1.1",
		"10.11.64.19",
		"*.greatwall.com.cn",
		"*.cec.com.cn",
	}

	// 合并 + 去重
	ruleSet := make(map[string]bool)
	for _, r := range baseWhitelist {
		ruleSet[r] = true
	}
	if *userDirectWhitelist != "" {
		for _, part := range strings.Split(*userDirectWhitelist, ",") {
			r := strings.TrimSpace(part)
			if r != "" {
				ruleSet[r] = true
			}
		}
	}
	mergedWhitelist := make([]string, 0, len(ruleSet))
	for r := range ruleSet {
		mergedWhitelist = append(mergedWhitelist, r)
	}

	runner := forward.NewProxyRunner()
	err = runner.StartProxyServers(switcher, proxyList, mergedWhitelist, proxyCert)
	if err != nil {
		fmt.Fprintf(os.Stderr, "start proxy set failed: %v\n", err)
		os.Exit(1)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	fmt.Println("\nShutting down local proxies...")
	runner.ShutdownProxyServers()

	fmt.Println("Closing tunnel...")
	_ = switcher.CloseCurrent()
}
