# Testing and measurement

Use Go 1.27.4 and Python 3.13. Exact-source packaging uses Git. Run commands from the source directory. Use `curl.exe` in PowerShell where `curl` is an alias.

```sh
python -B scripts/go_strict.py --provenance
python -B scripts/go_strict.py test ./...
python -B scripts/go_strict.py vet ./...
python -B scripts/verify.py
```

To run the same verifier through the Windows helper, use the following command.

```powershell
powershell -NoProfile -File scripts/verify.ps1
```

Inspect the hosted workflow logs for the actual platform, Go version, and results when evaluating a release candidate. The workflow runs analysis and tests on source through the build wrapper and uses `govulncheck` in binary mode for the two native executables. Keep check results tied to their source commit. A successful local run records only the platform and toolchains on which it ran.

## Native TCP and TLS tests

Run the loopback integration tests directly on the target operating system. The first command selects core TCP tests and the second selects TLS-enabled command tests.

```sh
python -B scripts/go_strict.py test -count=1 -run '^TestLoopback' ./internal/labserver
python -B scripts/go_strict.py test -count=1 -run '^TestLoopbackTLS' ./cmd/http-server-lab
```

The framing policy has a typed `http.Header` test and separate loopback checks of parser rejection and connection termination. Other loopback tests exercise valid fixed-length and chunked traffic, the bounded connection count, deadlines, and graceful shutdown. The TLS tests exercise certificate validation and handling of a failed handshake. The loopback fixtures use synthetic local traffic and verify discrete protocol behavior. [Framing decision](adr/0002-request-framing-policy.md), [Security model](SECURITY.md)

## Manual contract checks

Start the server in a terminal. In a separate terminal, check a successful response, an unsupported method, HEAD metadata, and a digest over harmless text.

```sh
curl --http1.1 --include http://127.0.0.1:8080/health
curl --http1.1 --include --request POST http://127.0.0.1:8080/health
curl --http1.1 --head 'http://127.0.0.1:8080/stream?chunks=4'
curl --http1.1 --data-binary 'sample data' http://127.0.0.1:8080/digest
```

The health response should be `200`. The `POST` to health should be `405` with `Allow`. The digest should report 11 bytes and a SHA-256 value. The HEAD response should have no body. See the [quickstart](../README.md#local-tls) for the TLS check.

## Local load baseline

```sh
python -B scripts/go_strict.py run ./cmd/http-server-lab-load --requests 400 --workers 4 --route health
python -B scripts/go_strict.py run ./cmd/http-server-lab-load --requests 400 --workers 4 --route health --close
python -B scripts/go_strict.py run ./cmd/http-server-lab-load --requests 40 --workers 4 --route stream
python -B scripts/go_strict.py run ./cmd/http-server-lab-load --requests 40 --workers 4 --route stream --tls
```

Each command starts its own IPv4 loopback server on an ephemeral port. The defaults are 400 requests, four workers, and the health route over plaintext with connection reuse. The command accepts 1 through 10,000 requests and 1 through 32 workers, up to the number of requests. The overall run is limited to 30 seconds and each request to 4 seconds. The stream scenario requests four 16 KiB blocks. To run help, pass `--help` to the source-built command or to the downloaded native load executable for your platform.

The warm-up request occurs before the measured interval. A successful sample needs an HTTP/1.1 `200` response with the expected number of body bytes. The JSON fields `p50_us`, `p95_us`, and `p99_us` report nearest-rank percentiles from successful samples. `response_bytes` totals the bodies of successful samples. `reused_connections` counts successful requests that used a previously opened connection. `new_connections` counts successful TCP dials in the measured interval and can include connections opened speculatively by the transport. `keep_alive` records whether reuse is enabled. `requests_per_second` is successful requests divided by the measured elapsed seconds.

To compare keep-alive and fresh connections, set `--close` on one run and leave the other parameters unchanged. Record the generated JSON with the command, host, and Go version. Stream pacing contributes to latency. Loopback measurements describe the local experiment and are unsuitable as estimates for production traffic or capacity. [Recorded benchmarks](BENCHMARKS.md)

## Reproduce the source package

Run the packaging tool against the exact, full commit SHA in a clean Git checkout. Package files are written under `bin/release/v0.1.0/` in a directory named for the source commit.

```sh
python -B scripts/release_source.py --commit <full-commit-sha>
python -B scripts/release_source.py --commit <full-commit-sha> --verify-only
```

The source verifier checks the archive contents against the selected commit, then verifies a separate build in an extracted copy on the host platform. Use `--provenance` with the build wrapper to verify the pinned Go version, upstream request reader SHA-256, and derived file SHA-256. A build from another module path or source commit has separate artifact identities.

## Verify downloaded artifacts

Save `SHA256SUMS.txt` and its listed release attachments in the same directory. Check each file against the manifest before running a binary or extracting the source.

On Linux, run the following command.

```sh
sha256sum --check SHA256SUMS.txt
```

On Windows, check the hashes in PowerShell.

```powershell
Get-Content -LiteralPath 'SHA256SUMS.txt' | ForEach-Object {
    $expected, $file = $_ -split '  ', 2
    $actual = (Get-FileHash -LiteralPath $file -Algorithm SHA256 -ErrorAction Stop).Hash
    if ($actual -ne $expected) {
        throw "Checksum mismatch for $file"
    }
    "$file OK"
}
```

Use the source ZIP and executables from the same release. For independent reproduction, build the source on the matching operating system and architecture and compare the resulting native executable checksums.
