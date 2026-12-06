package labserver

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestStrictHTTP1FramingPolicy(t *testing.T) {
	tests := []struct {
		name   string
		fields http.Header
		reject bool
	}{
		{"neither field", nil, false},
		{"length only", http.Header{"Content-Length": {"5"}}, false},
		{"coding only", http.Header{"Transfer-Encoding": {"chunked"}}, false},
		{"both fields present", http.Header{"Content-Length": nil, "Transfer-Encoding": nil}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := http.ValidateHTTP1RequestFraming(tt.fields)
			if (err != nil) != tt.reject {
				t.Errorf("framing-policy error = %v, want rejection %v", err, tt.reject)
			}
		})
	}
}

func TestInvalidConfig(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Config)
	}{
		{"wildcard IP", func(cfg *Config) { cfg.Address = "0.0.0.0:0" }},
		{"non-loopback IP", func(cfg *Config) { cfg.Address = "192.0.2.1:0" }},
		{"non-default loopback IP", func(cfg *Config) { cfg.Address = "127.0.0.2:0" }},
		{"hostname", func(cfg *Config) { cfg.Address = "localhost:0" }},
		{"port", func(cfg *Config) { cfg.Address = "127.0.0.1:65536" }},
		{"read deadline", func(cfg *Config) { cfg.ReadTimeout = 0 }},
		{"header deadline exceeds read deadline", func(cfg *Config) { cfg.HeaderTimeout = 8 * time.Second }},
		{"header bytes", func(cfg *Config) { cfg.MaxHeaderBytes = 65537 }},
		{"header count", func(cfg *Config) { cfg.MaxHeaderValues = 0 }},
		{"body bytes", func(cfg *Config) { cfg.MaxBodyBytes = 1048577 }},
		{"connections", func(cfg *Config) { cfg.MaxConnections = 65 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			tt.change(&cfg)
			server, err := Start(cfg, nil)
			if err == nil {
				server.Close()
				t.Fatal("invalid configuration was accepted")
			}
		})
	}
}

func TestLoopbackRoutes(t *testing.T) {
	server := startTestServer(t, DefaultConfig())
	conn, reader := dialTestServer(t, server)
	tests := []struct {
		method string
		path   string
		header string
		status int
		body   string
		allow  string
	}{
		{"GET", "/health", "", 200, "ok\n", ""},
		{"HEAD", "/health", "", 200, "", ""},
		{"GET", "/info", "", 200, "{\"name\":\"HTTP Server Laboratory\",\"protocol\":\"HTTP/1.1\"}\n", ""},
		{"GET", "/headers", "X-Lab-Label: hello\r\nX-Unrelated: omitted\r\n", 200, "{\"label\":\"hello\"}\n", ""},
		{"GET", "/headers", "x-LaB-LaBeL: café\r\n", 200, "{\"label\":\"café\"}\n", ""},
		{"GET", "/headers", "", 200, "{\"label\":\"\"}\n", ""},
		{"GET", "/headers", "X-Lab-Label: \"\r\n", 200, "{\"label\":\"\\\"\"}\n", ""},
		{"GET", "/headers", "X-Lab-Label: " + strings.Repeat("a", 129) + "\r\n", 400, "", ""},
		{"GET", "/headers", "X-Lab-Label: hello\r\nX-Lab-Label: again\r\n", 400, "", ""},
		{"GET", "/headers", "X-Lab-Label: two\twords\r\n", 400, "", ""},
		{"GET", "/health/", "", 404, "", ""},
		{"GET", "/%68ealth", "", 404, "", ""},
		{"GET", "/absent", "", 404, "", ""},
		{"POST", "/info", "", 405, "", "GET, HEAD"},
		{"GET", "/digest", "", 405, "", "POST"},
		{"GET", "/stream?chunks=1&chunks=2", "", 400, "", ""},
		{"GET", "/stream?unknown=1", "", 400, "", ""},
		{"GET", "/stream?chunks=65", "", 400, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			head := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: localhost\r\n%s\r\n", tt.method, tt.path, tt.header)
			if _, err := io.WriteString(conn, head); err != nil {
				t.Fatal(err)
			}
			resp, body := readTestResponse(t, reader, tt.method)
			if resp.StatusCode != tt.status || resp.Proto != "HTTP/1.1" || resp.Close {
				t.Fatalf("got %s %s with close=%v, want HTTP/1.1 %d on a reusable connection", resp.Proto, resp.Status, resp.Close, tt.status)
			}
			if tt.status == 200 && body != tt.body {
				t.Fatalf("response body = %q, want %q", body, tt.body)
			}
			if got := resp.Header.Get("Allow"); got != tt.allow {
				t.Errorf("Allow = %q, want %q", got, tt.allow)
			}
			if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
				t.Error("missing application response headers")
			}
			if _, err := http.ParseTime(resp.Header.Get("Date")); err != nil {
				t.Errorf("missing or invalid Date response header: %v", err)
			}
			if tt.method == http.MethodHead && tt.path == "/health" && resp.ContentLength != 3 {
				t.Errorf("HEAD content length = %d, want 3", resp.ContentLength)
			}
		})
	}
	if _, err := io.WriteString(conn, "GET /health HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, body := readTestResponse(t, reader, http.MethodGet)
	if resp.StatusCode != 200 || body != "ok\n" || !resp.Close {
		t.Fatalf("explicit connection close produced %s, body %q, close=%v", resp.Status, body, resp.Close)
	}
	expectPeerClosed(t, reader)
}

func TestLoopbackDigestBodies(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxBodyBytes = 32
	server := startTestServer(t, cfg)
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{}}
	t.Cleanup(client.CloseIdleConnections)
	endpoint := "http://" + server.Addr().String() + "/digest"
	tests := []struct {
		name    string
		payload string
		chunked bool
		status  int
	}{
		{"empty fixed size", "", false, 200},
		{"single-byte fixed size", "a", false, 200},
		{"fixed size at the limit", strings.Repeat("a", 32), false, 200},
		{"chunked at the limit", strings.Repeat("b", 32), true, 200},
		{"oversized fixed size", strings.Repeat("c", 33), false, 413},
		{"oversized chunked", strings.Repeat("d", 33), true, 413},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body io.Reader = strings.NewReader(tt.payload)
			if tt.chunked {
				// Wrap the reader so the Go client encodes a body of unknown length.
				body = struct{ io.Reader }{body}
			}
			resp, err := client.Post(endpoint, "application/octet-stream", body)
			if err != nil {
				t.Fatal(err)
			}
			data := readTestBody(t, resp)
			if resp.StatusCode != tt.status {
				t.Fatalf("status = %d, want %d, body = %q", resp.StatusCode, tt.status, data)
			}
			if tt.status == 200 {
				expected := fmt.Sprintf("{\"bytes\":%d,\"sha256\":\"%x\"}\n", len(tt.payload), sha256.Sum256([]byte(tt.payload)))
				if data != expected {
					t.Errorf("response = %q, want %q", data, expected)
				}
			}
		})
	}

	t.Run("truncated fixed-size body", func(t *testing.T) {
		conn, reader := dialTestServer(t, server)
		if _, err := io.WriteString(conn, "POST /digest HTTP/1.1\r\nHost: localhost\r\nContent-Length: 4\r\n\r\na"); err != nil {
			t.Fatal(err)
		}
		if err := conn.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		resp, body := readTestResponse(t, reader, http.MethodPost)
		if resp.StatusCode != 400 || !resp.Close || strings.Contains(body, "sha256") {
			t.Errorf("truncated body produced %s, close=%v, body=%q", resp.Status, resp.Close, body)
		}
	})
	t.Run("identical zero-length declarations", func(t *testing.T) {
		conn, reader := dialTestServer(t, server)
		const request = "POST /digest HTTP/1.1\r\nHost: localhost\r\nContent-Length: 0\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
		if _, err := io.WriteString(conn, request); err != nil {
			t.Fatal(err)
		}
		resp, body := readTestResponse(t, reader, http.MethodPost)
		expected := fmt.Sprintf("{\"bytes\":0,\"sha256\":\"%x\"}\n", sha256.Sum256(nil))
		if resp.StatusCode != 200 || body != expected || !resp.Close {
			t.Errorf("zero-length body produced %s, close=%v, body=%q", resp.Status, resp.Close, body)
		}
	})
}

func TestLoopbackChunkedBodyRejection(t *testing.T) {
	server := startTestServer(t, DefaultConfig())
	for _, tt := range []struct {
		name string
		body string
	}{
		{"invalid block size", "q\r\n"},
		{"missing terminator", "1\r\na\r\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			conn, reader := dialTestServer(t, server)
			const header = "POST /digest HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: chunked\r\n\r\n"
			if _, err := io.WriteString(conn, header+tt.body); err != nil {
				t.Fatal(err)
			}
			if err := conn.CloseWrite(); err != nil {
				t.Fatal(err)
			}
			resp, body := readTestResponse(t, reader, http.MethodPost)
			if resp.StatusCode != 400 || !resp.Close || strings.Contains(body, "sha256") {
				t.Errorf("incomplete or invalid body produced %s, close=%v, body=%q", resp.Status, resp.Close, body)
			}
		})
	}
}

func TestLoopbackStream(t *testing.T) {
	server := startTestServer(t, DefaultConfig())
	conn, reader := dialTestServer(t, server)
	if _, err := io.WriteString(conn, "HEAD /stream HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	head, body := readTestResponse(t, reader, http.MethodHead)
	if head.StatusCode != 200 || body != "" || head.Header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("stream HEAD produced %s and body %q", head.Status, body)
	}
	if _, err := io.WriteString(conn, "GET /stream?chunks=8 HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || len(resp.TransferEncoding) != 1 || resp.TransferEncoding[0] != "chunked" {
		t.Fatalf("stream produced %s with framing %v", resp.Status, resp.TransferEncoding)
	}

	first := make([]byte, streamChunkSize)
	if _, err := io.ReadFull(resp.Body, first); err != nil {
		t.Fatal(err)
	}
	if string(first) != streamChunk {
		t.Fatal("first block payload is incorrect")
	}
	firstRead := time.Now()
	rest, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(rest) != strings.Repeat(streamChunk, 7) {
		t.Fatalf("rest length = %d, want %d, with the expected repeated block", len(rest), streamChunkSize*7)
	}
	if elapsed := time.Since(firstRead); elapsed < streamInterval {
		t.Errorf("stream completed %v after its first block, expected incremental writes", elapsed)
	}

	// A second request after draining the stream establishes normal connection reuse.
	if _, err := io.WriteString(conn, "GET /health HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	health, body := readTestResponse(t, reader, http.MethodGet)
	if health.StatusCode != 200 || body != "ok\n" {
		t.Errorf("post-stream request produced %s and body %q", health.Status, body)
	}
}

func TestLoopbackStreamMaximum(t *testing.T) {
	server := startTestServer(t, DefaultConfig())
	conn, reader := dialTestServer(t, server)
	const request = "GET /stream?chunks=64 HTTP/1.1\r\nHost: localhost\r\n\r\n"
	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	block := make([]byte, 16*1024)
	for blockIndex := range 64 {
		if _, err := io.ReadFull(resp.Body, block); err != nil {
			t.Fatalf("read stream block %d: %v", blockIndex+1, err)
		}
		if string(block) != streamChunk {
			t.Fatalf("stream block %d has unexpected contents", blockIndex+1)
		}
	}
	if n, err := resp.Body.Read(block); n != 0 || err != io.EOF {
		t.Errorf("expected stream to end at 1 MiB, got %d extra bytes and error %v", n, err)
	}
}

func TestLoopbackStreamEarlyDisconnect(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxConnections = 1
	server := startTestServer(t, cfg)
	conn, reader := dialTestServer(t, server)
	if _, err := io.WriteString(conn, "GET /stream?chunks=64 HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if _, err := io.CopyN(io.Discard, resp.Body, 16*1024); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	// With one slot, health can respond here only after the stream
	// connection releases its slot. Allow less than a full paced stream.
	next, nextReader := dialTestServer(t, server)
	if err := next.SetDeadline(time.Now().Add(1200 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(next, "GET /health HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	health, body := readTestResponse(t, nextReader, http.MethodGet)
	if health.StatusCode != 200 || body != "ok\n" {
		t.Fatalf("request after disconnect produced %s and body %q", health.Status, body)
	}
}

func TestLoopbackFragmentedRequest(t *testing.T) {
	server := startTestServer(t, DefaultConfig())
	conn, reader := dialTestServer(t, server)
	for _, part := range []string{"GET /he", "alth HTTP/1.1\r\nHo", "st: localhost\r\n\r\n"} {
		if _, err := io.WriteString(conn, part); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	resp, data := readTestResponse(t, reader, http.MethodGet)
	if resp.StatusCode != 200 || data != "ok\n" {
		t.Fatalf("fragmented request produced %s and body %q", resp.Status, data)
	}
}

func TestLoopbackRequestRejection(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxHeaderBytes = 1024
	cfg.MaxHeaderValues = 4
	server := startTestServer(t, cfg)
	var extraHeaders strings.Builder
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&extraHeaders, "X-Example-%d: value\r\n", i)
	}
	for _, tt := range []struct {
		name    string
		request string
		status  int
	}{
		{"missing Host", "GET /health HTTP/1.1\r\n\r\n", 400},
		{"invalid method token", "G@T /health HTTP/1.1\r\nHost: localhost\r\n\r\n", 400},
		{"invalid version syntax", "GET /health HTTP/1.Z\r\nHost: localhost\r\n\r\n", 400},
		{"invalid path escape", "GET /broken% HTTP/1.1\r\nHost: localhost\r\n\r\n", 400},
		{"invalid header syntax", "GET /health HTTP/1.1\r\nHost: localhost\r\nX-Broken\r\n\r\n", 400},
		{"large request target", "GET /" + strings.Repeat("a", 8192) + " HTTP/1.1\r\nHost: localhost\r\n\r\n", 431},
		{"large header", "GET /health HTTP/1.1\r\nHost: localhost\r\nX-Example: " + strings.Repeat("a", 8192) + "\r\n\r\n", 431},
		{"header count", "GET /health HTTP/1.1\r\nHost: localhost\r\n" + extraHeaders.String() + "\r\n", 431},
		{"HTTP/1.0", "GET /health HTTP/1.0\r\n\r\n", 505},
		{"negative body length", "POST /digest HTTP/1.1\r\nHost: localhost\r\nContent-Length: -1\r\n\r\n", 400},
		{"overflowing body length", "POST /digest HTTP/1.1\r\nHost: localhost\r\nContent-Length: 9223372036854775808\r\n\r\n", 400},
		{"unsupported transfer coding", "POST /digest HTTP/1.1\r\nHost: localhost\r\nTransfer-Encoding: example\r\n\r\n", 501},
		{"bodyless route with a body", "GET /health HTTP/1.1\r\nHost: localhost\r\nContent-Length: 1\r\n\r\na", 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			conn, reader := dialTestServer(t, server)
			if _, err := io.WriteString(conn, tt.request); err != nil {
				t.Fatal(err)
			}
			resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tt.status {
				t.Errorf("status = %d, want %d", resp.StatusCode, tt.status)
			}
			// A parser-level 431 may be followed by a TCP reset when close
			// leaves oversized request bytes unread. Verify its response head.
			if tt.status == 431 && !resp.Close {
				t.Error("header limit response left the connection reusable")
			}
		})
	}
}

func TestLoopbackConnectionDeadlines(t *testing.T) {
	cfg := DefaultConfig()
	cfg.HeaderTimeout = 250 * time.Millisecond
	cfg.ReadTimeout = 600 * time.Millisecond
	cfg.IdleTimeout = 250 * time.Millisecond
	server := startTestServer(t, cfg)

	t.Run("idle keep-alive", func(t *testing.T) {
		conn, reader := dialTestServer(t, server)
		if _, err := io.WriteString(conn, "GET /health HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		resp, _ := readTestResponse(t, reader, http.MethodGet)
		if resp.StatusCode != 200 {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		expectPeerClosed(t, reader)
	})

	t.Run("unfinished header", func(t *testing.T) {
		conn, reader := dialTestServer(t, server)
		if _, err := io.WriteString(conn, "GET /health HTTP/1.1\r\nHost: local"); err != nil {
			t.Fatal(err)
		}
		expectPeerClosed(t, reader)
	})

	t.Run("unfinished body", func(t *testing.T) {
		conn, reader := dialTestServer(t, server)
		if _, err := io.WriteString(conn, "POST /digest HTTP/1.1\r\nHost: localhost\r\nContent-Length: 2\r\n\r\na"); err != nil {
			t.Fatal(err)
		}
		resp, _ := readTestResponse(t, reader, http.MethodPost)
		if resp.StatusCode != 408 || !resp.Close {
			t.Errorf("body deadline produced %s with close=%v", resp.Status, resp.Close)
		}
	})
}

func TestLoopbackStreamWriteDeadline(t *testing.T) {
	cfg := DefaultConfig()
	cfg.WriteTimeout = 250 * time.Millisecond
	cfg.MaxConnections = 1
	server := startTestServer(t, cfg)
	conn, reader := dialTestServer(t, server)
	if _, err := io.WriteString(conn, "GET /stream?chunks=64 HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	n, err := io.Copy(io.Discard, resp.Body)
	var timeout net.Error
	if n <= 0 || n >= 64*16*1024 || err == nil || (errors.As(err, &timeout) && timeout.Timeout()) {
		t.Fatalf("expected a partial stream ended by the peer, got %d bytes and error %v", n, err)
	}

	next, nextReader := dialTestServer(t, server)
	if _, err := io.WriteString(next, "GET /health HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	health, body := readTestResponse(t, nextReader, http.MethodGet)
	if health.StatusCode != 200 || body != "ok\n" {
		t.Fatalf("request after the stream timed out produced %s and body %q", health.Status, body)
	}
}

func TestLoopbackShutdownAtConnectionLimit(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxConnections = 1
	server := startTestServer(t, cfg)
	conn, reader := dialTestServer(t, server)
	if _, err := io.WriteString(conn, "GET /health HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, _ := readTestResponse(t, reader, http.MethodGet)
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	expectPeerClosed(t, reader)
	if err := server.Wait(); err != nil {
		t.Fatal(err)
	}
	if conn, err := net.DialTimeout("tcp", server.Addr().String(), 500*time.Millisecond); err == nil {
		conn.Close()
		t.Fatal("listener accepted a connection after shutdown")
	}
}

func startTestServer(t *testing.T, cfg Config) *Server {
	t.Helper()
	cfg.Address = "127.0.0.1:0"
	server, err := Start(cfg, nil)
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
	return server
}

func dialTestServer(t *testing.T, server *Server) (*net.TCPConn, *bufio.Reader) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", server.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return conn.(*net.TCPConn), bufio.NewReader(conn)
}

func readTestResponse(t *testing.T, reader *bufio.Reader, method string) (*http.Response, string) {
	t.Helper()
	resp, err := http.ReadResponse(reader, &http.Request{Method: method})
	if err != nil {
		t.Fatal(err)
	}
	return resp, readTestBody(t, resp)
}

func readTestBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func expectPeerClosed(t *testing.T, reader *bufio.Reader) {
	t.Helper()
	if _, err := reader.ReadByte(); err != io.EOF {
		t.Fatalf("expected peer connection closure, got %v", err)
	}
}
