#!/usr/bin/env python3
"""Run Go using the pinned strict HTTP/1 request-framing overlay."""

import argparse
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


ROOT = Path(__file__).resolve().parents[1]
GO_VERSION = "go1.27.4"
UPSTREAM_FILE = "src/net/http/request.go"
UPSTREAM_SHA256 = "c3257079994b4e4f74f01cef72508919983ba31f91fcf599d348e9d52cec1540"
REPLACEMENT_SHA256 = "37479bee7f4c9c7db9481abf722e0d8fc995165c8c5fcec4af903f6de107c12e"
GO_COMMANDS = ("build", "list", "run", "test", "vet")

HEADER_ANCHOR = b'\treq.Header = Header(mimeHeader)\n\tif len(req.Header["Host"]) > 1 {\n'
HEADER_CHECK = b"""\treq.Header = Header(mimeHeader)
\tif err := ValidateHTTP1RequestFraming(req.Header); err != nil {
\t\treturn nil, err
\t}
\tif len(req.Header["Host"]) > 1 {
"""

HELPER_ANCHOR = b"// MaxBytesReader is similar to [io.LimitReader]"
HELPER = b"""// StrictHTTP1RequestFraming records that request parsing rejects mixed framing.
const StrictHTTP1RequestFraming = true

var errMixedHTTP1RequestFraming = errors.New("http: mixed request framing")

// ValidateHTTP1RequestFraming rejects simultaneous framing fields in parsed headers.
// The standard MIME parser has already canonicalized these header names.
func ValidateHTTP1RequestFraming(header Header) error {
\t_, hasContentLength := header["Content-Length"]
\t_, hasTransferEncoding := header["Transfer-Encoding"]
\tif hasContentLength && hasTransferEncoding {
\t\treturn errMixedHTTP1RequestFraming
\t}
\treturn nil
}

"""


def build_environment():
    return {
        **os.environ,
        "CGO_ENABLED": "0",
        "GOFLAGS": "",
        "GOTOOLCHAIN": "local",
        "GOWORK": "off",
    }


def pinned_source(environment):
    settings = subprocess.check_output(
        ["go", "env", "-json", "GOVERSION", "GOROOT"],
        env=environment,
        timeout=30,
    )
    details = json.loads(settings)
    if details["GOVERSION"] != GO_VERSION:
        raise ValueError(f"Strict framing requires the official {GO_VERSION} toolchain")
    source = Path(details["GOROOT"]) / UPSTREAM_FILE
    upstream = source.read_bytes()
    if sha256(upstream).hexdigest() != UPSTREAM_SHA256:
        raise ValueError("The installed net/http/request.go does not match the pinned upstream source")
    if upstream.count(HEADER_ANCHOR) != 1 or upstream.count(HELPER_ANCHOR) != 1:
        raise ValueError("The pinned net/http source does not contain both expected patch anchors")
    replacement = upstream.replace(HEADER_ANCHOR, HEADER_CHECK).replace(HELPER_ANCHOR, HELPER + HELPER_ANCHOR)
    if sha256(replacement).hexdigest() != REPLACEMENT_SHA256:
        raise ValueError("The patched net/http/request.go does not match the reviewed replacement")
    return source, replacement


def provenance():
    return {
        "go_version": GO_VERSION,
        "upstream_file": UPSTREAM_FILE,
        "upstream_sha256": UPSTREAM_SHA256,
        "replacement_sha256": REPLACEMENT_SHA256,
    }


def run_go(args, environment, source, replacement):
    output = ROOT / "bin"
    if output.resolve() != output:
        raise ValueError("The overlay directory must stay inside the project")
    output.mkdir(exist_ok=True)
    # Go ignores dot-prefixed directories during recursive module package discovery.
    with TemporaryDirectory(prefix=".strict-http-", dir=output) as directory:
        folder = Path(directory)
        patch = folder / "request.go"
        patch.write_bytes(replacement)
        overlay = folder / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(source): str(patch)}}), encoding="utf-8")
        if '"' in str(overlay):
            raise ValueError("The overlay path cannot contain a double quote")
        # Quote the entire flag for Go's GOFLAGS parser when the workspace contains spaces.
        environment["GOFLAGS"] = f'"-overlay={overlay}"'
        return subprocess.run(["go", *args], env=environment, check=False).returncode


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--provenance", action="store_true", help="show the validated source hashes")
    parser.add_argument("go_args", nargs=argparse.REMAINDER, metavar="go command and arguments")
    args = parser.parse_args()
    if args.provenance == bool(args.go_args):
        parser.error("supply one Go command or --provenance")
    if args.go_args and args.go_args[0] not in GO_COMMANDS:
        parser.error(f"supported Go commands: {', '.join(GO_COMMANDS)}")
    if any(arg == "-overlay" or arg.startswith("-overlay=") for arg in args.go_args):
        parser.error("the overlay is set by the strict framing wrapper")
    environment = build_environment()
    source, replacement = pinned_source(environment)
    if args.provenance:
        print(json.dumps(provenance(), indent=2))
        return 0
    return run_go(args.go_args, environment, source, replacement)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
        sys.exit(f"Strict Go build: {error}")
