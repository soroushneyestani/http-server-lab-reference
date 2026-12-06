package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/soroushneyestani/http-server-lab-reference/internal/labserver"
	"github.com/soroushneyestani/http-server-lab-reference/internal/localhosttls"
)

const version = "0.1.0"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, out, diagnostics io.Writer) int {
	config := labserver.DefaultConfig()
	flags := flag.NewFlagSet("http-server-lab", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	flags.StringVar(&config.Address, "listen", config.Address, "numeric loopback address and port (0 selects a free port)")
	useTLS := flags.Bool("tls", false, "start a local TLS 1.3 demonstration")
	caPath := flags.String("ca-file", "", "new file for the demo's public CA certificate")
	showVersion := flags.Bool("version", false, "show the version")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || *useTLS != (*caPath != "") {
		fmt.Fprintln(diagnostics, "Supply --tls and --ca-file together and omit positional arguments.")
		return 2
	}
	if *showVersion {
		if _, err := fmt.Fprintln(out, "http-server-lab "+version); err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		return 0
	}
	if err := serve(ctx, config, *caPath, out); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, config labserver.Config, caPath string, out io.Writer) error {
	var tlsConfig *tls.Config
	var ca []byte
	scheme := "http"
	if caPath != "" {
		identity, err := localhosttls.New(time.Now())
		if err != nil {
			return err
		}
		tlsConfig, ca = identity.Server, identity.CAPEM
		scheme = "https"
	}
	server, err := labserver.Start(config, tlsConfig)
	if err != nil {
		return err
	}
	defer server.Close()
	if caPath != "" {
		if err := exportCA(caPath, ca); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(out, "listening %s://%s\n", scheme, server.Addr()); err != nil {
		return err
	}
	wait := make(chan error, 1)
	go func() { wait <- server.Wait() }()
	select {
	case err := <-wait:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		return <-wait
	}
}

func exportCA(path string, certificate []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create new public CA file: %w", err)
	}
	_, writeErr := file.Write(certificate)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write public CA certificate: %w", err)
	}
	return nil
}
