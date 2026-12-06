# ADR 0002 — Request framing policy

Accepted on 2026-12-06. Extends the [HTTP engine decision](0001-http-engine.md).

The lab rejects a request carrying both `Content-Length` and `Transfer-Encoding`. Go 1.27.4's parsed request can lose the original length header during transfer processing, so a handler cannot enforce this policy from the parsed request alone. The server needs the header presence decision before body framing. [RFC 9112, section 6.3](https://www.rfc-editor.org/rfc/rfc9112.html#section-6.3)

Use a pinned compile-time overlay for the Go request reader. After the standard library parses the header fields and before it determines body framing, the policy rejects simultaneous presence of the two fields. The standard library still owns field parsing, body framing, and connection handling. The overlay leaves the installed Go distribution untouched. Use the checked-in wrapper for source builds and report its upstream and derived file hashes with the candidate. A missing overlay prevents the application from building. [Go command options](https://pkg.go.dev/cmd/go#hdr-Compile_packages_and_dependencies)

The wrapper checks the toolchain version and original source hash. A Go upgrade therefore requires reviewing the change against the new standard library source and re-running the affected tests before packaging. The patched standard library content retains its Go BSD license and attribution. [Third-party notices](../../THIRD_PARTY_NOTICES.md)

The policy test operates on typed header maps. Separate loopback checks confirm that rejected framing ends the connection after a single parser error. The transport tests also cover normal fixed-length and chunked messages, deadlines, and persistent connections. [Testing instructions](../TESTING.md)
