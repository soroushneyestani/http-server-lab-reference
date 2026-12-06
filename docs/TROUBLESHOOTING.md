# Troubleshooting

| Symptom | What to check |
| --- | --- |
| The compiler reports a missing request framing policy | Use `python -B scripts/go_strict.py build` or the corresponding `run`, `test`, or `vet` command. The source build requires the verified overlay. |
| The wrapper rejects the Go version or source hash | Check that the selected `go` command is from an unmodified Go 1.27.4 installation. Run `go version` and `go env GOROOT` to identify it. |
| An address is rejected or the port is occupied | Use `127.0.0.1:8080` or `[::1]:8080`. With `127.0.0.1:0`, use the port printed in the readiness line. |
| The CA file already exists | Choose a new path. Supply that new file to the client for the current session. |
| Certificate verification fails | Use an HTTPS URL for the printed address, pass the current session's CA with `--cacert`, and check that the client supports TLS 1.3. |
| HEAD appears to have no response data | Inspect the headers with `curl --head`. The response has no message body. |
| Stream output arrives in large bursts | Use `curl --no-buffer` and consider buffering by the terminal or other reader. Tests verify the underlying incremental body separately. |
| The load command reports failures | Reduce the workload to a small request count, review the reported counts, and reproduce with the same route, TLS, and connection options. Each command starts its own listener. |

[Quickstart](../README.md), [Protocol contract](PROTOCOL.md), [Testing and measurements](TESTING.md)
