#!/usr/bin/env python3
"""Verify the native checkout or a clean extracted source distribution."""

from hashlib import sha256
from http.client import HTTPConnection
import json
from pathlib import Path
import platform
from queue import Empty, Queue
import re
import subprocess
import sys
from threading import Thread
from urllib.parse import unquote, urlsplit

from go_strict import GO_VERSION, build_environment, provenance


ROOT = Path(__file__).resolve().parents[1]
OUTPUT = ROOT / "bin/verification"
VERSION = "0.1.0"
STRICT_GO = (sys.executable, "-B", ROOT / "scripts/go_strict.py")
HOSTS = {"linux", "windows"}
COMMANDS = ("http-server-lab", "http-server-lab-load")
MODULE = "github.com/soroushneyestani/http-server-lab-reference"
NOTICES = "THIRD_PARTY_NOTICES.md"
LOOPBACK_TEST_PREFIXES = ("TestLoopback", "TestUntrustedLoopback", "TestSelfHostedLoad")
LOCAL_LINK = re.compile(r"!?\[[^\]\n]*\]\(([^\s)]+)\)")
READY_LINE = re.compile(r"listening http://127\.0\.0\.1:([1-9][0-9]{0,4})")


def require(condition, message):
    if not condition:
        raise ValueError(message)


def file_metadata(path):
    with path.open("rb") as stream:
        digest = sha256()
        size = 0
        while chunk := stream.read(1024 * 1024):
            digest.update(chunk)
            size += len(chunk)
    return {"bytes": size, "sha256": digest.hexdigest()}


def store_json(path, data):
    path.write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8", newline="\n")


def run(args, *, timeout=120):
    environment = {**build_environment(), "GOPROXY": "off"}
    return subprocess.run(
        [str(arg) for arg in args],
        capture_output=True,
        cwd=ROOT,
        env=environment,
        text=True,
        encoding="utf-8",
        errors="replace",
        timeout=timeout,
        check=False,
    )


def checked(args, *, timeout=120):
    result = run(args, timeout=timeout)
    if result.returncode:
        raise ValueError(f"{' '.join(map(str, args))} failed:\n{result.stdout}{result.stderr}")
    return result.stdout


def verify_documents():
    required = ("README.md", "LICENSE", NOTICES, "docs/README.md")
    for name in required:
        require((ROOT / name).is_file(), f"Required distribution file missing: {name}")
    license_text = (ROOT / "LICENSE").read_text(encoding="utf-8")
    require(license_text.startswith("MIT License") and "THE SOFTWARE IS PROVIDED" in license_text,
            "Expected the original-source MIT license")
    notices = (ROOT / NOTICES).read_text(encoding="utf-8")
    require("Go" in notices and "BSD" in notices, "Expected Go toolchain and runtime notices")
    checked_links = 0
    for path in sorted([*ROOT.glob("*.md"), *(ROOT / "docs").rglob("*.md")]):
        relative = path.relative_to(ROOT).as_posix()
        prose = re.sub(r"^```[^\n]*\n.*?^```", "",
                       path.read_text(encoding="utf-8"), flags=re.DOTALL | re.MULTILINE)
        for match in LOCAL_LINK.finditer(prose):
            target = urlsplit(match[1].strip("<>"))
            if target.scheme or target.netloc or not target.path:
                continue
            linked = (path.parent / unquote(target.path)).resolve()
            require(linked.is_relative_to(ROOT) and linked.exists(),
                    f"Unresolved distribution link {match[1]!r} in {relative}")
            checked_links += 1
    return checked_links


def verify_tests():
    output = checked([*STRICT_GO, "test", "-json", "-count=1", "./..."], timeout=240)
    receipts = []
    package_passes = []
    for line in output.splitlines():
        event = json.loads(line)
        outcome = event.get("Action")
        if outcome not in ("pass", "fail", "skip", "build-fail"):
            continue
        package = event.get("Package", event.get("ImportPath", ""))
        name = event.get("Test")
        require(outcome not in ("fail", "build-fail"), f"Go suite reported failure in {package}/{name}")
        if name:
            receipts.append({"package": package, "name": name, "outcome": outcome})
        elif outcome == "pass":
            package_passes.append(package)
    passed = [item for item in receipts if item["outcome"] == "pass"]
    functions = [item for item in passed if "/" not in item["name"]]
    loopback = [item for item in passed if item["name"].startswith(LOOPBACK_TEST_PREFIXES)]
    loopback_functions = [item for item in loopback if "/" not in item["name"]]
    loopback_tls = [item for item in loopback_functions if "TLS" in item["name"]]
    require(loopback_tls and len(loopback_functions) > len(loopback_tls),
            "Expected passing live tests for plain HTTP and HTTPS loopback sockets")
    return {
        "passed_test_events": len(passed),
        "passed_test_functions": len(functions),
        "loopback_test_events": len(loopback),
        "loopback_test_functions": len(loopback_functions),
        "loopback_tls_test_functions": len(loopback_tls),
        "non_loopback_test_events": len(passed) - len(loopback),
        "skipped_test_events": sum(item["outcome"] == "skip" for item in receipts),
        "passed_packages": sorted(package_passes),
        "tests": sorted(receipts, key=lambda item: (item["package"], item["name"])),
    }


def verify_listening(binary):
    options = {
        "cwd": ROOT,
        "stdout": subprocess.PIPE,
        "stderr": subprocess.STDOUT,
        "encoding": "utf-8",
        "errors": "replace",
    }
    with subprocess.Popen([str(binary), "--listen", "127.0.0.1:0"], **options) as process:
        messages = Queue()
        reader = Thread(target=lambda: messages.put(process.stdout.readline()), daemon=True)
        reader.start()
        try:
            try:
                line = messages.get(timeout=10)
            except Empty as error:
                raise ValueError("Native server did not announce its listening address") from error
            match = READY_LINE.fullmatch(line.strip())
            require(match, f"Native server announced an unexpected listening address: {line.strip()!r}")
            connection = HTTPConnection("127.0.0.1", int(match[1]), timeout=5)
            try:
                connection.request("GET", "/health")
                response = connection.getresponse()
                require(response.status == 200 and response.read(16) == b"ok\n",
                        "Packaged server health response differed from 200 and ok")
            finally:
                connection.close()
        finally:
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=5)
            reader.join(timeout=5)


def verify_cli(server, load):
    version = checked([server, "--version"], timeout=10)
    require(version.strip() == f"{COMMANDS[0]} {VERSION}",
            "Packaged executable did not report the expected name and version")
    checked([server, "--help"], timeout=10)
    invalid = run([server, "--listen", "invalid"], timeout=10)
    require(invalid.returncode == 1, "Native server did not reject an invalid listen address at startup")
    misuse = run([server, "--tls"], timeout=10)
    require(misuse.returncode == 2, "Native server did not reject the incomplete TLS arguments")
    verify_listening(server)
    for use_tls in (False, True):
        extra = ["--tls"] if use_tls else []
        output = checked([load, "--requests", "8", "--workers", "2", "--route", "health", *extra], timeout=30)
        report = json.loads(output)
        require(all(report.get(key) == value for key, value in {
            "successful": 8, "failed": 0, "requests": 8, "http_version": "HTTP/1.1", "tls": use_tls,
        }.items()), f"Self-hosted load smoke returned an unexpected HTTP summary: {output}")


def clean_checkout_commit():
    if not (ROOT / ".git").exists():
        return None
    status = checked(["git", "status", "--porcelain"])
    commit = checked(["git", "rev-parse", "--verify", "HEAD^{commit}"])
    return commit.strip() if not status else None


def binary_filename(command, host):
    return f"{command}-{host}-amd64{'.exe' if host == 'windows' else ''}"


def verify():
    source = clean_checkout_commit()
    details = checked(["go", "env", "GOVERSION", "GOOS", "GOHOSTOS", "GOARCH", "GOHOSTARCH"])
    version, host, actual_host, arch, actual_arch = details.splitlines()
    require(version == GO_VERSION and host == actual_host and arch == actual_arch == "amd64" and host in HOSTS,
            f"Verification requires native {GO_VERSION} on Linux or Windows amd64")
    docs_checked = verify_documents()
    framing_overlay = json.loads(checked([*STRICT_GO, "--provenance"]))
    require(framing_overlay == provenance(), "Strict HTTP/1 framing overlay differs from reviewed source")
    modules = checked([*STRICT_GO, "list", "-m", "all"])
    require(modules.splitlines() == [MODULE], "Expected a standard-library-only application module")
    checked([*STRICT_GO, "vet", "./..."])
    tests = verify_tests()
    require(OUTPUT.resolve().is_relative_to(ROOT), "Verification directory escapes the project")
    OUTPUT.mkdir(parents=True, exist_ok=True)
    binaries = [OUTPUT / binary_filename(command, host) for command in COMMANDS]
    for command, path in zip(COMMANDS, binaries, strict=True):
        checked([*STRICT_GO, "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
                 "-o", path, f"./cmd/{command}"])
    verify_cli(*binaries)
    require(clean_checkout_commit() == source, "Git checkout changed during verification")
    receipt = {
        "source_commit": source,
        "go_version": version,
        "os": host,
        "arch": arch,
        "host_release": platform.platform(terse=True),
        "static_analysis": "pass",
        "standard_library_only": True,
        "http1_framing_overlay": framing_overlay,
        "documentation_links_checked": docs_checked,
        "native_cli_smoke": "pass",
        "binaries": [{"filename": path.name, **file_metadata(path)} for path in binaries],
        **tests,
    }
    store_json(OUTPUT / "verification.json", receipt)
    print(f"{host}/{arch}: {tests['passed_test_functions']} passing test functions, "
          f"{tests['passed_test_events']} passing test events ({tests['loopback_test_events']} loopback), "
          f"{tests['skipped_test_events']} skipped. Go vet, both CLI builds and smoke checks passed.")
    print(f"Verified {docs_checked} local documentation links.")


if __name__ == "__main__":
    try:
        verify()
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        sys.exit(f"Verification failed: {error}")
