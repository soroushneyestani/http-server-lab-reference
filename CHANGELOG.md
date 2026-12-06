# Changelog

## v0.1.0

- Added a Go HTTP/1.1 server with numeric-loopback binding, exact routes, method handling, persistent connections, deadlines, and request and connection limits.
- Added a pinned Go build wrapper that applies an early request framing policy and records source provenance.
- Added deterministic response streaming and a request-body SHA-256 endpoint with bounded memory use.
- Added an opt-in TLS demonstration with a short-lived local CA, explicit client trust, and in-memory private keys.
- Added a self-starting local load command with JSON throughput, latency, transferred bytes, new TCP connections, and observed connection reuse. Compare default keep-alive and fresh connections with `--close`.
- Added protocol, security, and testing documentation and a source release verifier.

See the [protocol contract](docs/PROTOCOL.md), [testing instructions](docs/TESTING.md), and [limitations](README.md#limitations).
