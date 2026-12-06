# Security model

HTTP Server Laboratory is a local educational service. It accepts connections at `127.0.0.1` or `::1` and uses synthetic data. Other processes that can access the same loopback interface can reach the lab. For an isolated exercise, use an environment with its own local network boundary. The service has no application authentication or tenant boundaries.

## Local TLS

The `--tls` option requires TLS 1.3 and generates certificate material that expires two hours after creation. Private keys remain in memory. `--ca-file` writes the public CA certificate to a new path and protects existing files from replacement. The certificate identifies `127.0.0.1`, `::1`, and `localhost`. Give a client the CA explicitly with `curl --cacert` to use normal certificate and hostname verification. Keep this demonstration CA out of system and browser trust stores.

TLS protects the traffic between a client and the loopback server and proves the server identity to a client that trusts the genuine CA generated for that session. The client must obtain the CA file from that run and protect the path from modification by other software. TLS supplies no client identity check. A local process that can read or modify the server's memory or change the client's trust file is outside the threat model. Public certificate files contain trust data, while the generated signing keys remain in the process.

## Resource boundaries

The listener, configured header byte and value budgets, body cap, and read, write, and idle deadlines limit work done for a connection. Go's HTTP engine owns framing and wire parsing. A pinned build-time overlay rejects simultaneous request length and transfer-encoding fields at the parsed-header boundary. Application handlers enforce route and body semantics after successful parsing. [Protocol contract](PROTOCOL.md), [Framing decision](adr/0002-request-framing-policy.md)

## Reproducible checks

Use the tests and load command on the built-in loopback fixtures. Each load scenario starts its own server. Tests for rejected input exercise the application's error handling using small synthetic fixtures. A passing test run documents the checked behavior under the selected toolchain. [Testing instructions](TESTING.md)
