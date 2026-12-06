# HTTP Server Laboratory

HTTP Server Laboratory is a Go application for exploring HTTP/1.1 on your own computer. It shows how request headers, persistent connections, streamed bodies, timeouts, and local TLS fit together. A separate command measures latency and throughput against its own in-process loopback server.

## Run a native binary

The v0.1.0 artifact set targets Linux amd64 and Windows amd64. Download the server and, optionally, the load generator for your operating system. Verify the files against the release checksum manifest before running them. [Artifact verification](docs/TESTING.md#verify-downloaded-artifacts)

On Linux, give the downloaded server execute permission, then start it.

```sh
chmod +x http-server-lab-linux-amd64
./http-server-lab-linux-amd64 --listen 127.0.0.1:8080
```

On Windows, run the executable from PowerShell.

```powershell
.\http-server-lab-windows-amd64.exe --listen 127.0.0.1:8080
```

## Build from source

Install Go 1.27.4 and Python 3.13, then run these commands from the source directory. Use `curl.exe` in PowerShell where `curl` is an alias. The build wrapper verifies Go's upstream source and applies the laboratory's request framing policy at compile time. Packaged binaries run directly. [Go installation](https://go.dev/doc/install), [Framing decision](docs/adr/0002-request-framing-policy.md)

```sh
python -B scripts/go_strict.py build ./cmd/http-server-lab ./cmd/http-server-lab-load
python -B scripts/go_strict.py run ./cmd/http-server-lab --listen 127.0.0.1:8080
```

## Try the routes

With the server running, call it in a second terminal with synthetic data.

```sh
curl --http1.1 http://127.0.0.1:8080/health
curl --http1.1 http://127.0.0.1:8080/info
curl --http1.1 -H 'X-Lab-Label: loopback-demo' http://127.0.0.1:8080/headers
curl --http1.1 --data-binary 'sample data' http://127.0.0.1:8080/digest
curl --http1.1 --no-buffer 'http://127.0.0.1:8080/stream?chunks=4'
```

The default listener is `127.0.0.1:8080`. `--listen` accepts `127.0.0.1` or `::1`, with IPv6 in brackets, as in `[::1]:8080`. Port `0` lets the system choose an available port. Use the address printed by the server, and stop it with Ctrl+C. `--help` prints usage and `--version` prints the server version. See the [request and response contract](docs/PROTOCOL.md).

## Local TLS

Choose a new path for the public CA certificate. The server generates fresh key material for the session and leaves private keys in memory. The demonstration requires TLS 1.3.

```sh
python -B scripts/go_strict.py run ./cmd/http-server-lab --listen 127.0.0.1:8443 --tls --ca-file lab-ca.pem
```

```sh
curl --http1.1 --cacert lab-ca.pem https://127.0.0.1:8443/health
```

Supply the CA to the demo client only. Use `127.0.0.1` or `::1` for a certificate-matching numeric TLS address. For each new session, use a fresh path for the generated certificate. See the [TLS trust model](docs/SECURITY.md#local-tls).

## Verify and measure

```sh
python -B scripts/go_strict.py test ./...
python -B scripts/go_strict.py vet ./...
python -B scripts/verify.py
python -B scripts/go_strict.py run ./cmd/http-server-lab-load --requests 400 --workers 4 --route health
python -B scripts/go_strict.py run ./cmd/http-server-lab-load --requests 400 --workers 4 --route health --close
python -B scripts/go_strict.py run ./cmd/http-server-lab-load --requests 40 --workers 4 --route stream --tls
```

The load command starts its own ephemeral IPv4 loopback server and accepts `health` and `stream` scenarios. Its JSON output reports success and error counts, throughput, latency percentiles, body bytes, new TCP connections, observed connection reuse, and Go and platform information. Keep-alive is the default. `--close` asks for a new connection per request. [Test instructions](docs/TESTING.md), [Recorded benchmarks](docs/BENCHMARKS.md)

Both commands use exit status `0` on success or help, `1` on runtime failure, and `2` for invalid flags or argument combinations. The load command includes failures during the measured workload in its JSON and exits with `1` when any occur.

## Limitations

- HTTP/1.1 and numeric loopback only. The lab has no HTTP/2, HTTP/3, proxying, routing framework, authentication, or internet-facing deployment support.
- The TLS mode uses a short-lived demonstration CA and no system trust store changes. Use it with synthetic traffic and a client configured with that CA.
- The stream route emits predictable local data with intentional pacing. Clients and the OS can coalesce application writes.
- The load command measures a small synthetic workload on one machine. Its results depend on that machine, Go version, and run configuration.
- HTTP parsing and message framing use Go `net/http` with a request framing policy applied at build time. Toolchain upgrades require revalidating the pinned source overlay.

## Documentation and license

See the [documentation index](docs/README.md), [troubleshooting guide](docs/TROUBLESHOOTING.md), [release notes](CHANGELOG.md), [MIT License](LICENSE), and [third-party notices](THIRD_PARTY_NOTICES.md).
