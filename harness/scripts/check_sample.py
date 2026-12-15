#!/usr/bin/env python3
"""Deterministic checker for the workshop practice file.

Usage: check_sample.py <relative-path> <expected-text>
Prints PASS or FAIL. This script never writes files.
"""
import sys
from pathlib import Path

SENSITIVE = {".env", ".git", "credentials", "id_rsa", "id_ed25519"}

def main() -> int:
    if len(sys.argv) != 3:
        print("FAIL: usage check_sample.py <relative-path> <expected-text>")
        return 2
    rel = Path(sys.argv[1])
    expected = sys.argv[2]
    if rel.is_absolute() or ".." in rel.parts:
        print("FAIL: path must stay inside the practice directory")
        return 2
    if any(part in SENSITIVE or part.startswith(".env") for part in rel.parts):
        print("FAIL: sensitive path refused")
        return 2
    try:
        text = rel.read_text(encoding="utf-8")
    except OSError as exc:
        print(f"FAIL: cannot read {rel}: {exc}")
        return 1
    if expected in text:
        print(f"PASS: {rel} contains {expected!r}")
        return 0
    print(f"FAIL: {rel} does not contain {expected!r}")
    return 1

if __name__ == "__main__":
    raise SystemExit(main())
