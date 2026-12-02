package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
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

func main() {
	flag.StringVar(&tunnelList, "tunnel", "all", "tunnel list: quic,http2,ssh2 or all")
	flag.StringVar(&discoverMode, "discover", "mdns", "discover mode: broadcast / mdns")
	flag.StringVar(&basePort, "port", "10000", "base listen port")
	flag.BoolVar(&h2Connect, "h2.connect", true, "http2: use H2 CONNECT native multiplex")
	flag.Parse()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type tunnel struct {
		portOffset int
		run        func(ctx context.Context, addr string) error
	}
	tunnelMap := map[string]tunnel{
		"quic": {
			portOffset: 0,
			run: func(ctx context.Context, addr string) error {
				cert, err := core.GenSelfSignedTLS()
				if err != nil {
					return fmt.Errorf("gen quic tls: %w", err)
				}
				return core.NewQuicServer(ctx, addr, cert)
			},
		},
		"http2": {
			portOffset: 1,
			run: func(ctx context.Context, addr string) error {
				cert, err := core.GenSelfSignedTLS()
				if err != nil {
					return fmt.Errorf("gen http2 tls: %w", err)
				}
				svr := core.NewHTTP2Server(ctx, addr, h2Connect)
				return svr.ServeTLS(ctx, cert)
			},
		},
		"ssh2": {
			portOffset: 2,
			run: func(ctx context.Context, addr string) error {
				signer, err := core.GenSSHHostSigner()
				if err != nil {
					return fmt.Errorf("gen ssh host key: %w", err)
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

	ann := &discovery.TunnelAnnounce{Version: "1.0.0"}
	var wg sync.WaitGroup

	for _, name := range runList {
		tunnel, ok := tunnelMap[name]
		if !ok {
			fmt.Printf("skip unknown tunnel: %s\n", name)
			continue
		}
		addr := fmt.Sprintf("0.0.0.0:%s", addPortOffset(basePort, tunnel.portOffset))
		fmt.Printf("[proxy.server] start %s on %s\n", name, addr)

		switch name {
		case "quic":
			ann.QUICAddr = addr
		case "http2":
			ann.HTTP2Addr = addr
		case "ssh2":
			ann.SSH2Addr = addr
		}

		wg.Add(1)
		go func(n string, a string, fn func(ctx context.Context, addr string) error) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					fmt.Printf("[%s] panic recovered: %v\n", r)
				}
			}()
			err := fn(ctx, a)
			if err != nil && ctx.Err() == nil {
				fmt.Printf("[%s] exit error: %v\n", n, err)
			} else {
				fmt.Printf("[%s] stopped\n", n)
			}
		}(name, addr, tunnel.run)
	}

	// 启动公告器
	var announcer discovery.Announcer
	switch discoverMode {
	case "broadcast":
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

	// 信号监听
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

func addPortOffset(base string, off int) string {
	var port int
	fmt.Sscanf(base, "%d", &port)
	return fmt.Sprintf("%d", port+off)
}
