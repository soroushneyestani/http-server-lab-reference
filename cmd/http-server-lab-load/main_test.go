package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
)

func TestLoadBounds(t *testing.T) {
	for _, args := range [][]string{
		{"--requests", "10001"}, {"--workers", "33"}, {"--requests", "2", "--workers", "3"},
		{"--route", "headers"}, {"--target", "http://127.0.0.1"}, {"unexpected"}, {"--requests", "0"},
	} {
		if code := run(args, io.Discard, io.Discard); code != 2 {
			t.Errorf("run(%v) = %d, want 2", args, code)
		}
	}
}

func TestSelfHostedLoad(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		args  []string
		size  int64
		close bool
	}{
		{"health", []string{"--route", "health"}, 3, false},
		{"stream over TLS", []string{"--route", "stream", "--tls"}, 65536, false},
		{"fresh connections", []string{"--close"}, 3, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			args := append([]string{"--requests", "8", "--workers", "2"}, scenario.args...)
			var output, diagnostics bytes.Buffer
			if code := run(args, &output, &diagnostics); code != 0 {
				t.Fatalf("exit %d: %s", code, &diagnostics)
			}
			var got report
			if err := json.Unmarshal(output.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Successful != 8 || got.Failed != 0 || got.Bytes != 8*scenario.size ||
				got.HTTPVersion != "HTTP/1.1" || got.KeepAlive == scenario.close || got.Throughput <= 0 ||
				got.P50 < 0 || got.P95 < got.P50 || got.P99 < got.P95 {
				t.Fatalf("unexpected load report: %+v", got)
			}
			if scenario.close && (got.Reused != 0 || got.NewConns != 8) {
				t.Fatalf("fresh-connection scenario: %+v", got)
			}
			if !scenario.close && got.Reused < 1 {
				t.Fatalf("keep-alive scenario: %+v", got)
			}
		})
	}
}

func TestSuccessfulLatencyDistribution(t *testing.T) {
	samples := []sample{
		{duration: 9 * time.Millisecond},
		{duration: 2 * time.Millisecond, reused: true},
		{duration: time.Millisecond},
		{duration: time.Second, err: errors.New("request failed")},
	}
	got := summarize(options{requests: 4, workers: 2}, workload{bytes: 3}, time.Second, samples)
	if got.Successful != 3 || got.Failed != 1 || got.Reused != 1 || got.Bytes != 9 ||
		got.P50 != 2000 || got.P95 != 9000 || got.P99 != 9000 || got.Throughput != 3 {
		t.Fatalf("unexpected summary: %+v", got)
	}
	if got := percentile(nil, 50); got != 0 {
		t.Fatalf("empty latency distribution = %v", got)
	}
}
