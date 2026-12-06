# Reproducing the loopback baseline

The load command starts its own server on an ephemeral IPv4 loopback port. A run uses one process for both ends, creates a fresh transport, performs one unmeasured warm-up, then shares that transport across a fixed number of workers. It consumes each response before reuse and validates HTTP/1.1, the status, and the complete response length. It accepts no target address. The `--close` option disables reuse and uses a new TCP connection for each request.

```sh
CGO_ENABLED=0 python -B scripts/go_strict.py build -trimpath -buildvcs=false -o bin/http-server-lab-load ./cmd/http-server-lab-load
./bin/http-server-lab-load --requests 4000 --workers 8
./bin/http-server-lab-load --requests 4000 --workers 8 --tls
./bin/http-server-lab-load --requests 400 --workers 8
./bin/http-server-lab-load --requests 400 --workers 8 --close
./bin/http-server-lab-load --route stream --requests 100 --workers 4
```

In PowerShell, set `$env:CGO_ENABLED = '0'` before the build, use `bin/http-server-lab-load.exe` as the output, and invoke `.\bin\http-server-lab-load.exe` with the same arguments. Repeat each command three times. The benchmark reads no input files and keeps the response buffer bounded. Build and startup time are outside the timed interval. The 30-second run deadline includes warm-up.

## Pre-publication baseline

Measured on 2026-12-06 with the strict Go 1.27.4 overlay and `CGO_ENABLED=0`, Windows NT build 10.0.26300, amd64, an Intel Core i5-13500H, and GOMAXPROCS 16. The native load executable used for these pre-publication measurements has SHA-256 `e619eb70e4eba835526c07ed66caa8e8a7948526aaf5e96671fe3bee96475b8a`. Check the v0.1.0 release manifest for the identities of the distribution binaries. Each table row summarizes three independent runs. All 26,700 measured requests succeeded with no failed samples. Warm-up requests are outside these totals.

| Workload | Requests × workers per run | Elapsed, s (range) | Requests/s, median (range) | p50 / p95 / p99, ms (ranges) | TCP connections opened / requests reusing a connection |
| --- | ---: | ---: | ---: | --- | ---: |
| Health HTTP | 4,000 × 8 | 0.059–0.073 | 63,964 (55,036–68,227) | 0 / 0.555–0.644 / 0.640–1.005 | 7 / 3,994–3,996 |
| Health TLS 1.3 | 4,000 × 8 | 0.093–0.127 | 32,701 (31,593–43,024) | 0 / 0.608–0.700 / 1.054–1.236 | 7 / 3,999–4,000 |
| Health HTTP, reuse | 400 × 8 | 0.007–0.008 | 57,086 (53,120–57,363) | 0 / 0.557–0.758 / 1.053–1.140 | 7 / 395–398 |
| Health HTTP, new connection | 400 × 8 | 0.040–0.045 | 9,823 (8,917–10,034) | 0.542–1.029 / 1.142–1.587 / 1.599–1.850 | 400 / 0 |
| Stream HTTP | 100 × 4 | 1.915–1.923 | 52.10 (51.99–52.23) | 76.49–76.77 / 77.39–78.09 / 77.52–78.32 | 3 / 97 |

The GET workloads send no request body. Health consumes 3 bytes per response. Streaming consumes 65,536 bytes in four application blocks, with a 25 ms pause between blocks. Percentiles use nearest rank over successful requests. The clock yielded equal start and end readings for at least half the health requests in the reuse runs. Those samples have a measured latency of zero at the available clock resolution. The connection count includes successful client TCP dials during the measured interval, including speculative dials. The reuse count tracks successful requests using an existing connection, which can include the warm-up connection.

The 400-request, 8-worker comparison yielded median rates of 57,086 requests/s with persistent connections and 9,823 requests/s with fresh connections. Both scenarios ran on the same host over plaintext HTTP with 3-byte responses. TLS connection reuse reduces the handshake contribution in the separate TLS scenario, and deliberate stream pacing dominates its scenario's per-request latency. Client and server share the same host resources in every run. CPU consumption, peak memory, and production resource overhead were outside this baseline. CI uses functional smoke workloads without throughput thresholds.
