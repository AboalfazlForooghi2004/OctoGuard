#!/usr/bin/env python3
"""Verify completeness of private read-only staging evidence, not readiness."""
import datetime as dt
import hashlib
import json
import pathlib
import re
import stat
import sys

MAX_SAMPLE_BYTES = 8 * 1024 * 1024
BACKENDS = {"standalone-ovs", "ovs-read-only", "ovn-read-only"}

def private_bytes(path, limit):
    if not stat.S_ISREG(path.lstat().st_mode) or path.lstat().st_mode & 0o077:
        raise ValueError("not a private regular file")
    with path.open("rb") as f:
        raw = f.read(limit + 1)
    if not raw or len(raw) > limit:
        raise ValueError("empty or oversized evidence")
    return raw

def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON key")
        result[key] = value
    return result

def invalid_constant(_):
    raise ValueError("non-standard JSON constant")

def sample_backend(raw):
    data = json.loads(raw, object_pairs_hook=unique_object, parse_constant=invalid_constant)
    if not isinstance(data, dict) or set(data) != {"backend", "observations"}:
        raise ValueError("unexpected observation envelope")
    backend = data["backend"]
    if not isinstance(backend, str) or backend not in BACKENDS:
        raise ValueError("unexpected backend")
    if not isinstance(data["observations"], (list, dict)):
        raise ValueError("invalid observations")
    return backend

def verify(directory):
    directory = pathlib.Path(directory)
    mode = directory.lstat().st_mode
    if not stat.S_ISDIR(mode) or mode & 0o077:
        raise ValueError("not a private evidence directory")
    digest = hashlib.sha256()

    def record(name, limit):
        raw = private_bytes(directory / name, limit)
        digest.update(name.encode("ascii") + b"\0" + hashlib.sha256(raw).digest())
        return raw

    result = record("result.txt", 256).decode("ascii")
    m = re.fullmatch(r"read_only_samples=([1-9][0-9]{0,3})\ninterval_seconds=([1-9][0-9]{0,2})\n", result)
    if not m:
        raise ValueError("invalid completion marker")
    count, interval = map(int, m.groups())
    if not 10 <= count <= 1441 or not 5 <= interval <= 300:
        raise ValueError("invalid sample count or interval")
    expected = {f"sample-{i}.{ext}" for i in range(1, count + 1) for ext in ("timestamp", "json")}
    if {p.name for p in directory.glob("sample-*")} != expected:
        raise ValueError("missing or unexpected sample files")
    backend = first = previous = None
    longest_gap = 0
    for i in range(1, count + 1):
        stamp = record(f"sample-{i}.timestamp", 64).decode("ascii")
        if not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z\n", stamp):
            raise ValueError("invalid UTC timestamp")
        now = dt.datetime.strptime(stamp, "%Y-%m-%dT%H:%M:%SZ\n").replace(tzinfo=dt.timezone.utc)
        if previous is not None:
            gap = int((now - previous).total_seconds())
            if not interval - 1 <= gap <= interval + 45:
                raise ValueError("gap or clock discontinuity")
            longest_gap = max(longest_gap, gap)
        else:
            first = now
        previous = now
        current = sample_backend(record(f"sample-{i}.json", MAX_SAMPLE_BYTES))
        if backend is not None and current != backend:
            raise ValueError("backend changed")
        backend = current
    elapsed = int((previous - first).total_seconds())
    if elapsed < 86400:
        raise ValueError("evidence window shorter than 24 hours")
    return {"read_only_evidence_complete": True, "production_authorized": False,
            "samples": count, "interval_seconds": interval, "elapsed_seconds": elapsed,
            "longest_gap_seconds": longest_gap, "backend": backend,
            "evidence_sha256": digest.hexdigest()}

def main():
    try:
        if len(sys.argv) == 3 and sys.argv[1] == "--sample":
            sample_backend(private_bytes(pathlib.Path(sys.argv[2]), MAX_SAMPLE_BYTES))
        elif len(sys.argv) == 2:
            print(json.dumps(verify(sys.argv[1]), sort_keys=True))
        else:
            raise ValueError("usage: verify-canary.py [--sample] PATH")
    except (OSError, ValueError, TypeError, RecursionError) as e:
        # No paths, sample contents, tenant identifiers or exception strings.
        print("read-only evidence rejected; inspect private files", file=sys.stderr)
        return 1
    return 0

if __name__ == "__main__":
    sys.exit(main())
