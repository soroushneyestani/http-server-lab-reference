# ADR 0001 — HTTP/1.1 engine and loopback scope

Accepted on 2026-12-06 for HTTP Server Laboratory v0.1.0.

Use Go 1.27.4 and its standard library. The brief names parsing as an
architectural component and requires observable HTTP/1.1 routing, headers,
streaming, persistence, deadlines and a TLS demonstration. It leaves the
parser implementation open. Use `net/http` as the sole wire parser and
response framer. See [HTTP semantics](https://www.rfc-editor.org/rfc/rfc9110.html)
and [HTTP/1.1 framing](https://www.rfc-editor.org/rfc/rfc9112.html).

Exercise the library through real loopback sockets. Keep method and route
policy, bounds, incremental stream generation, lifecycle, local trust and
load measurement explicit in the application. Avoid a second interpretation
of message lengths. The deployment boundary is a numeric loopback listener
using HTTP/1.1. The TLS demo generates an ephemeral CA and a short-lived
loopback certificate and exports the public trust anchor on request.

We considered a custom socket parser and larger platform frameworks. A
custom parser would put framing correctness and ongoing patch responsibility
inside this project. A larger framework adds dependencies and hides the
lifecycle concepts under study. The Go engine exposes limits and timeout
controls and allows bounded streaming and independent protocol checks.
[Go server API](https://pkg.go.dev/net/http#Server)

Caddy v2.11.9 is the reference for serving HTTPS and for the role of
connection lifecycle in a real server. This laboratory has its own small
route set and local trust flow. It redistributes no Caddy code or assets.
[Caddy release](https://github.com/caddyserver/caddy/releases/tag/v2.11.9)
