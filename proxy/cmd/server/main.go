package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"proxy/core"
	"proxy/core/discovery"
)

var (
	tunnelList   string
	discoverMode string
	basePort     string
	h2Connect    bool
)

type tunnelResult struct {
	name string
	port int
	err  error
}

func main() {
	flag.StringVar(&tunnelList, "tunnel", "all", "tunnel list: quic,http2,ssh2 or all")
	flag.StringVar(&discoverMode, "discover", "udp", "discover mode: udp / mdns")
	flag.StringVar(&basePort, "port", "auto", "base listen port, auto = kernel random scattered ports")
	flag.BoolVar(&h2Connect, "h2.connect", true, "http2: use H2 CONNECT native multiplex")
	flag.Parse()

	// 用来存端口，不再直接操作ann
	var quicPort, h2Port, sshPort, tlsServerPort int
	tlsServerPort = 18686

	// 优先启动CRL/TLS证书服务，提供本地自签名证书和CRL下载，放置和Tunnel三个服务的随机端口碰撞
	certSrv := core.NewTlsCertServer()
	if err := certSrv.Start(":" + strconv.Itoa(tlsServerPort)); err != nil {
		panic(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type tunnel struct {
		portOffset int
		// 改动：start 返回端口 int
		start func(ctx context.Context, addr string) (int, error)
	}

	tunnelMap := map[string]tunnel{
		"quic": {
			start: func(ctx context.Context, addr string) (int, error) {
				cert, err := core.GenSelfSignedTLS()
				if err != nil {
					return 0, fmt.Errorf("gen quic tls: %w", err)
				}
				return core.NewQuicServer(ctx, addr, cert)
			},
		},
		"http2": {
			start: func(ctx context.Context, addr string) (int, error) {
				cert, err := core.GenSelfSignedTLS()
				if err != nil {
					return 0, fmt.Errorf("gen http2 tls: %w", err)
				}
				svr := core.NewHTTP2Server(ctx, addr, h2Connect)
				return svr.ServeTLS(ctx, cert)
			},
		},
		"ssh2": {
			start: func(ctx context.Context, addr string) (int, error) {
				signer, err := core.GenSSHHostSigner()
				if err != nil {
					return 0, fmt.Errorf("gen ssh host key: %w", err)
				}
				return core.NewSsh2Server(ctx, addr, signer)
			},
		},
	}

	var runList []string
	if tunnelList == "all" {
		runList = []string{"quic", "http2", "ssh2"}
	} else {
		runList = splitComma(tunnelList)
	}

	resultCh := make(chan tunnelResult, len(runList))
	var wg sync.WaitGroup

	for _, name := range runList {
		tunnel, ok := tunnelMap[name]
		if !ok {
			fmt.Printf("skip unknown tunnel: %s\n", name)
			continue
		}

		var listenAddr string
		if basePort == "auto" {
			listenAddr = "0.0.0.0:0"
		} else {
			var base int
			if _, err := fmt.Sscanf(basePort, "%d", &base); err != nil {
				fmt.Fprintf(os.Stderr, "invalid port %s\n", basePort)
				os.Exit(1)
			}
			off := tunnelMap[name].portOffset
			listenAddr = fmt.Sprintf("0.0.0.0:%d", base+off)
		}

		wg.Add(1)
		go func(n string, addr string, fn func(ctx context.Context, a string) (int, error)) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					resultCh <- tunnelResult{name: n, err: fmt.Errorf("panic: %v", r)}
				}
			}()

			fmt.Printf("[proxy.server] starting %s on %s ...\n", n, addr)
			port, err := fn(ctx, addr)
			if err != nil {
				resultCh <- tunnelResult{name: n, err: err}
				return
			}
			fmt.Printf("[proxy.server] %s listen on port %d\n", n, port)
			resultCh <- tunnelResult{name: n, port: port}
		}(name, listenAddr, tunnel.start)
	}

	readyCount := 0
	timeoutCtx, timeoutCancel := context.WithTimeout(ctx, 5*time.Second)
	defer timeoutCancel()

	for readyCount < len(runList) {
		select {
		case <-timeoutCtx.Done():
			fmt.Fprintf(os.Stderr, "timeout waiting tunnel start\n")
			os.Exit(1)
		case res := <-resultCh:
			if res.err != nil {
				fmt.Fprintf(os.Stderr, "[%s] start failed: %v\n", res.name, res.err)
				os.Exit(1)
			}
			switch res.name {
			case "quic":
				quicPort = res.port
			case "http2":
				h2Port = res.port
			case "ssh2":
				sshPort = res.port
			}
			readyCount++
		}
	}

	// 收集完端口，交给 discovery 内部拼接IP:port 生成 ann
	ann, err := discovery.BuildAnnounceWithPorts(quicPort, h2Port, sshPort, tlsServerPort, "1.0.0")
	if err != nil {
		fmt.Fprintf(os.Stderr, "build announce failed: %v\n", err)
		os.Exit(1)
	}

	// 打印给你看
	fmt.Printf("quic: %s, http2: %s, ssh2: %s, cert_server: %s\n", ann.QUICAddr, ann.HTTP2Addr, ann.SSH2Addr, ann.CertServerAddr)

	var announcer discovery.Announcer
	switch discoverMode {
	case "udp":
		announcer = discovery.NewUDPAnnouncer(ann, 2*time.Second)
	case "mdns":
		announcer = discovery.NewMdnsAnnouncer(ann)
	default:
		fmt.Fprintf(os.Stderr, "unknown discover mode %s\n", discoverMode)
		os.Exit(1)
	}
	if err := announcer.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "announcer start failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("[proxy.server] discovery announcer running")

	// 信号处理
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	fmt.Println("\nreceive shutdown signal...")

	_ = announcer.Stop()
	cancel()

	fmt.Println("waiting tunnels shutdown...")
	wg.Wait()
	fmt.Println("all done")
}

func splitComma(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
