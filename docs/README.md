# Documentation

- [Quickstart](../README.md) for running the HTTP server and local TLS demonstration.
- [Product specification](SPEC.md) for the scope and acceptance criteria.
- [Architecture](ARCHITECTURE.md), [HTTP engine decision](adr/0001-http-engine.md), and [request framing decision](adr/0002-request-framing-policy.md) for the source layout and design choices.
- [Protocol contract](PROTOCOL.md) for routing, headers, streaming, connection lifetime, deadlines, and error behavior.
- [Testing and reproducibility](TESTING.md) to run TCP and TLS tests, repeat the local baseline, and verify source and native artifacts. [Recorded benchmark results](BENCHMARKS.md)
- [Security model](SECURITY.md) for the loopback constraint, TLS trust, and resource boundaries. [Known limitations](../README.md#limitations)
- [Troubleshooting](TROUBLESHOOTING.md) for build, listener, certificate, and load issues.
- [Persian learning guide](LEARNING_FA.md) for a detailed walkthrough of HTTP/1.1 and this implementation.
- [English portfolio article](WEBSITE_EN.md), [English Instagram draft](INSTAGRAM_EN.md), [Persian Instagram draft](INSTAGRAM_FA.md), and [German LinkedIn draft](LINKEDIN_DE.md).
- [Cover brief](COVER.md) for a standalone product visual.
- [Changelog](../CHANGELOG.md), [MIT License](../LICENSE), and [third-party notices](../THIRD_PARTY_NOTICES.md).
