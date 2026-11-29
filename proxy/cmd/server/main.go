package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"proxy/core"
)

func main() {
	transportName := flag.String("transport", "http2", "http2 / ssh2 / quic")
	port := flag.String("port", "8443", "listen port")
	autoCert := flag.Bool("auto-cert", true, "auto generate tls cert/ssh hostkey (memory, no file)")
	h2ConnectMode := flag.Bool("h2-connect", true, "http2: use H2 CONNECT native multiplex")
	flag.Parse()

	listenAddr := "0.0.0.0:" + *port

	var h2Port, sshPort, quicPort string
	switch *transportName {
	case "http2":
		h2Port = *port
	case "ssh2":
		sshPort = *port
	case "quic":
		quicPort = *port
	}

	ann, err := core.NewAnnouncer(h2Port, sshPort, quicPort)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create multicast announcer failed: %v\n", err)
		return
	}
	if err = ann.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "start multicast announcer failed: %v\n", err)
		return
	}

	fmt.Println("multicast announce running, interval 2s")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Println("\nreceived stop signal, closing announcer...")
		ann.Stop()
		os.Exit(0)
	}()

	switch *transportName {
	case "http2":
		if !*autoCert {
			fmt.Fprintf(os.Stderr, "http2 requires auto-cert=true for auto generation\n")
			return
		}
		cert, err := core.GenSelfSignedTLS()
		if err != nil {
			fmt.Fprintf(os.Stderr, "gen tls cert failed: %v\n", err)
			return
		}
		svr := core.NewHTTP2Server(listenAddr, *h2ConnectMode)
		err = svr.ServeTLS(cert)
		fmt.Println("http2 server exit:", err)

	case "ssh2":
		signer, err := core.GenSSHHostSigner()
		if err != nil {
			fmt.Fprintf(os.Stderr, "gen ssh host key failed: %v\n", err)
			return
		}
		err = core.NewSSH2Server(listenAddr, signer)
		fmt.Println("ssh2 server exit:", err)

	case "quic":
		if !*autoCert {
			fmt.Fprintf(os.Stderr, "quic requires auto-cert=true for auto generation\n")
			return
		}
		cert, err := core.GenSelfSignedTLS()
		if err != nil {
			fmt.Fprintf(os.Stderr, "gen tls cert failed: %v\n", err)
			return
		}
		err = core.NewQUICServer(listenAddr, cert)
		fmt.Println("quic server exit:", err)

	default:
		fmt.Fprintf(os.Stderr, "unknown transport %s\n", *transportName)
		return
	}

	ann.Stop()
}
