#!/usr/bin/env python3
"""FIM unified CI gate, runnable locally and in GitHub Actions."""

from __future__ import annotations

import argparse
import fnmatch
import hashlib
import json
import os
import re
import shlex
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
POLICY_PATH = ROOT / ".ci" / "policy.json"
EXCLUDED_DIRS = {
    ".git",
    ".cache",
    ".agents",  # 本地 agent worktree 残留，不属于项目源码
    "build",
    "bin",
    "dist",
    "vendor",
    "node_modules",
    "__pycache__",
}
MARKDOWN_SUFFIXES = {".md", ".markdown"}
TEST_FUNC_RE = re.compile(r"^func\s+((?:Test|Benchmark|Fuzz)\w+)\s*\(", re.MULTILINE)
GO_FUNC_RE = re.compile(r"^func\s+(?:\([^)]*\)\s*)?(\w+)\s*\(", re.MULTILINE)
LINK_RE = re.compile(r"!?\[[^\]]*\]\(([^)\s]+)(?:\s+\"[^\"]*\")?\)")
BRANCH_RE = re.compile(r"\b(if|for|case)\b|&&|\|\|")


def diagnose_failure(message: str) -> tuple[str, str]:
    """Return (reason, fix_hint) so CI failures are actionable without guessing rules."""
    text = message.lower()
    if (
        "test protection violation" in text
        or "protected regression test changed" in text
        or "test deletion alert" in text
        or "new t.skip()" in text
    ):
        return (
            "受保护回归测试被修改、删除或新增跳过（PR 治理规则，需要批准）",
            "若属合理变更：保持断言强度，在 PR 上加标签 `ci:override-test-change`，"
            "并由指定批准人在当前 HEAD 批准（单人维护者用 PR 评论单独一行 "
            "`/ci approve <完整 HEAD SHA>`）；本地 pre-push 只记录不拦截，由 PR CI 严格校验。"
            "若是误改，请还原对应测试。",
        )
    if "ci rule files changed" in text:
        return (
            "CI 规则文件（.github/.ci/.githooks/scripts/ci.py 等）被修改，需要指定批准人批准",
            "规则只允许收紧、不得放宽；在 PR 上由指定批准人在当前 HEAD 批准（单人维护者用 "
            "`/ci approve <完整 HEAD SHA>` 评论）。本地 pre-push 只记录不拦截，由 PR CI 严格校验。",
        )
    if "policy loosening detected" in text:
        return (
            "CI 策略被放宽（规则只允许收紧）",
            "恢复 `.ci/policy.json` 或规则原阈值；确需放宽时在 PR 上加标签 "
            "`ci:override-policy-loosen` 并取得指定批准人在当前 HEAD 的批准。",
        )
    if (
        "diff touches" in text
        or "diff changes" in text
        or "outside scope whitelist" in text
    ):
        return (
            "PR 改动范围/规模超过 `.ci/policy.json` 的 budgets 上限",
            "必要改动请在 PR 上加标签 `ci:override-diff-budget`（文件/行数超限）或 "
            "`ci:override-scope`（超出路径白名单），并取得指定批准人在当前 HEAD 的批准"
            "（单人维护者用 `/ci approve <完整 HEAD SHA>`）；否则拆小改动。本地 pre-push 只记录不拦截。",
        )
    if "golangci-lint" in text:
        if "timeout" in text or "deadline exceeded" in text:
            return (
                "golangci-lint 执行超时（context deadline exceeded）",
                "在仓库根目录复现：`golangci-lint run --config .golangci.yml --timeout 5m ./...`；"
                "确认无卡死的残留进程/高负载后重跑 `python scripts/ci.py quality`，不要用 `--no-verify` 绕过。",
            )
        return (
            "golangci-lint 检测到编译、lint 或未使用代码问题",
            "运行 `golangci-lint run --config .golangci.yml --timeout 5m ./...` 查看 `文件:行:规则` 并逐条修复；"
            "常见修法见 `.golangci.yml`（ST1017 禁止 Yoda 条件等）。",
        )
    if "cyclomatic complexity" in text:
        return (
            "函数圈复杂度超过 `.ci/policy.json` 的 `complexity.max_cyclomatic` 上限",
            "拆分条件分支为小函数/早返回，降低 if/for/case 数量后重跑 `python scripts/ci.py quality`；"
            "不得通过放宽 `.ci/policy.json` 绕过。",
        )
    if "duplication ratio" in text:
        return (
            "Go 代码重复率超过 `.ci/policy.json` 的 `duplication.max_ratio` 上限",
            "抽取公共 helper 或合并重复分支，随后运行 `python scripts/ci.py quality`；"
            "若确需例外，走治理 override 流程，不直接改阈值。",
        )
    if "documents checked" in text or "document" in text or "markdown" in text:
        return (
            "文档门禁未通过（字数预算、重复段落或链接检查）",
            "按上方提示精简/去重并修正链接；改测试计数后运行 `python scripts/gen_testing.py`，"
            "再执行 `python scripts/ci.py docs` 复验。",
        )
    if "testing strategy counts" in text:
        return (
            "`docs/testing.md` 的测试计数与代码不一致",
            "运行 `python scripts/gen_testing.py` 更新计数，再执行 `python scripts/gen_testing.py --check`。",
        )
    if "python syntax" in text:
        return (
            "Python 语法检查失败",
            "按上方文件与行号修复语法，运行 `python -m py_compile <file>` 后重跑 `python scripts/ci.py`。",
        )
    if "gofmt" in text or "go format" in text:
        return (
            "Go 源码未按 gofmt 格式化",
            "对改动文件执行 `gofmt -w <file>` 后重跑 `python scripts/ci.py quality`。",
        )
    if "go build" in text or "go vet" in text:
        return (
            "Go 编译或 vet 检查失败",
            "按上方编译输出修复类型/签名/静态检查问题，运行 `go build ./...`、`go vet ./...` 复现后重跑 quality。",
        )
    if "go tests" in text or "integration" in text:
        return (
            "Go 测试失败（单测/集成/E2E/回归）",
            "按上方失败用例执行对应命令复现（集成测试需注入 `FIM_TEST_MYSQL_DSN`，CI 会建临时库并设 `FIM_CI_REQUIRE_MYSQL=1`）；"
            "修复后重跑 `python scripts/ci.py quality`。",
        )
    if "web " in text or "bundle budget" in text or "typecheck" in text:
        return (
            "前端门禁失败（类型检查、单测、构建、包体预算或 E2E）",
            "在 `web/` 下运行对应 `pnpm` 脚本复现；超包体预算需拆分路由/压缩依赖，最后运行 `python scripts/ci.py web`。",
        )
    if "sql" in text:
        return (
            "SQL 基线或迁移幂等检查失败",
            "检查 `deploy/sql/*.sql` 与 `deploy/sql/migrations/*.sql` 的语法/幂等性，运行 `python scripts/ci.py sql` 复验。",
        )
    if "policy" in text:
        return (
            "CI 治理策略检查失败（阈值被放宽或越权路径）",
            "恢复 `.ci/policy.json` 原阈值或走批准流程加 override 标签；本地运行 `python scripts/ci.py governance --base <base>` 复验。",
        )
    return (
        "检查未通过",
        "查看上方具体命令输出定位文件与断言，修复后重跑 `python scripts/ci.py`（或对应子命令）；禁止使用 `git push --no-verify` 跳过门禁。",
    )


class Report:
    def __init__(self) -> None:
        self.failures: list[str] = []
        self.failure_hints: list[tuple[str, str, str]] = []
        self.notes: list[str] = []

    def fail(self, message: str) -> None:
        reason, fix = diagnose_failure(message)
        self.failures.append(message)
        self.failure_hints.append((message, reason, fix))
        print(f"[FAIL] {message}")
        print(f"  原因: {reason}")
        print(f"  修复: {fix}")

    def info(self, message: str) -> None:
        self.notes.append(message)
        print(f"[ OK ] {message}")

    def skip(self, message: str) -> None:
        self.notes.append(message)
        print(f"[SKIP] {message}")


def load_policy() -> dict:
    return json.loads(POLICY_PATH.read_text(encoding="utf-8"))


def git(*args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        ["git", "-c", "core.quotepath=false", *args],
        cwd=ROOT,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
    )


def git_show(base: str, path: str) -> str | None:
    proc = subprocess.run(
        ["git", "-c", "core.quotepath=false", "show", f"{base}:{path}"],
        cwd=ROOT,
        capture_output=True,
    )
    if proc.returncode != 0:
        return None
    return proc.stdout.decode("utf-8", errors="replace")


def resolve_base(explicit: str | None = None) -> str | None:
    if explicit:
        return explicit
    for env_key in ("CI_BASE_SHA", "GITHUB_BASE_SHA", "GITHUB_BEFORE"):
        value = os.environ.get(env_key)
        if value and set(value) != {"0"}:
            return value
    event_path = os.environ.get("GITHUB_EVENT_PATH")
    if event_path and Path(event_path).is_file():
        try:
            event = json.loads(Path(event_path).read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            event = {}
        pr = event.get("pull_request")
        if pr and pr.get("base", {}).get("sha"):
            return pr["base"]["sha"]
        before = event.get("before")
        if before and set(before) != {"0"}:
            return before
    for candidate in ("origin/main", "main"):
        if git("rev-parse", "--verify", "--quiet", candidate).returncode == 0:
            return candidate
    return None


def merge_base_available(base: str) -> bool:
    return git("merge-base", base, "HEAD").returncode == 0


def parse_name_status(text: str) -> list[tuple[str, str | None, str | None]]:
    """Parse git --name-status output into (status, old_path, new_path) rows."""
    entries: list[tuple[str, str | None, str | None]] = []
    for line in text.splitlines():
        parts = line.split("\t")
        if len(parts) < 2:
            continue
        status = parts[0]
        if status.startswith(("R", "C")) and len(parts) >= 3:
            entries.append((status, parts[1], parts[2]))
        elif status == "A":
            entries.append((status, None, parts[1]))
        elif status == "D":
            entries.append((status, parts[1], None))
        else:
            entries.append((status, parts[1], parts[1]))
    return entries


def diff_entries(base: str | None) -> list[tuple[str, str, str | None]]:
    """Return list of (status, old_path, new_path) for base...HEAD."""
    if not base:
        return []
    rev = f"{base}...HEAD" if merge_base_available(base) else f"{base}..HEAD"
    proc = git("diff", "--name-status", "-M", rev)
    if proc.returncode != 0:
        return []
    return [
        (status, old or new or "", new)
        for status, old, new in parse_name_status(proc.stdout)
    ]


def changed_paths(entries: list[tuple[str, str | None, str | None]]) -> list[str]:
    return [new or old for _status, old, new in entries if (new or old)]


def base_has_policy(base: str | None) -> bool:
    if not base:
        return False
    return git("cat-file", "-e", f"{base}:.ci/policy.json").returncode == 0


def is_bootstrap(base: str | None) -> bool:
    return not base_has_policy(base)


def read_event() -> dict:
    event_path = os.environ.get("GITHUB_EVENT_PATH")
    if not event_path or not Path(event_path).is_file():
        return {}
    try:
        return json.loads(Path(event_path).read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return {}


def github_list(path: str, token: str) -> list[dict]:
    """Fetch all pages from a list endpoint; failures degrade to an empty list."""
    headers = {
        "Authorization": f"Bearer {token}",
        "Accept": "application/vnd.github+json",
        "User-Agent": "fim-ci",
    }
    items: list[dict] = []
    separator = "&" if "?" in path else "?"
    for page in range(1, 11):
        url = f"{path}{separator}per_page=100&page={page}"
        request = urllib.request.Request(url, headers=headers)
        try:
            with urllib.request.urlopen(request, timeout=15) as response:
                batch = json.loads(response.read().decode("utf-8"))
        except (urllib.error.URLError, TimeoutError, json.JSONDecodeError):
            return []
        if not isinstance(batch, list):
            return []
        items.extend(item for item in batch if isinstance(item, dict))
        if len(batch) < 100:
            break
    return items


def is_self_approval_comment(body: str, head_sha: str) -> bool:
    """Return true when a PR comment contains the exact commit-bound approval line."""
    pattern = re.compile(
        rf"^\s*/ci\s+approve\s+{re.escape(head_sha)}\s*$", re.MULTILINE
    )
    return bool(pattern.search(body or ""))


def has_self_approval(ctx: dict, policy: dict) -> bool:
    """Allow the designated approver to approve their own PR in a solo repository."""
    ci_policy = policy.get("ci") or {}
    approver = policy["designated_approver"]
    if not ci_policy.get("allow_self_approval"):
        return False
    if not ctx["is_pr"] or ctx["author"] != approver or not ctx["head_sha"]:
        return False
    return any(
        comment.get("author") == approver
        and is_self_approval_comment(comment.get("body", ""), ctx["head_sha"])
        for comment in ctx.get("comments", [])
    )


def approval_hint(policy: dict) -> str:
    approver = policy["designated_approver"]
    hint = (
        f"an APPROVED review on the current HEAD from @{approver} "
        "who is not the PR author"
    )
    if (policy.get("ci") or {}).get("allow_self_approval"):
        hint += (
            ", or for the solo maintainer a PR comment line "
            "`/ci approve <full current HEAD sha>`"
        )
    return hint


def pr_context() -> dict:
    event_name = os.environ.get("GITHUB_EVENT_NAME", "")
    event = read_event()
    pr = event.get("pull_request") if event_name == "pull_request" else None
    ctx = {
        "is_pr": bool(pr),
        "number": None,
        "author": None,
        "head_sha": os.environ.get("GITHUB_SHA"),
        "labels": set(),
        "approvals": set(),
        "comments": [],
    }
    if pr:
        ctx["number"] = pr.get("number")
        ctx["author"] = (pr.get("user") or {}).get("login")
        ctx["head_sha"] = (pr.get("head") or {}).get("sha") or ctx["head_sha"]
        ctx["labels"] = {
            item.get("name", "")
            for item in (pr.get("labels") or [])
            if isinstance(item, dict)
        }
    token = os.environ.get("GITHUB_TOKEN") or os.environ.get("GH_TOKEN")
    repo = os.environ.get("GITHUB_REPOSITORY")
    if ctx["is_pr"] and token and repo and ctx["number"] and ctx["head_sha"]:
        base_url = f"https://api.github.com/repos/{repo}"
        reviews = github_list(
            f"{base_url}/pulls/{ctx['number']}/reviews", token
        )
        latest: dict[str, dict] = {}
        for review in reviews:
            login = (review.get("user") or {}).get("login")
            if login and review.get("state") in {"APPROVED", "CHANGES_REQUESTED", "DISMISSED"}:
                latest[login] = review
        for login, review in latest.items():
            if (
                review.get("state") == "APPROVED"
                and review.get("commit_id") == ctx["head_sha"]
            ):
                ctx["approvals"].add(login)
        comments = github_list(
            f"{base_url}/issues/{ctx['number']}/comments", token
        )
        for comment in comments:
            login = (comment.get("user") or {}).get("login")
            body = comment.get("body")
            if login and isinstance(body, str):
                ctx["comments"].append({"author": login, "body": body})
    return ctx


def has_human_approval(ctx: dict, policy: dict) -> bool:
    approver = policy["designated_approver"]
    if (
        ctx["is_pr"]
        and approver in ctx["approvals"]
        and ctx["author"] != approver
    ):
        return True
    return has_self_approval(ctx, policy)


def is_remote_push() -> bool:
    """Return true for the post-merge push workflow on GitHub Actions."""
    return (
        os.environ.get("GITHUB_ACTIONS") == "true"
        and os.environ.get("GITHUB_EVENT_NAME") == "push"
    )


def require_override(
    report: Report, ctx: dict, policy: dict, label: str, reason: str
) -> None:
    if not ctx["is_pr"]:
        if is_remote_push():
            report.skip(
                f"{reason} (post-merge push CI records only; PR CI enforces approval)"
            )
        else:
            report.skip(
                f"{reason} (local/non-PR run records only; PR CI enforces "
                f"label {label} plus approval)"
            )
        return
    if label in ctx["labels"] and has_human_approval(ctx, policy):
        report.info(
            f"override accepted via label {label} and approval by "
            f"@{policy['designated_approver']}: {reason}"
        )
        return
    report.fail(
        f"{reason}; add label {label} and obtain {approval_hint(policy)}"
    )


def iter_files(suffixes: set[str] | None = None) -> list[Path]:
    files: list[Path] = []
    for path in ROOT.rglob("*"):
        rel = path.relative_to(ROOT)
        if any(part in EXCLUDED_DIRS for part in rel.parts):
            continue
        if not path.is_file():
            continue
        if suffixes is not None and path.suffix.lower() not in suffixes:
            continue
        files.append(path)
    return sorted(files)


def run_sync(report: Report) -> None:
    proc = subprocess.run(
        [sys.executable, str(ROOT / "scripts" / "gen_testing.py"), "--check"],
        cwd=ROOT,
        capture_output=True,
        text=True,
    )
    if proc.returncode != 0:
        report.fail(
            "docs/testing.md test counts are stale; run: python scripts/gen_testing.py"
        )
    else:
        report.info("testing strategy counts are in sync")


def doc_kind(path: Path, policy: dict) -> tuple[str, int | None]:
    docs = policy["docs"]
    name = path.name.lower()
    for pattern in docs["planning_names"]:
        if fnmatch.fnmatch(name, pattern.lower()):
            return "planning", docs["planning_max_chars"]
    for pattern in docs["unlimited_patterns"]:
        if fnmatch.fnmatch(name, pattern.lower()):
            return "reference", None
    return "general", docs["default_max_chars"]


def tracked_doc_files() -> list[Path]:
    """Return versioned markdown files; local ignored notes are not part of CI."""
    try:
        proc = subprocess.run(
            ["git", "-C", str(ROOT), "ls-files", "-z", "--", "*.md", "*.markdown"],
            capture_output=True,
            check=True,
        )
    except (OSError, subprocess.CalledProcessError):
        return [
            path
            for path in iter_files(MARKDOWN_SUFFIXES)
            if path.name.lower() != "license" and "落地" not in path.parts
        ]
    files: list[Path] = []
    for raw in proc.stdout.decode("utf-8", errors="replace").split("\0"):
        if not raw:
            continue
        path = ROOT / raw
        if not path.is_file():
            continue
        if path.suffix.lower() not in MARKDOWN_SUFFIXES:
            continue
        rel = path.relative_to(ROOT)
        if any(part in EXCLUDED_DIRS for part in rel.parts):
            continue
        if path.name.lower() == "license" or "落地" in path.parts:
            continue
        files.append(path)
    return sorted(files)


def check_docs(report: Report, policy: dict) -> None:
    docs = tracked_doc_files()
    paragraph_map: dict[str, list[str]] = {}
    min_chars = policy["docs"]["duplicate_paragraph_min_chars"]
    budget_violations = 0

    for path in docs:
        rel = path.relative_to(ROOT).as_posix()
        text = path.read_text(encoding="utf-8", errors="replace")
        kind, limit = doc_kind(path, policy)
        if limit is not None and len(text) > limit:
            budget_violations += 1
            report.fail(
                f"doc budget exceeded: {rel} has {len(text)} chars > {limit} "
                f"({kind})"
            )
        # Fenced code blocks are intentionally identical across translations
        # (commands, snippets); compare prose only for duplicate detection.
        stripped = re.sub(r"```.*?```", "", text, flags=re.S)
        for block in re.split(r"\n\s*\n", stripped):
            normalized = " ".join(block.split())
            if len(normalized) < min_chars:
                continue
            paragraph_map.setdefault(normalized, []).append(rel)
        for match in LINK_RE.finditer(stripped):
            target = match.group(1).strip()
            if target.startswith(("http://", "https://", "mailto:", "#")):
                continue
            target_path = target.split("#", 1)[0]
            if not target_path:
                continue
            resolved = (path.parent / target_path).resolve()
            if not resolved.exists():
                report.fail(f"broken doc link in {rel}: {target}")

    for normalized, locations in paragraph_map.items():
        if len(locations) > 1:
            report.fail(
                "duplicate paragraph detected (>="
                f"{min_chars} chars) in {', '.join(sorted(set(locations)))}: "
                f"{normalized[:50]}..."
            )

    if budget_violations == 0:
        report.info(
            f"documents checked: {len(docs)} versioned files, "
            f"budget/duplicate/link checks passed"
        )


def check_python_syntax(report: Report) -> None:
    py_files = iter_files({".py"})
    for path in py_files:
        rel = path.relative_to(ROOT).as_posix()
        try:
            compile(path.read_text(encoding="utf-8"), rel, "exec")
        except SyntaxError as exc:
            report.fail(f"python syntax error in {rel}: {exc}")
    report.info(f"python syntax checked: {len(py_files)} files")
    test_proc = subprocess.run(
        [
            sys.executable,
            "-m",
            "unittest",
            "discover",
            "-s",
            str(ROOT / "scripts"),
            "-p",
            "test_*.py",
        ],
        cwd=ROOT,
        capture_output=True,
        text=True,
    )
    if test_proc.returncode != 0:
        report.fail(
            "python unit tests failed: "
            + (test_proc.stdout + test_proc.stderr).strip()[-500:]
        )
    else:
        report.info("python CI script unit tests passed")


def check_tests(
    report: Report, policy: dict, base: str | None, ctx: dict
) -> None:
    if not base:
        report.skip("no base commit for test protection diff")
        return
    bootstrap = is_bootstrap(base)
    ownership = policy["protected_tests"]["ownership_patterns"]
    protected = policy["protected_tests"]["patterns"]
    entries = diff_entries(base)
    issues = 0
    details: list[str] = []

    for status, old, new in entries:
        path = new or old
        if not path:
            continue
        is_test_file = path.endswith("_test.go") or path.startswith("test/")
        if not is_test_file:
            continue
        old_text = git_show(base, old) if old and status != "A" else None
        new_text = ""
        if new and status != "D":
            new_file = ROOT / new
            if new_file.is_file():
                new_text = new_file.read_text(encoding="utf-8", errors="replace")
        old_tests = set(TEST_FUNC_RE.findall(old_text or ""))
        new_tests = set(TEST_FUNC_RE.findall(new_text))
        removed = sorted(old_tests - new_tests)
        if removed:
            issues += 1
            details.append(
                f"test deletion alert in {path}: removed {', '.join(removed)}"
            )
        if old_text is not None and new_text:
            old_skips = old_text.count("t.Skip(")
            new_skips = new_text.count("t.Skip(")
            if new_skips > old_skips:
                issues += 1
                details.append(
                    f"new t.Skip() added in {path} ({old_skips} -> {new_skips})"
                )
        if any(fnmatch.fnmatch(path, pat) for pat in ownership):
            pass
        if any(fnmatch.fnmatch(path, pat) for pat in protected) and old_text is not None:
            if status != "A":
                issues += 1
                details.append(
                    f"protected regression test changed or removed: {path} "
                    f"({status})"
                )

    if issues:
        if bootstrap:
            report.info("first CI baseline: historical test changes are grandfathered")
        else:
            require_override(
                report,
                ctx,
                policy,
                "ci:override-test-change",
                f"{issues} test protection violation(s) detected: "
                + "; ".join(details),
            )
    else:
        report.info("protected tests and test deletion checks passed")


def policy_loosenings(old: dict, new: dict) -> list[str]:
    problems: list[str] = []

    def check_upper(path: str, old_val, new_val) -> None:
        if new_val is not None and old_val is not None and new_val > old_val:
            problems.append(f"{path} loosened: {old_val} -> {new_val}")

    def check_lower(path: str, old_val, new_val) -> None:
        if new_val is not None and old_val is not None and new_val < old_val:
            problems.append(f"{path} loosened: {old_val} -> {new_val}")

    for key in ("default_max_chars", "planning_max_chars"):
        old_val = old.get("docs", {}).get(key)
        new_val = new.get("docs", {}).get(key)
        if isinstance(old_val, int) and isinstance(new_val, int) and new_val > old_val:
            problems.append(f"docs.{key} loosened: {old_val} -> {new_val}")
    dup_old = old.get("docs", {}).get("duplicate_paragraph_min_chars")
    dup_new = new.get("docs", {}).get("duplicate_paragraph_min_chars")
    if isinstance(dup_old, int) and isinstance(dup_new, int) and dup_new < dup_old:
        problems.append(
            "docs.duplicate_paragraph_min_chars loosened: "
            f"{dup_old} -> {dup_new}"
        )
    for key in ("max_changed_files", "max_changed_lines"):
        old_val = old.get("budgets", {}).get(key)
        new_val = new.get("budgets", {}).get(key)
        if isinstance(old_val, int) and isinstance(new_val, int) and new_val > old_val:
            problems.append(f"budgets.{key} loosened: {old_val} -> {new_val}")
    old_ratio = old.get("duplication", {}).get("max_ratio")
    new_ratio = new.get("duplication", {}).get("max_ratio")
    if isinstance(old_ratio, (int, float)) and isinstance(new_ratio, (int, float)):
        if new_ratio > old_ratio:
            problems.append(f"duplication.max_ratio loosened: {old_ratio} -> {new_ratio}")
    old_block = old.get("duplication", {}).get("min_block_lines")
    new_block = new.get("duplication", {}).get("min_block_lines")
    if isinstance(old_block, int) and isinstance(new_block, int) and new_block < old_block:
        problems.append(
            f"duplication.min_block_lines loosened: {old_block} -> {new_block}"
        )
    old_cx = old.get("complexity", {}).get("max_cyclomatic")
    new_cx = new.get("complexity", {}).get("max_cyclomatic")
    if isinstance(old_cx, int) and isinstance(new_cx, int) and new_cx > old_cx:
        problems.append(f"complexity.max_cyclomatic loosened: {old_cx} -> {new_cx}")

    def missing(base_list, new_list, name: str) -> None:
        if not isinstance(base_list, list) or not isinstance(new_list, list):
            return
        missing_items = sorted(set(base_list) - set(new_list))
        if missing_items:
            problems.append(f"{name} removed: {', '.join(missing_items)}")

    missing(old.get("rule_files"), new.get("rule_files"), "rule_files")
    missing(
        old.get("protected_tests", {}).get("patterns"),
        new.get("protected_tests", {}).get("patterns"),
        "protected_tests.patterns",
    )
    old_allowed = set(old.get("budgets", {}).get("allowed_paths") or [])
    new_allowed = set(new.get("budgets", {}).get("allowed_paths") or [])
    added_allowed = sorted(new_allowed - old_allowed)
    if added_allowed:
        problems.append(f"budgets.allowed_paths expanded: {', '.join(added_allowed)}")
    old_exclude = set(old.get("budgets", {}).get("exclude") or [])
    new_exclude = set(new.get("budgets", {}).get("exclude") or [])
    added_exclude = sorted(new_exclude - old_exclude)
    if added_exclude:
        problems.append(f"budgets.exclude expanded: {', '.join(added_exclude)}")
    old_planning = set(old.get("docs", {}).get("planning_names") or [])
    new_planning = set(new.get("docs", {}).get("planning_names") or [])
    removed_planning = sorted(old_planning - new_planning)
    if removed_planning:
        problems.append(f"docs.planning_names removed: {', '.join(removed_planning)}")
    old_unlimited = set(old.get("docs", {}).get("unlimited_patterns") or [])
    new_unlimited = set(new.get("docs", {}).get("unlimited_patterns") or [])
    added_unlimited = sorted(new_unlimited - old_unlimited)
    if added_unlimited:
        problems.append(
            "docs.unlimited_patterns expanded: " + ", ".join(added_unlimited)
        )
    old_self_approval = (old.get("ci") or {}).get("allow_self_approval", False)
    new_self_approval = (new.get("ci") or {}).get("allow_self_approval", False)
    if new_self_approval and not old_self_approval:
        problems.append("ci.allow_self_approval enabled: false -> true")
    return problems


def check_governance(
    report: Report, policy: dict, base: str | None, ctx: dict
) -> None:
    if not base:
        report.skip("no base commit for governance checks")
        return
    entries = diff_entries(base)
    paths = changed_paths(entries)
    rule_patterns = policy["rule_files"]
    changed_rules = sorted(
        {
            path
            for path in paths
            if any(fnmatch.fnmatch(path, pat) for pat in rule_patterns)
        }
    )
    if not changed_rules:
        report.info("no CI rule files changed")
        return
    if is_bootstrap(base):
        report.info(
            "first CI introduction baseline: rule files accepted without prior approval"
        )
        return
    if not ctx["is_pr"]:
        stage = "post-merge push CI" if is_remote_push() else "local/non-PR run"
        report.skip(
            "rule files changed on "
            + stage
            + " ("
            + ", ".join(changed_rules)
            + "); approval and policy-tightening checks are enforced by PR CI"
        )
        return

    approved = has_human_approval(ctx, policy)
    if not approved:
        report.fail(
            "CI rule files changed ("
            + ", ".join(changed_rules)
            + "); requires "
            + approval_hint(policy)
        )
    else:
        report.info(
            f"CI rule changes approved by @{policy['designated_approver']}"
        )

    old_policy_text = git_show(base, ".ci/policy.json")
    if old_policy_text:
        try:
            old_policy = json.loads(old_policy_text)
        except json.JSONDecodeError:
            old_policy = {}
        problems = policy_loosenings(old_policy, policy)
        if problems:
            if approved and "ci:override-policy-loosen" in ctx["labels"]:
                report.info(
                    "policy loosening explicitly approved via ci:override-policy-loosen: "
                    + "; ".join(problems)
                )
            else:
                report.fail(
                    "CI policy loosening detected (rules only tighten): "
                    + "; ".join(problems)
                    + "; requires label ci:override-policy-loosen and designated approval"
                )


def check_budget(
    report: Report, policy: dict, base: str | None, ctx: dict
) -> None:
    if not base:
        report.skip("no base commit for diff budget")
        return
    entries = diff_entries(base)
    if not entries:
        report.info("no diff against base")
        return
    if is_bootstrap(base):
        report.info("first CI introduction baseline: diff budget skipped for bootstrap")
        return

    exclude = policy["budgets"]["exclude"]
    relevant = [
        (status, old, new)
        for status, old, new in entries
        if not any(
            fnmatch.fnmatch(new or old, pat) for pat in exclude
        )
    ]
    files_changed = len(relevant)
    max_files = policy["budgets"]["max_changed_files"]
    max_lines = policy["budgets"]["max_changed_lines"]
    if files_changed > max_files:
        require_override(
            report,
            ctx,
            policy,
            "ci:override-diff-budget",
            f"diff touches {files_changed} files > {max_files}",
        )
    else:
        report.info(f"changed files: {files_changed}/{max_files}")

    rev = f"{base}...HEAD" if merge_base_available(base) else f"{base}..HEAD"
    numstat = git("diff", "--numstat", "-M", rev)
    changed_lines = 0
    for line in numstat.stdout.splitlines():
        parts = line.split("\t")
        if len(parts) >= 3 and parts[0].isdigit() and parts[1].isdigit():
            changed_lines += int(parts[0]) + int(parts[1])
    if changed_lines > max_lines:
        require_override(
            report,
            ctx,
            policy,
            "ci:override-diff-budget",
            f"diff changes {changed_lines} lines > {max_lines}",
        )
    else:
        report.info(f"changed lines: {changed_lines}/{max_lines}")

    allowed = policy["budgets"]["allowed_paths"]
    out_of_scope = sorted(
        {
            new or old
            for _status, old, new in relevant
            if not any(fnmatch.fnmatch(new or old, pat) for pat in allowed)
        }
    )
    if out_of_scope:
        require_override(
            report,
            ctx,
            policy,
            "ci:override-scope",
            "files outside scope whitelist: " + ", ".join(out_of_scope),
        )
    else:
        report.info("all changed paths are within scope whitelist")


def go_complexity_and_duplication(
    report: Report, policy: dict, go_files: list[Path]
) -> None:
    max_cx = policy["complexity"]["max_cyclomatic"]
    cx_violations = 0
    total_funcs = 0
    for path in go_files:
        rel = path.relative_to(ROOT).as_posix()
        text = path.read_text(encoding="utf-8", errors="replace")
        lines = text.splitlines()
        current_name: str | None = None
        complexity = 1
        for line in lines:
            if GO_FUNC_RE.match(line):
                current_name = GO_FUNC_RE.match(line).group(1)  # type: ignore[union-attr]
                complexity = 1
                continue
            if current_name is not None:
                complexity += len(BRANCH_RE.findall(line))
                if line.startswith("}"):
                    total_funcs += 1
                    if complexity > max_cx:
                        cx_violations += 1
                        report.fail(
                            f"cyclomatic complexity {complexity} > {max_cx} in "
                            f"{rel}:{current_name}"
                        )
                    current_name = None
    if cx_violations == 0:
        report.info(
            f"Go complexity checked: {total_funcs} functions, limit {max_cx}"
        )

    min_block = policy["duplication"]["min_block_lines"]
    max_ratio = policy["duplication"]["max_ratio"]
    windows: dict[tuple[str, ...], list[tuple[str, int]]] = {}
    significant_total = 0
    file_lines: dict[str, list[str]] = {}
    for path in go_files:
        if path.name.endswith("_test.go"):
            continue
        rel = path.relative_to(ROOT).as_posix()
        raw = path.read_text(encoding="utf-8", errors="replace").splitlines()
        normalized = []
        for idx, line in enumerate(raw, start=1):
            stripped = line.strip()
            if not stripped or stripped.startswith("//"):
                continue
            normalized.append((idx, " ".join(stripped.split())))
        file_lines[rel] = [item[1] for item in normalized]
        significant_total += len(normalized)
        for start in range(0, max(0, len(normalized) - min_block + 1)):
            block = tuple(item[1] for item in normalized[start : start + min_block])
            windows.setdefault(block, []).append((rel, start))
    duplicated_lines: set[tuple[str, int]] = set()
    for block, locations in windows.items():
        if len(locations) < 2:
            continue
        for rel, start in locations:
            for offset in range(min_block):
                duplicated_lines.add((rel, start + offset))
    ratio = (len(duplicated_lines) / significant_total) if significant_total else 0.0
    if ratio > max_ratio:
        report.fail(
            f"Go code duplication ratio {ratio:.2%} > {max_ratio:.2%}"
        )
    else:
        report.info(
            f"Go duplication checked: {ratio:.2%} (limit {max_ratio:.2%})"
        )


def check_quality(report: Report, policy: dict) -> None:
    check_python_syntax(report)
    go_files = [p for p in iter_files({".go"}) if p.name != ""]
    if not go_files:
        report.skip(
            "no Go source files yet; gofmt/vet/build/lint/unused baseline skipped"
        )
        report.info("Go duplication ratio 0.00%; complexity 0 functions")
        return
    go_complexity_and_duplication(report, policy, go_files)
    if not (ROOT / "go.mod").is_file():
        report.skip("go.mod missing; go toolchain checks skipped")
        return
    go_bin = shutil.which("go")
    wsl_go = "" if os.environ.get("FIM_CI_NATIVE_GO") else find_wsl_go()
    if go_bin or wsl_go:
        def run_go_tool(tool: str, args: list[str], local_bin: str | None, extra_env: dict[str, str] | None = None) -> subprocess.CompletedProcess:
            env_extra = extra_env or {}
            if wsl_go and not os.environ.get("FIM_CI_NATIVE_GO"):
                wsl_root = "/mnt/" + ROOT.drive[0].lower() + ROOT.as_posix()[2:]
                wsl_go_path = find_wsl_gopath(wsl_root)
                env_prefix = "".join(
                    f"{k}={shlex.quote(v)} " for k, v in sorted(env_extra.items())
                )
                cmd = (
                    f"cd {shlex.quote(wsl_root)} && env {env_prefix}"
                    "PATH=/usr/local/bin:/usr/bin:/bin "
                    f"GOPATH={shlex.quote(wsl_go_path)} "
                    f"GOMODCACHE={shlex.quote(wsl_go_path + '/pkg/mod')} "
                    f"GOFLAGS=-mod=mod {tool} {shlex.join(args)}"
                )
                return subprocess.run(
                    ["wsl.exe", "bash", "-c", cmd],
                    cwd=ROOT, capture_output=True, text=True,
                    encoding="utf-8", errors="replace",
                )
            env = dict(os.environ)
            env.update(env_extra)
            return subprocess.run(
                [local_bin or tool, *args],
                cwd=ROOT, capture_output=True, text=True,
                encoding="utf-8", errors="replace", env=env,
            )

        gofmt = "gofmt" if wsl_go else shutil.which("gofmt")
        if gofmt:
            proc = run_go_tool("gofmt", ["-l", "."], gofmt)
            unformatted = [
                line
                for line in proc.stdout.splitlines()
                if line.strip() and "vendor/" not in line
            ]
            if unformatted:
                report.fail("gofmt needed: " + ", ".join(unformatted))
            else:
                report.info("gofmt passed")
        for label, args in (
            ("go build", ["build", "./..."]),
            ("go vet", ["vet", "./..."]),
        ):
            proc = run_go_tool("go", args, go_bin)
            if proc.returncode != 0:
                report.fail(f"{label} failed: {proc.stderr.strip()[:300]}")
            else:
                report.info(f"{label} passed")
        go_tests = policy.get("go_tests", {})
        if go_tests.get("enabled", True):
            default_args = [
                "-tags=unit", "-count=1",
                "./test/unit/...", "./app/...", "./pkg/...", "./internal/...",
            ]
            commands = go_tests.get("commands") or [go_tests.get("args", default_args)]
            for test_args in commands:
                is_integration = "-tags=integration" in test_args
                temp_db = None
                extra_env: dict[str, str] | None = None
                if is_integration:
                    temp_db, dsn, reason = create_temp_mysql_db()
                    if not dsn:
                        report.fail(
                            "integration tests require a temporary MySQL database: "
                            + reason
                        )
                        continue
                    extra_env = {
                        "FIM_TEST_MYSQL_DSN": dsn,
                        "FIM_CI_REQUIRE_MYSQL": "1",
                    }
                try:
                    proc = run_go_tool("go", ["test", *test_args], go_bin, extra_env)
                    if proc.returncode != 0:
                        output = (proc.stdout + proc.stderr).strip()
                        report.fail(f"go tests failed ({' '.join(test_args)}): {output[-800:]}")
                    else:
                        if is_integration:
                            report.info("go tests passed (integration, temp database " + str(temp_db) + ")")
                        else:
                            report.info("go tests passed (" + " ".join(test_args) + ")")
                finally:
                    if is_integration:
                        drop_temp_mysql_db(report, temp_db)
    else:
        report.skip("Go toolchain not installed locally; build/vet skipped")

    lint_bin = shutil.which("golangci-lint")
    wsl_lint = ""
    if not lint_bin and sys.platform == "win32" and shutil.which("wsl.exe"):
        wsl_lint = find_wsl_golangci_lint()
    if lint_bin or wsl_lint:
        if wsl_lint:
            wsl_root = "/mnt/" + ROOT.drive[0].lower() + ROOT.as_posix()[2:]
            wsl_go_path = find_wsl_gopath(wsl_root)
            wsl_bin_dir = wsl_lint.rsplit("/", 1)[0]
            lint_cmd = (
                f"cd {shlex.quote(wsl_root)} && env "
                f"PATH=/usr/local/bin:/usr/bin:/bin:{shlex.quote(wsl_bin_dir)} "
                f"GOPATH={shlex.quote(wsl_go_path)} "
                f"GOMODCACHE={shlex.quote(wsl_go_path + '/pkg/mod')} "
                f"GOFLAGS=-mod=mod {shlex.quote(wsl_lint)} "
                "run --config .golangci.yml --timeout 5m ./..."
            )
            proc = subprocess.run(
                ["wsl.exe", "bash", "-c", lint_cmd],
                cwd=ROOT,
                capture_output=True,
                text=True,
                encoding="utf-8",
                errors="replace",
            )
            lint_label = "golangci-lint (WSL)"
        else:
            proc = subprocess.run(
                [lint_bin, "run", "--config", ".golangci.yml", "--timeout", "5m", "./..."],
                cwd=ROOT,
                capture_output=True,
                text=True,
            )
            lint_label = "golangci-lint"
        if proc.returncode != 0:
            report.fail(
                f"{lint_label} failed: " + (proc.stdout + proc.stderr).strip()[:1200]
            )
        else:
            report.info(f"{lint_label} passed (typecheck/lint/unused)")
    elif os.environ.get("CI"):
        report.fail("golangci-lint is required in CI when go.mod exists")
    else:
        report.skip("golangci-lint not installed locally; CI installs it")


def find_wsl_go() -> str:
    """Returns the WSL go binary path on Windows when available, else ''."""
    if sys.platform != "win32" or not shutil.which("wsl.exe"):
        return ""
    proc = subprocess.run(
        ["wsl.exe", "bash", "-c", "command -v go"],
        capture_output=True, text=True, encoding="utf-8", errors="replace",
    )
    return proc.stdout.strip()


def find_wsl_gopath(wsl_root: str) -> str:
    """Locate the shared Go module cache for main repo and git worktrees."""
    explicit = os.environ.get("FIM_WSL_GOPATH")
    if explicit:
        return explicit
    parts = wsl_root.strip("/").split("/")
    for end in range(len(parts), 0, -1):
        candidate = "/" + "/".join(parts[:end]) + "/gopath"
        probe = subprocess.run(
            ["wsl.exe", "bash", "-c",
             f"[ -d {shlex.quote(candidate + '/pkg/mod/cache/download')} ] && echo {shlex.quote(candidate)}"],
            capture_output=True, text=True, encoding="utf-8", errors="replace",
        )
        if probe.returncode == 0 and probe.stdout.strip():
            return probe.stdout.strip()
    proc = subprocess.run(
        ["wsl.exe", "bash", "-c", "go env GOPATH"],
        capture_output=True, text=True, encoding="utf-8", errors="replace",
    )
    return proc.stdout.strip()


def find_wsl_golangci_lint() -> str:
    """Returns the golangci-lint path inside the default WSL distro, or ''."""
    drive = ROOT.drive[0].lower()
    candidates = [
        f"/mnt/{drive}/devtools/go/bin/golangci-lint",
        "golangci-lint",
    ]
    probe = " || ".join(
        f"[ -x {shlex.quote(c)} ]" if c.startswith("/") else f"command -v {shlex.quote(c)} >/dev/null"
        for c in candidates
    )
    proc = subprocess.run(
        ["wsl.exe", "bash", "-c", f"if {probe}; then "
         f"[ -x {candidates[0]} ] && echo {candidates[0]} || echo {candidates[1]}; fi"],
        capture_output=True,
        text=True,
    )
    return proc.stdout.strip()


def find_web_stray_js() -> list[str]:
    web = ROOT / "web"
    if not web.is_dir():
        return []
    return sorted(
        path.relative_to(ROOT).as_posix()
        for path in web.rglob("*.js")
        if path.is_file() and "node_modules" not in path.parts
    )


def check_web_emit(report: Report) -> None:
    stray = find_web_stray_js()
    if stray:
        report.fail(
            "web typecheck emitted JS beside sources (noEmit must stay enabled): "
            + ", ".join(stray[:5])
        )
    else:
        report.info("web typecheck emitted no JS beside sources")


def run_web_step(
    report: Report, pnpm: str, args: list[str], label: str
) -> subprocess.CompletedProcess[str] | None:
    try:
        proc = subprocess.run(
            [pnpm, *args],
            cwd=ROOT / "web",
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=600,
        )
    except subprocess.TimeoutExpired:
        report.fail(f"{label} timed out")
        return None
    if proc.returncode != 0:
        output = (proc.stdout + proc.stderr).strip()
        report.fail(f"{label} failed: {output[-800:]}")
    else:
        report.info(f"{label} passed")
    return proc


def check_web(report: Report, policy: dict) -> None:
    del policy
    if not (ROOT / "web" / "package.json").is_file():
        report.skip("web/package.json missing; frontend checks skipped")
        return
    pnpm = shutil.which("pnpm")
    if not pnpm:
        if os.environ.get("CI"):
            report.fail("pnpm is required in CI when web/package.json exists")
        else:
            report.skip("pnpm not installed locally; frontend checks skipped")
        return
    if not (ROOT / "web" / "node_modules").is_dir():
        report.fail("web/node_modules missing; run: cd web && pnpm install --frozen-lockfile")
        return
    run_web_step(report, pnpm, ["typecheck"], "web typecheck")
    check_web_emit(report)
    run_web_step(report, pnpm, ["test:unit"], "web unit tests (vitest)")
    build_proc = run_web_step(report, pnpm, ["build"], "web build")
    if build_proc is not None and build_proc.returncode == 0:
        budget_proc = run_web_step(report, pnpm, ["check:budget"], "web bundle budget")
        if budget_proc is not None and budget_proc.returncode == 0:
            summary = [
                line.strip()
                for line in budget_proc.stdout.splitlines()
                if "[check-budget]" in line
            ]
            if summary:
                report.info("web budget: " + summary[-1])
    run_web_step(report, pnpm, ["test:e2e"], "web e2e tests (playwright)")


def check_web_typecheck_precommit(report: Report) -> None:
    if not (ROOT / "web" / "package.json").is_file():
        return
    pnpm = shutil.which("pnpm")
    if not pnpm or not (ROOT / "web" / "node_modules").is_dir():
        report.skip("web toolchain/deps unavailable locally; precommit typecheck skipped")
        return
    run_web_step(report, pnpm, ["typecheck"], "web typecheck (precommit)")
    check_web_emit(report)


SQL_BASELINE_FILES = (
    "00_schemas.sql",
    "10_auth.sql",
    "20_user.sql",
    "30_conversation.sql",
    "40_group.sql",
    "50_file.sql",
    "60_log_system.sql",
)
SQL_VERIFY_PREFIX = "fim_verify_ci_"


def render_sql_baseline(prefix: str, root: Path | None = None) -> list[tuple[str, str]]:
    """Return (filename, SQL) pairs with fim_ schemas redirected to prefix.

    The returned script only creates objects in throwaway verification schemas;
    callers must drop those schemas in a finally block.
    """
    base = root or ROOT
    rendered: list[tuple[str, str]] = []
    for name in SQL_BASELINE_FILES:
        path = base / "deploy" / "sql" / name
        if not path.is_file():
            raise FileNotFoundError(f"baseline SQL missing: {path}")
        rendered.append((name, path.read_text(encoding="utf-8").replace("fim_", prefix)))
    return rendered


def expected_baseline_tables(scripts: list[tuple[str, str]]) -> list[str]:
    """Parse USE/CREATE TABLE statements to derive expected schema.table names."""
    current = ""
    tables: list[str] = []
    for _name, sql in scripts:
        for line in sql.splitlines():
            stripped = line.strip()
            use_match = re.match(r"USE\s+([A-Za-z0-9_]+)\s*;", stripped, re.I)
            if use_match:
                current = use_match.group(1)
                continue
            create_match = re.match(
                r"CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?`?([A-Za-z0-9_]+)`?",
                stripped,
                re.I,
            )
            if create_match and current:
                tables.append(f"{current}.{create_match.group(1)}")
    return sorted(tables)


def _mysql_command(prefix: str) -> tuple[list[str], dict[str, str] | None]:
    """Choose the mysql client invocation for the current environment."""
    env = dict(os.environ)
    explicit = os.environ.get("FIM_SQL_VALIDATE_MYSQL", "").strip()
    if explicit:
        return shlex.split(explicit), None
    host = os.environ.get("FIM_SQL_MYSQL_HOST")
    if host or os.environ.get("CI"):
        binary = shutil.which("mysql")
        if not binary:
            raise RuntimeError("mysql client not found for SQL baseline validation")
        host = host or "127.0.0.1"
        user = os.environ.get("FIM_SQL_MYSQL_USER", "root")
        port = os.environ.get("FIM_SQL_MYSQL_PORT", "3306")
        env["MYSQL_PWD"] = os.environ.get("FIM_SQL_MYSQL_PASSWORD", "root")
        return [binary, "-N", "-h", host, "-P", port, "-u", user], env
    if sys.platform == "win32" and shutil.which("wsl.exe"):
        probe = subprocess.run(
            ["wsl.exe", "bash", "-c", "command -v mysql"],
            capture_output=True, text=True, encoding="utf-8", errors="replace",
        )
        if probe.returncode == 0 and probe.stdout.strip():
            return [
                "wsl.exe", "bash", "-c",
                "mysql -uroot -N --default-character-set=utf8mb4",
            ], None
    binary = shutil.which("mysql")
    if binary:
        user = os.environ.get("FIM_SQL_MYSQL_USER", "root")
        host = os.environ.get("FIM_SQL_MYSQL_HOST", "127.0.0.1")
        port = os.environ.get("FIM_SQL_MYSQL_PORT", "3306")
        if "FIM_SQL_MYSQL_PASSWORD" in os.environ:
            env["MYSQL_PWD"] = os.environ["FIM_SQL_MYSQL_PASSWORD"]
        return [binary, "-N", "-h", host, "-P", port, "-u", user], env
    return [], None


def _run_mysql(cmd: list[str], env: dict[str, str] | None, sql: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        cmd, input=sql, capture_output=True, text=True, env=env,
        encoding="utf-8", errors="replace",
    )


def check_sql_baseline(report: Report) -> None:
    """Import deploy/sql/*.sql into isolated schemas and compare expected tables."""
    prefix = f"{SQL_VERIFY_PREFIX}{os.getpid()}_"
    scripts = render_sql_baseline(prefix)
    expected = expected_baseline_tables(scripts)
    try:
        cmd, env = _mysql_command(prefix)
    except RuntimeError as exc:
        if os.environ.get("CI"):
            report.fail(str(exc))
        else:
            report.skip(f"SQL baseline import check skipped: {exc}")
        return
    if not cmd:
        message = "mysql client unavailable; SQL baseline import check skipped"
        if os.environ.get("CI"):
            report.fail(message)
        else:
            report.skip(message)
        return
    schemas = sorted({name.split(".", 1)[0] for name in expected})
    drop_all = "".join(f"DROP DATABASE IF EXISTS `{s}`;\n" for s in schemas)
    try:
        for name, sql in scripts:
            proc = _run_mysql(cmd, env, sql)
            if proc.returncode != 0:
                detail = (proc.stderr or proc.stdout).strip().replace("\n", " ")[:400]
                report.fail(f"SQL baseline import failed at {name}: {detail}")
                return
        migrations_dir = ROOT / "deploy" / "sql" / "migrations"
        migration_files = sorted(migrations_dir.glob("*.sql")) if migrations_dir.is_dir() else []
        for path in migration_files:
            sql = path.read_text(encoding="utf-8").replace("fim_", prefix)
            proc = _run_mysql(cmd, env, sql)
            if proc.returncode != 0:
                detail = (proc.stderr or proc.stdout).strip().replace("\n", " ")[:400]
                report.fail(f"SQL migration failed at {path.name}: {detail}")
                return
        query = (
            "SELECT CONCAT(table_schema, '.', table_name) "
            "FROM information_schema.tables "
            f"WHERE table_schema LIKE '{prefix}%' ORDER BY 1;"
        )
        proc = _run_mysql(cmd, env, query)
        if proc.returncode != 0:
            report.fail(f"SQL baseline verification query failed: {(proc.stderr or proc.stdout).strip()[:300]}")
            return
        actual = sorted(line.strip() for line in proc.stdout.splitlines() if line.strip())
        if actual != expected:
            missing = sorted(set(expected) - set(actual))
            extra = sorted(set(actual) - set(expected))
            report.fail(f"SQL baseline tables mismatch: missing={missing} extra={extra}")
            return
        report.info(
            f"SQL baseline import passed: {len(scripts)} files, {len(actual)} tables in isolated schemas; "
            f"{len(migration_files)} migrations applied idempotently"
        )
    finally:
        _run_mysql(cmd, env, drop_all)


_TEMP_DBS: dict[str, tuple[list[str], dict[str, str] | None, str | None]] = {}


def _mysql_admin_identity(cmd: list[str], env: dict[str, str] | None) -> tuple[str, str, bool]:
    """Return (user, password, needs_ephemeral_user) for the admin mysql client."""
    if env is not None and "MYSQL_PWD" in env:
        user = os.environ.get("FIM_CI_MYSQL_USER") or os.environ.get("FIM_SQL_MYSQL_USER", "root")
        password = os.environ.get("FIM_CI_MYSQL_PASSWORD") or env.get("MYSQL_PWD", "root")
        return user, password, False
    if any(arg == "-h" for arg in cmd):
        return "root", os.environ.get("FIM_SQL_MYSQL_PASSWORD", "root"), False
    # Local socket root (e.g. WSL auth_socket) cannot be used over TCP, so an
    # ephemeral account scoped to the temporary database is created instead.
    return "", "", True


def create_temp_mysql_db() -> tuple[str, str, str]:
    """Create a throwaway database for integration tests and return (name, DSN, reason).

    Local socket MySQL gets an ephemeral user limited to the temp database;
    TCP MySQL (CI) reuses FIM_CI_MYSQL_*/FIM_SQL_MYSQL_* credentials. The
    database and user are removed by drop_temp_mysql_db after the test command.
    """
    name = f"{SQL_VERIFY_PREFIX}it_{os.getpid()}_{int(time.time() * 1000) % 100000}"
    host = os.environ.get("FIM_CI_MYSQL_HOST") or os.environ.get("FIM_SQL_MYSQL_HOST", "127.0.0.1")
    port = os.environ.get("FIM_CI_MYSQL_PORT") or os.environ.get("FIM_SQL_MYSQL_PORT", "3306")
    try:
        cmd, env = _mysql_command("")
    except RuntimeError as exc:
        return name, "", str(exc)
    if not cmd:
        return name, "", "mysql client unavailable"
    user, password, ephemeral = _mysql_admin_identity(cmd, env)
    sql = f"CREATE DATABASE `{name}` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;\n"
    temp_user = None
    if ephemeral:
        temp_user = f"ci_{name[-24:]}"
        password = hashlib.sha256(f"{name}:{time.time_ns()}".encode()).hexdigest()[:24]
        sql += (
            f"CREATE USER '{temp_user}'@'127.0.0.1' IDENTIFIED BY '{password}';\n"
            f"CREATE USER '{temp_user}'@'localhost' IDENTIFIED BY '{password}';\n"
            f"GRANT ALL PRIVILEGES ON `{name}`.* TO '{temp_user}'@'127.0.0.1';\n"
            f"GRANT ALL PRIVILEGES ON `{name}`.* TO '{temp_user}'@'localhost';\n"
            "FLUSH PRIVILEGES;\n"
        )
        user = temp_user
    proc = _run_mysql(cmd, env, sql)
    if proc.returncode != 0:
        if temp_user:
            _cleanup_temp_mysql(cmd, env, name, temp_user)
        return name, "", f"create database failed: {(proc.stderr or proc.stdout).strip()[:300]}"
    _TEMP_DBS[name] = (cmd, env, temp_user)
    dsn = (
        f"{user}:{password}@tcp({host}:{port})/{name}"
        "?charset=utf8mb4&parseTime=True&loc=Local"
    )
    return name, dsn, ""


def _cleanup_temp_mysql(cmd: list[str], env: dict[str, str] | None, name: str, temp_user: str | None) -> None:
    sql = f"DROP DATABASE IF EXISTS `{name}`;\n"
    if temp_user:
        sql += (
            f"DROP USER IF EXISTS '{temp_user}'@'127.0.0.1';\n"
            f"DROP USER IF EXISTS '{temp_user}'@'localhost';\n"
            "FLUSH PRIVILEGES;\n"
        )
    _run_mysql(cmd, env, sql)


def drop_temp_mysql_db(report: Report, name: str | None) -> None:
    """Drop the temporary integration database (and ephemeral user) created for tests."""
    if not name:
        return
    entry = _TEMP_DBS.pop(name, None)
    if entry is None:
        return
    cmd, env, temp_user = entry
    proc = _run_mysql(cmd, env, f"DROP DATABASE IF EXISTS `{name}`;\n")
    if proc.returncode != 0:
        report.fail(
            f"failed to drop temporary integration database {name}: "
            + (proc.stderr or proc.stdout).strip()[:200]
        )
    if temp_user:
        _cleanup_temp_mysql(cmd, env, name, temp_user)

def check_memory(report: Report, policy: dict) -> None:
    mem = policy["memory"]
    c_exts = {ext.lower() for ext in mem["c_extensions"]}
    c_files = [p for p in iter_files(c_exts)]
    cgo_re = re.compile(mem["cgo_pattern"])
    cgo_files = []
    for path in iter_files({".go"}):
        if cgo_re.search(path.read_text(encoding="utf-8", errors="replace")):
            cgo_files.append(path)
    if not c_files and not cgo_files:
        testing_doc = (ROOT / "docs" / "testing.md").read_text(
            encoding="utf-8", errors="replace"
        )
        if "-race" not in testing_doc:
            report.fail("Go race detector (-race) missing from docs/testing.md")
        else:
            report.info(
                "memory: no C/C++/cgo sources; ASan/UBSan/TSan jobs not required; "
                "Go race detector configured"
            )
        return
    workflow_path = ROOT / ".github" / "workflows" / "ci.yml"
    workflow = (
        workflow_path.read_text(encoding="utf-8", errors="replace")
        if workflow_path.is_file()
        else ""
    )
    missing = [
        flag for flag in mem["sanitizer_flags"] if flag not in workflow
    ]
    if missing:
        report.fail(
            "C/C++/cgo sources detected ("
            + ", ".join(
                [p.relative_to(ROOT).as_posix() for p in c_files + cgo_files]
            )
            + ") but CI is missing sanitizer jobs: "
            + ", ".join(missing)
        )
    else:
        report.info("C/C++/cgo sanitizer CI jobs present (ASan/UBSan/TSan)")


def install_hooks() -> int:
    proc = git("config", "core.hooksPath", ".githooks")
    if proc.returncode != 0:
        print(proc.stderr.strip(), file=sys.stderr)
        return proc.returncode
    print("installed local git hooks: core.hooksPath=.githooks")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "command",
        nargs="?",
        default="all",
        choices=[
            "all",
            "docs",
            "sync",
            "sql",
            "tests",
            "budget",
            "governance",
            "quality",
            "web",
            "memory",
            "precommit",
            "install-hooks",
        ],
    )
    parser.add_argument("--base", help="git base ref (default: origin/main or event)")
    args = parser.parse_args()

    if args.command == "install-hooks":
        return install_hooks()

    policy = load_policy()
    report = Report()
    base = resolve_base(args.base)
    ctx = pr_context()

    if args.command == "precommit":
        run_sync(report)
        check_docs(report, policy)
        check_python_syntax(report)
        check_web_typecheck_precommit(report)
    elif args.command == "all":
        run_sync(report)
        check_docs(report, policy)
        check_python_syntax(report)
        check_tests(report, policy, base, ctx)
        check_budget(report, policy, base, ctx)
        check_governance(report, policy, base, ctx)
        check_quality(report, policy)
        check_sql_baseline(report)
        check_web(report, policy)
        check_memory(report, policy)
    elif args.command == "docs":
        check_docs(report, policy)
    elif args.command == "sync":
        run_sync(report)
    elif args.command == "sql":
        check_sql_baseline(report)
    elif args.command == "tests":
        check_tests(report, policy, base, ctx)
    elif args.command == "budget":
        check_budget(report, policy, base, ctx)
    elif args.command == "governance":
        check_governance(report, policy, base, ctx)
    elif args.command == "quality":
        check_quality(report, policy)
    elif args.command == "web":
        check_web(report, policy)
    elif args.command == "memory":
        check_memory(report, policy)

    if report.failures:
        print(f"\nCI gate failed with {len(report.failures)} issue(s).")
        for message, reason, fix in report.failure_hints:
            print(f"- {message}\n  原因: {reason}\n  修复: {fix}")
        return 1
    print("\nCI gate passed.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
