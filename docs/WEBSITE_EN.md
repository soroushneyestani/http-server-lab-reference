# Building HTTP Server Laboratory in Go

When an HTTP client receives a successful response, a lot of behavior is hidden behind that result. The server parsed and delimited the request, decided whether to keep the TCP connection, and sent a response while tracking deadlines. HTTP Server Laboratory is a Go application that exposes those decisions through a handful of local endpoints and a repeatable workload. It runs on numeric loopback and uses synthetic data.

## One transport, explicit application rules

The server uses Go's standard `net/http` implementation for parsing, message framing, connection reuse, and TLS. The application defines the rules that belong above that layer, including which methods a route accepts, which header values it handles, how much of a request body it reads, and how it responds when a limit is reached. This boundary was valuable when reasoning about test coverage. A parser rejection can happen before routing, while a known route with an unsupported method can deliberately return `405 Method Not Allowed` and a matching `Allow` header. [Architecture](ARCHITECTURE.md), [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html), [RFC 9112](https://www.rfc-editor.org/rfc/rfc9112.html)

The simplest route answers `GET /health` with `ok`. `/info` returns a fixed JSON description and `/headers` returns one bounded, validated header value as JSON. The methods and response shapes are small enough to test directly. A `HEAD` request exercises a useful client contract because the server supplies status and headers without sending a response body. [Protocol contract](PROTOCOL.md)

One framing rule needs to run before a request reaches those handlers. The lab rejects simultaneous presence of `Content-Length` and `Transfer-Encoding`. Its build wrapper verifies a pinned Go source file and creates a temporary overlay for that one policy. Go still owns parsing and framing. The policy is tested on typed headers, and network tests exercise ordinary fixed-length and chunked traffic over separate loopback connections. [Framing decision](adr/0002-request-framing-policy.md)

## A stream in each direction

The output stream sends predictable 16 KiB blocks. Brief pauses between writes make progression easier to observe. The same bytes can be checked in a test and the response can be consumed before it is complete. Application block boundaries, HTTP framing, and a client's reads all operate at different levels. That distinction matters when investigating what a client actually observed.

The upload path reads a capped request body into a SHA-256 hash and returns the digest and number of bytes accepted. It can process a content-length or chunked body through the same bounded reader after the transport has parsed the message. Memory for the handler's hashing stays bounded as the body grows to the limit. The digest offers a simple way to check agreement about the exact data the server received. [Streaming contract](PROTOCOL.md#streaming-and-framing)

## Connection reuse has boundaries

Persistent HTTP/1.1 connections let clients reuse TCP, and TLS when enabled. The server caps active connections and gives header reading, request reading, response writing, and idle keep-alive separate deadlines. An incomplete request, a paused connection, and a request that leaves a body unread need different handling. Tests can exercise those decisions over loopback alongside the normal route checks.

The TLS demonstration generates a short-lived root and leaf. It exports only the public CA certificate. A client points to that file and performs normal chain and hostname verification. This makes the difference between establishing encryption and choosing what certificate to trust visible in a single local session. [Resource boundaries](SECURITY.md#resource-boundaries), [Local TLS](SECURITY.md#local-tls)

## Measuring a local workload

The load command starts its own ephemeral loopback listener. It drives either the short health response or the intentionally paced response stream with a set number of requests and workers. Every successful sample passes checks for protocol version, status, and expected body length. The command reports throughput, percentile request latency, body bytes, errors, successful TCP dials, and connection reuse. Compare its default keep-alive mode with a second run using `--close` to see the cost of fresh connections in the same workload.

Comparable runs record their parameters, Go version, and operating system. The stream includes the time deliberately spent between writes. Loopback measurements describe the local experiment. [Reproducible workloads](TESTING.md#local-load-baseline), [Recorded benchmarks](BENCHMARKS.md)

## What the repository contains

The source includes the server and load commands, protocol and deployment-boundary documentation, automated tests, and a verifier for source packages. A candidate archive can be rebuilt and checked against a specific Git commit and its SHA-256 checksums. To run the server and verify TLS with a generated CA, follow the quickstart. [Quickstart](../README.md), [Persian learning guide](LEARNING_FA.md)
