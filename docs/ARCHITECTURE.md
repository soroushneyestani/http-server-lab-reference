# Architecture

The command configures the listener, initializes optional TLS, and controls shutdown. The server package owns the HTTP/1.1 contract. The local load command makes HTTP requests through a real network listener and checks status, protocol version, and body length for each sample.

| Location | Responsibility |
| --- | --- |
| `cmd/http-server-lab/` | User-facing server command, bind options, TLS option, and lifecycle |
| `internal/labserver/` | Standard HTTP server configuration, loopback and connection limits, routing, and handlers |
| `internal/localhosttls/` | Ephemeral local CA, loopback TLS certificate, and CA certificate export data |
| `cmd/http-server-lab-load/` | Bounded local workloads and JSON measurements |
| `scripts/` | Verified Go build overlay, project verification, and source release packaging |
| `.github/workflows/` | Hosted verification and release-candidate evidence |
| `docs/adr/` | Design decisions |

## Request path

1. The listener accepts a connection on `127.0.0.1` or `::1`, subject to the active connection limit.
2. The standard library reads and parses HTTP/1.1 with the configured deadlines and header limits. The compile-time policy rejects simultaneous length and transfer-encoding fields after header parsing, before body framing or route dispatch. [Framing decision](adr/0002-request-framing-policy.md)
3. The application validates request semantics and dispatches to an exact path and method. Rejections that leave a request body unread ask the transport to close the connection.
4. The handler writes a bounded body or reads a bounded body incrementally. The transport handles HTTP response framing and persistent connections.
5. A healthy persistent connection is available for further requests until the client closes it or a server limit or deadline ends it.

## Streaming

The response stream reuses one 16 KiB data block, flushes during the response, and observes cancellation between writes. Response readers can observe progress without buffering the full response. Buffering in networks, clients, and terminals can change when progress appears. The digest handler feeds SHA-256 from the capped body reader using a 32 KiB copy buffer. These buffer sizes describe the handlers. The HTTP engine, TLS, and the Go runtime allocate additional memory. [Protocol contract](PROTOCOL.md#streaming-and-framing)

## TLS and measurement

The TLS demonstration creates a local CA and server identity for the session. The client explicitly trusts the generated public CA file. Certificates are independent of normal OS-wide trust. [Security model](SECURITY.md#local-tls)

The load command starts its own listener. Concurrent workers use a shared client that can reuse connections, or use `--close` for fresh connections. The command checks status, HTTP version, and expected body length before recording success, then reports its measured results in JSON. [Testing and measurements](TESTING.md#local-load-baseline)

## Design references

Go's `net/http` supplies request parsing, response framing, persistent connections, deadlines, and graceful shutdown. HTTP semantics and HTTP/1.1 framing are defined separately in the RFCs. Caddy informed the separation of transport, TLS, and handlers at a conceptual level. [HTTP engine decision](adr/0001-http-engine.md), [Go net/http](https://pkg.go.dev/net/http#Server), [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html), [RFC 9112](https://www.rfc-editor.org/rfc/rfc9112.html), [Caddy v2.11.9](https://github.com/caddyserver/caddy/releases/tag/v2.11.9)
