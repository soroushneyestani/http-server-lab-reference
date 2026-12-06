# English Instagram draft

What happens to an HTTP request after the status says 200?

I built HTTP Server Laboratory in Go to explore HTTP/1.1 on a local machine. The server shows how a client reuses a connection, receives a response block by block, and verifies TLS with a short-lived local CA.

One route sends predictable data in stages. Another reads the request incrementally and returns its SHA-256 digest. The load command runs a synthetic workload against its own local server and compares latency, throughput, and connection use with and without keep-alive.

Working on this project made the boundary between the transport and application code concrete. Go handles HTTP parsing and framing. The application owns the route contract, resource limits, and streaming behavior.

#GoLang #HTTP #BackendEngineering #SoftwareTesting #SystemsProgramming
