# HTTP/1.1 contract

The server binds `127.0.0.1` or `::1` and serves plaintext or local TLS. Requests use origin-form targets and routing matches the escaped path exactly. All application responses carry `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`.

| Route | Methods | Successful response |
| --- | --- | --- |
| `/health` | `GET`, `HEAD` | `200` with `ok` followed by a newline for `GET` |
| `/info` | `GET`, `HEAD` | `200` with JSON fields `name` (`HTTP Server Laboratory`) and `protocol` (`HTTP/1.1`) |
| `/headers` | `GET`, `HEAD` | `200` with JSON field `label` from the optional `X-Lab-Label`. The value must be single, valid UTF-8 without control characters and up to 128 bytes. An absent header yields an empty label. |
| `/stream` | `GET`, `HEAD` | `200` with deterministic ASCII byte blocks for `GET`. `chunks` defaults to 4 and may be supplied once as an integer from 1 to 64. Extra query parameters are rejected. `HEAD` validates the request. |
| `/digest` | `POST` | `200` with JSON fields `bytes` and `sha256` describing the accepted request body |

`HEAD` responses contain no message body. The `GET` and `HEAD` routes accept requests without a body. Unknown paths return `404`. An unsupported method on a known route returns `405` with the methods in `Allow`. Invalid route inputs, header values, and invalid bodies can return `400`. A request body that trips the read deadline can return `408` when the response is still writable. A body over the configured limit returns `413`. The Go parser returns `431` when request headers exceed its limits. An unsupported HTTP version that reaches the application returns `505`. The standard Go parser handles some malformed requests before this contract applies. A header-read or idle deadline can end the connection without a status response.

## Protocol support matrix

| Area | Behavior |
| --- | --- |
| HTTP transport | HTTP/1.1 over plaintext TCP or TLS 1.3. Numeric IPv4 and IPv6 loopback listeners. |
| HTTP/1.0, HTTP/2, HTTP/3 | Outside the supported protocol set. HTTP versions that reach the application are checked against HTTP/1.1. |
| Connection lifetime | HTTP/1.1 persistence for valid traffic, explicit `Connection: close`, and independent header, request, response, and keep-alive deadlines. |
| Request headers | Case-insensitive field names through the Go parser, a required HTTP/1.1 Host field, and a single optional `X-Lab-Label` for the header route. |
| Request body | Fixed length or chunked transfer on `POST /digest`, capped after decoding. |
| Request framing policy | Reject simultaneous `Content-Length` and `Transfer-Encoding` before body framing or handler dispatch. |
| Response body | Explicit length for fixed responses, chunked framing for streamed GET responses, and no response body for HEAD. |
| Transfer codings | Chunked supported. An unsupported transfer coding can receive `501` from the HTTP engine. |
| Connection-level features | Reverse proxying, tunneling, and protocol upgrades are outside the lab's route contract. |

## Defaults

| Boundary | Default |
| --- | --- |
| Header read deadline | 2 seconds |
| Whole request read deadline | 5 seconds |
| Response write deadline | 5 seconds |
| Keep-alive idle deadline | 10 seconds |
| Go parser header size setting | 16 KiB |
| Go parser header value count | 100 |
| Request body cap | 1 MiB |
| Active connection limit | 32 |

The server command uses these defaults. The internal configuration accepts deadlines from 10 milliseconds through 1 minute, header size settings from 1 byte through 64 KiB, header value limits from 1 through 256, body caps from 1 byte through 1 MiB, and connection limits from 1 through 64. The header deadline must be at most the request read deadline.

The standard Go parser may buffer additional bytes while reading headers. The header size setting is a parser configuration value and should be interpreted with the implementation's buffering behavior. The application closes a rejected connection when a body remains unread. [Go net/http](https://pkg.go.dev/net/http#Server)

## Streaming and framing

`/stream` writes 16 KiB blocks repeating `0123456789abcdef`, with 25 milliseconds of pacing between blocks. `chunks=4` sends 65,536 body bytes and `chunks=64` sends 1 MiB if the response completes. The HEAD variant supplies the content type without computing a representation length. The transport controls wire encoding. HTTP transfer chunks and application writes have separate boundaries. A client sees a byte stream, and its own read grouping can vary.

`/digest` hashes the decoded request body and reports the total bytes read. Both content-length-delimited and chunked request bodies are parsed by the standard library. The body cap applies to decoded bytes. [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html), [RFC 9112](https://www.rfc-editor.org/rfc/rfc9112.html)

Go's request reader is the sole framing implementation. Its build-time policy rejects simultaneous length and transfer-encoding fields using the parsed header map. The rejection occurs before body framing or dispatch and uses the parser's bad-request handling, which closes the connection. For fixed-length input, Go canonicalizes equivalent repeated length fields before dispatch. [Framing decision](adr/0002-request-framing-policy.md)

Policy tests use typed header maps. Loopback integration tests verify one parser error and connection termination for simultaneous framing fields, conflicting lengths, and a malformed length followed by an inert byte. Other tests exercise empty and length-delimited bodies, valid chunked bodies, invalid chunk size, missing terminal chunk, unsupported transfer coding, body truncation, and persistent message boundaries. [Test strategy](TESTING.md)
