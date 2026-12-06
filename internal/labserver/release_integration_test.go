package labserver

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/soroushneyestani/http-server-lab-reference/internal/localhosttls"
)

func TestLoopbackFramingRejectionClosingConnections(t *testing.T) {
	server := startTestServer(t, DefaultConfig())
	tests := []struct {
		name   string
		fields http.Header
		suffix string
	}{
		{
			name: "simultaneous framing fields",
			fields: http.Header{
				"Content-Length":    {"1"},
				"Transfer-Encoding": {"chunked"},
			},
		},
		{
			name:   "different length declarations",
			fields: http.Header{"Content-Length": {"0", "1"}},
		},
		{
			name:   "malformed length with an inert trailing byte",
			fields: http.Header{"Content-Length": {"invalid"}},
			suffix: "!",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn, reader := dialTestServer(t, server)
			if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			// Write a single request head. No HTTP body or following request
			// is supplied. The status must arrive before the body deadline.
			request := bufio.NewWriter(conn)
			if _, err := io.WriteString(request, "POST /digest HTTP/1.1\r\nHost: localhost\r\n"); err != nil {
				t.Fatal(err)
			}
			if err := tt.fields.Write(request); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(request, "\r\n"+tt.suffix); err != nil {
				t.Fatal(err)
			}
			if err := request.Flush(); err != nil {
				t.Fatal(err)
			}
			if tt.suffix != "" {
				if err := conn.CloseWrite(); err != nil {
					t.Fatal(err)
				}
			}
			resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodPost})
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 400 || !resp.Close || resp.Header.Get("Cache-Control") != "" {
				t.Fatalf("want parser-level 400 and connection closure, got %s, close=%v, headers=%v",
					resp.Status, resp.Close, resp.Header)
			}
			body, err := io.ReadAll(io.LimitReader(resp.Body, 256))
			if err != nil || string(body) != "400 Bad Request" {
				t.Fatalf("want one parser error followed by EOF, got %q and error %v", body, err)
			}
			expectPeerClosed(t, reader)
		})
	}
}

func TestLoopbackConnectionCapacity(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxConnections = 1
	server := startTestServer(t, cfg)
	first, firstReader := dialTestServer(t, server)
	startPendingDigest(t, first, firstReader)

	second, secondReader := dialTestServer(t, server)
	sendHealthRequest(t, second)
	if err := second.SetReadDeadline(time.Now().Add(150 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	_, err := secondReader.Peek(1)
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("expected second request to wait while first used the only slot, got %v", err)
	}
	if err := second.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}

	finishPendingDigest(t, first, firstReader)
	resp, body := readTestResponse(t, secondReader, http.MethodGet)
	if resp.StatusCode != 200 || body != "ok\n" {
		t.Fatalf("expected queued health response, got %s and body %q", resp.Status, body)
	}
}

func TestLoopbackGracefulShutdownActiveRequest(t *testing.T) {
	server := startTestServer(t, DefaultConfig())
	conn, reader := dialTestServer(t, server)
	startPendingDigest(t, conn, reader)

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	shutdown := make(chan error, 1)
	go func() { shutdown <- server.Shutdown(ctx) }()
	select {
	case <-server.done:
		if err := server.Wait(); err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("shutdown did not stop the listener")
	}
	select {
	case err := <-shutdown:
		t.Fatalf("shutdown returned before the active body completed: %v", err)
	default:
	}
	if unexpected, err := net.DialTimeout("tcp", server.Addr().String(), 500*time.Millisecond); err == nil {
		unexpected.Close()
		t.Fatal("shutdown left the listener available to new connections")
	}

	finishPendingDigest(t, conn, reader)
	select {
	case err := <-shutdown:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("graceful shutdown did not finish")
	}
	expectPeerClosed(t, reader)
}

func TestLoopbackTLSFailedHandshakeReleasesSlot(t *testing.T) {
	identity, err := localhosttls.New(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Address = "127.0.0.1:0"
	cfg.MaxConnections = 1
	server, err := Start(cfg, identity.Server)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
		if err := server.Wait(); err != nil {
			t.Error(err)
		}
	})

	emptyTrust := x509.NewCertPool()
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	rejected, err := tls.DialWithDialer(dialer, "tcp", server.Addr().String(), &tls.Config{RootCAs: emptyTrust})
	if rejected != nil {
		rejected.Close()
	}
	var unknownAuthority x509.UnknownAuthorityError
	if !errors.As(err, &unknownAuthority) {
		t.Fatalf("expected certificate trust rejection, got %v", err)
	}

	trusted := x509.NewCertPool()
	if !trusted.AppendCertsFromPEM(identity.CAPEM) {
		t.Fatal("generated trust anchor did not parse")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: trusted}}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	resp, err := client.Get("https://" + server.Addr().String() + "/health")
	if err != nil {
		t.Fatal(err)
	}
	body := readTestBody(t, resp)
	if resp.StatusCode != 200 || body != "ok\n" || resp.TLS == nil ||
		resp.TLS.Version != tls.VersionTLS13 || len(resp.TLS.VerifiedChains) == 0 {
		t.Fatalf("expected a verified TLS 1.3 health response after slot release, got %s, body %q, TLS %+v",
			resp.Status, body, resp.TLS)
	}
}

func startPendingDigest(t *testing.T, conn net.Conn, reader *bufio.Reader) {
	t.Helper()
	const head = "POST /digest HTTP/1.1\r\nHost: localhost\r\nContent-Length: 4\r\nExpect: 100-continue\r\nConnection: close\r\n\r\n"
	if _, err := io.WriteString(conn, head); err != nil {
		t.Fatal(err)
	}
	resp, body := readTestResponse(t, reader, http.MethodPost)
	if resp.StatusCode != http.StatusContinue || body != "" {
		t.Fatalf("expected interim response from active digest handler, got %s with body %q", resp.Status, body)
	}
}

func finishPendingDigest(t *testing.T, conn net.Conn, reader *bufio.Reader) {
	t.Helper()
	const payload = "test"
	if _, err := io.WriteString(conn, payload); err != nil {
		t.Fatal(err)
	}
	resp, body := readTestResponse(t, reader, http.MethodPost)
	expected := fmt.Sprintf("{\"bytes\":4,\"sha256\":\"%x\"}\n", sha256.Sum256([]byte(payload)))
	if resp.StatusCode != 200 || body != expected || !resp.Close {
		t.Fatalf("final digest produced %s, body %q, close=%v", resp.Status, body, resp.Close)
	}
}

func sendHealthRequest(t *testing.T, conn net.Conn) {
	t.Helper()
	if _, err := io.WriteString(conn, "GET /health HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
}
