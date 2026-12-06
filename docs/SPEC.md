# Product specification

HTTP Server Laboratory makes HTTP/1.1 request and connection behavior observable on a local machine. Use it to validate client behavior, learn streaming, practice timeout design, and compare synthetic workloads under repeatable settings.

## Functional scope

- Serve real HTTP/1.1 requests over `127.0.0.1` or `::1`, with a known default address and optional OS-assigned port.
- Parse requests and frame responses through Go's standard HTTP server. Reject simultaneous request length and transfer-encoding fields with a pinned build-time policy after header parsing. Apply exact route and method matching in the application.
- Provide health, server info, bounded header echo, deterministic response streaming, and streaming SHA-256 request bodies. See the [protocol contract](PROTOCOL.md).
- Keep eligible connections open for reuse. Bound header reading, request reading, response writing, idle time, header fields, body size, and simultaneous connections.
- Shut down cleanly on an interrupt. Allow the local TLS demonstration to use an ephemeral CA and a short-lived server certificate, with client trust limited to that CA file.
- Measure local throughput and latency, validate responses, and compare persistent connections with fresh connections for bounded synthetic scenarios.

## Verification criteria

- Test route and method semantics, header validation, body limits, connection lifecycle, and a quiet connection reaching its idle deadline.
- Check the framing policy at the typed-header boundary and verify valid fixed-length and chunked messages over real loopback sockets.
- Verify incrementally observable response bytes, full response content, request digest accuracy, and cancellation behavior.
- Verify plaintext and TLS against numeric loopback clients, using certificate validation in TLS mode.
- Measure explicit workloads on a named platform and toolchain. Record workload parameters, units, timing methodology, commands, and limitations alongside the results.
- Verify source and executable checksums and build the application from the distributed source package.

## Scope boundaries

The lab supports HTTP/1.1 over plaintext or demonstration TLS on loopback. Authentication, reverse proxying, internet deployment, HTTP/2, HTTP/3, and automated load against external addresses are outside the product scope.
