#!/usr/bin/env python3
"""Merge Go coverage profiles produced by the same Go toolchain.

Usage: python scripts/coverage_merge.py unit.out integration.out merged.out
"""
import sys
from pathlib import Path


def read_profile(path: Path) -> dict[tuple[str, str], int]:
    counts: dict[tuple[str, str], int] = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        if not line or line.startswith("mode:"):
            continue
        parts = line.split()
        if len(parts) != 3:
            raise ValueError(f"bad coverage line in {path}: {line!r}")
        key = (parts[0], parts[1])
        counts[key] = counts.get(key, 0) + int(parts[2])
    return counts


def main() -> int:
    if len(sys.argv) < 4:
        print(__doc__, file=sys.stderr)
        return 2
    merged: dict[tuple[str, str], int] = {}
    for arg in sys.argv[1:-1]:
        for key, count in read_profile(Path(arg)).items():
            merged[key] = merged.get(key, 0) + count
    out = Path(sys.argv[-1])
    with out.open("w", encoding="utf-8", newline="\n") as fh:
        fh.write("mode: atomic\n")
        for (block, stmts), count in sorted(merged.items()):
            fh.write(f"{block} {stmts} {count}\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())