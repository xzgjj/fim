#!/usr/bin/env python3
"""Sync script-generated test counts in docs/testing.md.

The strategy table in docs/testing.md is the single source of truth for
scope/level/runner/args/metadata. Only the `files`, `tests`, and `benchmarks`
tokens in the Metadata column are regenerated from the actual test tree.

Usage:
    python3 scripts/gen_testing.py          # rewrite docs/testing.md in place
    python3 scripts/gen_testing.py --check  # exit 1 if docs/testing.md is stale

Metadata `kind` selects the counter: `go` (default) counts *_test.go under
`dir`; `vitest` / `playwright` count *.spec.ts files and it()/test() cases.
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

BEGIN_MARKER = "<!-- BEGIN:TEST_STRATEGY -->"
END_MARKER = "<!-- END:TEST_STRATEGY -->"

TEST_FUNC_RE = re.compile(r"^\s*func\s+(Test\w+)\s*\(", re.MULTILINE)
BENCH_FUNC_RE = re.compile(r"^\s*func\s+(Benchmark\w+)\s*\(", re.MULTILINE)
WEB_TEST_RE = re.compile(r"^\s*(?:it|test)(?:\.(?:each|only|skip|concurrent|fixme))?\s*\(", re.MULTILINE)
SEPARATOR_CELL_RE = re.compile(r"^:?-{2,}:?$")
META_KV_RE = re.compile(r"^([A-Za-z0-9_-]+)=(.*)$")
COUNT_KEYS = ("files", "tests", "benchmarks")


def repo_root() -> Path:
    return Path(__file__).resolve().parent.parent


def count_tests(directory: Path) -> tuple[int, int, int]:
    """Return (files, test_functions, benchmark_functions) under directory."""
    if not directory.is_dir():
        return 0, 0, 0

    files = tests = benchmarks = 0
    for test_file in sorted(directory.rglob("*_test.go")):
        files += 1
        content = test_file.read_text(encoding="utf-8", errors="replace")
        tests += len(TEST_FUNC_RE.findall(content))
        benchmarks += len(BENCH_FUNC_RE.findall(content))
    return files, tests, benchmarks


def count_web_tests(directory: Path) -> tuple[int, int, int]:
    """Return (files, test_cases, 0) for Vitest/Playwright *.spec.ts files."""
    if not directory.is_dir():
        return 0, 0, 0

    files = tests = 0
    for spec_file in sorted(directory.rglob("*.spec.ts")):
        files += 1
        content = spec_file.read_text(encoding="utf-8", errors="replace")
        tests += len(WEB_TEST_RE.findall(content))
    return files, tests, 0


def refresh_metadata(meta: str, scope: str, level: str, root: Path) -> str:
    entries: list[list[str | None]] = []
    for raw in meta.split(";"):
        token = raw.strip()
        if not token:
            continue
        match = META_KV_RE.match(token)
        if match:
            entries.append([match.group(1), match.group(2).strip()])
        else:
            entries.append([token, None])

    directory = next(
        (value for key, value in entries if key == "dir" and value), None
    )
    kind = next(
        (value for key, value in entries if key == "kind" and value), "go"
    )
    if not directory:
        directory = f"test/{level}/{scope}"
        entries.insert(0, ["dir", directory])

    if kind in {"vitest", "playwright"}:
        files, tests, benchmarks = count_web_tests(root / directory)
    else:
        files, tests, benchmarks = count_tests(root / directory)
    generated = {
        "files": str(files),
        "tests": str(tests),
        "benchmarks": str(benchmarks),
    }

    for key in COUNT_KEYS:
        for entry in entries:
            if entry[0] == key:
                entry[1] = generated[key]
                break
        else:
            entries.append([key, generated[key]])

    rendered = []
    for key, value in entries:
        rendered.append(key if value is None else f"{key}={value}")
    return "; ".join(rendered)


def render_block(block: str, root: Path) -> str:
    rendered_lines: list[str] = []
    for line in block.splitlines():
        stripped = line.strip()
        if stripped.startswith("|") and stripped.endswith("|"):
            cells = [cell.strip() for cell in stripped.strip("|").split("|")]
            is_separator = bool(cells) and all(
                SEPARATOR_CELL_RE.match(cell.replace(" ", "")) for cell in cells
            )
            is_header = bool(cells) and cells[0].startswith("Scope")
            if len(cells) == 5 and not is_separator and not is_header:
                cells[4] = refresh_metadata(cells[4], cells[0], cells[1], root)
                line = "| " + " | ".join(cells) + " |"
        rendered_lines.append(line)
    rendered = "\n".join(rendered_lines)
    if block.endswith("\n"):
        rendered += "\n"
    return rendered


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--check",
        action="store_true",
        help="verify docs/testing.md is in sync without writing changes",
    )
    args = parser.parse_args()

    root = repo_root()
    doc_path = root / "docs" / "testing.md"
    if not doc_path.is_file():
        print(f"error: {doc_path} not found", file=sys.stderr)
        return 1

    text = doc_path.read_text(encoding="utf-8")
    if BEGIN_MARKER not in text or END_MARKER not in text:
        print(
            "error: strategy markers missing in docs/testing.md "
            f"({BEGIN_MARKER} / {END_MARKER})",
            file=sys.stderr,
        )
        return 1

    before, rest = text.split(BEGIN_MARKER, 1)
    block, after = rest.split(END_MARKER, 1)
    new_block = render_block(block, root)
    new_text = before + BEGIN_MARKER + new_block + END_MARKER + after

    if new_text == text:
        print("docs/testing.md counts are up to date")
        return 0

    if args.check:
        print(
            "docs/testing.md is out of date; run: python3 scripts/gen_testing.py",
            file=sys.stderr,
        )
        return 1

    doc_path.write_text(new_text, encoding="utf-8", newline="\n")
    print("updated docs/testing.md counts")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())