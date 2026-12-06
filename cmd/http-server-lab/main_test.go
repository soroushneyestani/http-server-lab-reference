package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCommandFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		code int
		text string
	}{
		{"version", []string{"--version"}, 0, "http-server-lab 0.1.0"},
		{"help", []string{"--help"}, 0, "Usage of http-server-lab"},
		{"TLS needs CA path", []string{"--tls"}, 2, "--ca-file together"},
		{"CA path needs TLS", []string{"--ca-file", "lab-ca.pem"}, 2, "--ca-file together"},
		{"positional argument", []string{"unexpected"}, 2, "omit positional arguments"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			code := run(t.Context(), test.args, &output, &output)
			if code != test.code || !strings.Contains(output.String(), test.text) {
				t.Fatalf("exit %d, output %q", code, &output)
			}
		})
	}
}

func TestPublicCAFileIsExclusive(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "local-ca.pem")
	want := []byte("first certificate")
	if err := exportCA(filename, want); err != nil {
		t.Fatal(err)
	}
	if err := exportCA(filename, []byte("second certificate")); err == nil {
		t.Fatal("export overwrote an existing file")
	}
	got, err := os.ReadFile(filename)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("read unchanged file: %q, %v", got, err)
	}
}

func TestLoopbackTLS(t *testing.T) {
	caPath := filepath.Join(t.TempDir(), "local-ca.pem")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	stopped := make(chan int, 1)
	go func() {
		stopped <- run(ctx, []string{"--listen", "127.0.0.1:0", "--tls", "--ca-file", caPath}, writer, io.Discard)
		writer.Close()
	}()
	started := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(reader).ReadString('\n')
		started <- strings.TrimSpace(line)
	}()
	var endpoint string
	select {
	case line := <-started:
		var ok bool
		endpoint, ok = strings.CutPrefix(line, "listening https://127.0.0.1:")
		if !ok {
			t.Fatalf("unexpected ready line %q", line)
		}
		endpoint = "https://127.0.0.1:" + endpoint + "/health"
	case <-time.After(5 * time.Second):
		t.Fatal("server did not print its address")
	}
	ca, err := os.ReadFile(caPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, trusted := range []bool{false, true} {
		pool := x509.NewCertPool()
		if trusted && !pool.AppendCertsFromPEM(ca) {
			t.Fatal("generated trust anchor did not parse")
		}
		transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}
		client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
		response, err := client.Get(endpoint)
		transport.CloseIdleConnections()
		if !trusted {
			if response != nil {
				response.Body.Close()
			}
			var unknownAuthority x509.UnknownAuthorityError
			if !errors.As(err, &unknownAuthority) {
				t.Fatalf("expected trust verification failure, got %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(io.LimitReader(response.Body, 4))
		response.Body.Close()
		transport.CloseIdleConnections()
		if err != nil || response.StatusCode != 200 || string(body) != "ok\n" ||
			response.Proto != "HTTP/1.1" || response.TLS.Version != tls.VersionTLS13 {
			t.Fatalf("unexpected trusted response: %s %d body %q, read error %v",
				response.Proto, response.StatusCode, body, err)
		}
	}
	cancel()
	select {
	case code := <-stopped:
		if code != 0 {
			t.Fatalf("shutdown exit = %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop after cancellation")
	}
}
