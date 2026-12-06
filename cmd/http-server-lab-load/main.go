// Command http-server-lab-load measures a server it creates on loopback.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/soroushneyestani/http-server-lab-reference/internal/labserver"
	"github.com/soroushneyestani/http-server-lab-reference/internal/localhosttls"
)

type options struct {
	requests int
	workers  int
	route    string
	tls      bool
	close    bool
}

type workload struct {
	path  string
	bytes int64
}

var workloads = map[string]workload{
	"health": {path: "/health", bytes: 3},
	"stream": {path: "/stream?chunks=4", bytes: 4 * 16 * 1024},
}

type sample struct {
	duration time.Duration
	reused   bool
	err      error
}

type report struct {
	Route       string  `json:"route"`
	TLS         bool    `json:"tls"`
	KeepAlive   bool    `json:"keep_alive"`
	HTTPVersion string  `json:"http_version"`
	Requests    int     `json:"requests"`
	Workers     int     `json:"workers"`
	Successful  int     `json:"successful"`
	Failed      int     `json:"failed"`
	Reused      int     `json:"reused_connections"`
	NewConns    int     `json:"new_connections"`
	Bytes       int64   `json:"response_bytes"`
	Elapsed     float64 `json:"elapsed_seconds"`
	Throughput  float64 `json:"requests_per_second"`
	P50         float64 `json:"p50_us"`
	P95         float64 `json:"p95_us"`
	P99         float64 `json:"p99_us"`
	GOOS        string  `json:"goos"`
	GOARCH      string  `json:"goarch"`
	GoVersion   string  `json:"go_version"`
	GOMAXPROCS  int     `json:"gomaxprocs"`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, diagnostics io.Writer) int {
	var opts options
	flags := flag.NewFlagSet("http-server-lab-load", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	flags.IntVar(&opts.requests, "requests", 400, "number of measured requests (1 through 10000)")
	flags.IntVar(&opts.workers, "workers", 4, "number of concurrent workers (1 through 32)")
	flags.StringVar(&opts.route, "route", "health", "built-in endpoint: health or stream")
	flags.BoolVar(&opts.tls, "tls", false, "measure a TLS 1.3 loopback listener")
	flags.BoolVar(&opts.close, "close", false, "use a new TCP connection for each request")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	target, ok := workloads[opts.route]
	if flags.NArg() != 0 || !ok || opts.requests < 1 || opts.requests > 10_000 ||
		opts.workers < 1 || opts.workers > 32 || opts.workers > opts.requests {
		fmt.Fprintln(diagnostics, "Choose health or stream, one to 10000 requests, and one to 32 workers without exceeding the request count.")
		return 2
	}
	result, err := measure(opts, target)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	if result.Failed > 0 {
		fmt.Fprintln(diagnostics, "One or more measured requests failed.")
		return 1
	}
	return 0
}

func measure(opts options, target workload) (report, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	config := labserver.DefaultConfig()
	config.Address = "127.0.0.1:0"
	scheme := "http"
	var serverTLS, clientTLS *tls.Config
	if opts.tls {
		identity, err := localhosttls.New(time.Now())
		if err != nil {
			return report{}, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(identity.CAPEM) {
			return report{}, errors.New("could not load the generated trust anchor")
		}
		serverTLS = identity.Server
		clientTLS = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13}
		scheme = "https"
	}
	server, err := labserver.Start(config, serverTLS)
	if err != nil {
		return report{}, err
	}
	defer server.Close()
	address := server.Addr().String()
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	var dials atomic.Int64
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, requested string) (net.Conn, error) {
			if requested != address {
				return nil, errors.New("only the benchmark listener is allowed")
			}
			conn, err := dialer.DialContext(ctx, network, address)
			if err == nil {
				dials.Add(1)
			}
			return conn, err
		},
		DisableKeepAlives:   opts.close,
		MaxIdleConnsPerHost: opts.workers,
		MaxConnsPerHost:     opts.workers,
		TLSClientConfig:     clientTLS,
		TLSHandshakeTimeout: 2 * time.Second,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	endpoint := scheme + "://" + address + target.path
	if warmup := request(ctx, client, endpoint, target.bytes); warmup.err != nil {
		return report{}, fmt.Errorf("warm-up request failed: %w", warmup.err)
	}
	samples := make([]sample, opts.requests)
	var workers sync.WaitGroup
	initialDials := dials.Load()
	start := time.Now()
	for offset := 0; offset < opts.workers; offset++ {
		workers.Go(func() {
			for index := offset; index < opts.requests; index += opts.workers {
				if err := ctx.Err(); err != nil {
					samples[index].err = err
					continue
				}
				samples[index] = request(ctx, client, endpoint, target.bytes)
			}
		})
	}
	workers.Wait()
	result := summarize(opts, target, time.Since(start), samples)
	result.NewConns = int(dials.Load() - initialDials)
	return result, nil
}

func request(ctx context.Context, client *http.Client, endpoint string, size int64) (result sample) {
	start := time.Now()
	var reused atomic.Bool
	defer func() {
		result.duration = time.Since(start)
		result.reused = reused.Load()
	}()
	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) { reused.Store(info.Reused) },
	}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, endpoint, nil)
	if err != nil {
		result.err = err
		return result
	}
	res, err := client.Do(req)
	if err != nil {
		result.err = err
		return result
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Proto != "HTTP/1.1" {
		result.err = fmt.Errorf("unexpected response: %s %d", res.Proto, res.StatusCode)
		return result
	}
	bytes, err := io.Copy(io.Discard, io.LimitReader(res.Body, size+1))
	if err != nil {
		result.err = err
	} else if bytes != size {
		result.err = fmt.Errorf("expected %d response bytes, received %d", size, bytes)
	}
	return result
}

func summarize(opts options, target workload, elapsed time.Duration, samples []sample) report {
	result := report{
		Route: opts.route, TLS: opts.tls, KeepAlive: !opts.close, HTTPVersion: "HTTP/1.1",
		Requests: opts.requests, Workers: opts.workers, Elapsed: elapsed.Seconds(),
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, GoVersion: runtime.Version(),
		GOMAXPROCS: runtime.GOMAXPROCS(0),
	}
	latencies := make([]time.Duration, 0, len(samples))
	for _, sample := range samples {
		if sample.err != nil {
			result.Failed++
			continue
		}
		latencies = append(latencies, sample.duration)
		if sample.reused {
			result.Reused++
		}
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	result.Successful = len(latencies)
	result.Bytes = int64(result.Successful) * target.bytes
	if result.Elapsed > 0 {
		result.Throughput = float64(result.Successful) / result.Elapsed
	}
	result.P50 = percentile(latencies, 50)
	result.P95 = percentile(latencies, 95)
	result.P99 = percentile(latencies, 99)
	return result
}

func percentile(sorted []time.Duration, percent int) float64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := (len(sorted)*percent + 99) / 100
	return float64(sorted[rank-1]) / float64(time.Microsecond)
}
