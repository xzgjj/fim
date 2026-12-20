import contextlib
import io
import re
import unittest

import ci


class SqlBaselineValidationTests(unittest.TestCase):
    def test_render_redirects_schemas_without_touching_business_names(self):
        prefix = "fim_verify_ci_test_"
        scripts = ci.render_sql_baseline(prefix)
        self.assertEqual(
            [name for name, _ in scripts],
            list(ci.SQL_BASELINE_FILES),
        )
        joined = "\n".join(sql for _, sql in scripts)
        self.assertNotIn("USE fim_auth;", joined)
        self.assertIn(f"USE {prefix}auth;", joined)
        self.assertIn("CREATE TABLE IF NOT EXISTS", joined)

    def test_outbox_next_retry_at_is_nullable_in_baselines_and_migration(self):
        pattern = re.compile(r"next_retry_at\s+DATETIME\(3\)\s+NULL\s+DEFAULT\s+NULL")
        for name in (
            "10_auth.sql",
            "20_user.sql",
            "30_conversation.sql",
            "40_group.sql",
            "50_file.sql",
        ):
            text = (ci.ROOT / "deploy" / "sql" / name).read_text(encoding="utf-8")
            self.assertRegex(text, pattern, name)
        migration = (
            ci.ROOT / "deploy" / "sql" / "migrations" / "005_outbox_next_retry_nullable.sql"
        ).read_text(encoding="utf-8")
        self.assertIn("MODIFY next_retry_at DATETIME(3) NULL DEFAULT NULL", migration)

    def test_message_archive_plan_exists_in_baseline_and_migration(self):
        baseline = (ci.ROOT / "deploy" / "sql" / "30_conversation.sql").read_text(encoding="utf-8")
        migration = (
            ci.ROOT / "deploy" / "sql" / "migrations" / "006_message_archive.sql"
        ).read_text(encoding="utf-8")
        for text in (baseline, migration):
            for needle in (
                "CREATE TABLE IF NOT EXISTS message_archive",
                "file_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS",
                "poster_ref_id BIGINT UNSIGNED GENERATED ALWAYS AS",
                "UNIQUE KEY uk_archive_conv_seq (conversation_id, seq)",
                "archived_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)",
            ):
                self.assertIn(needle, text)
        self.assertIn("归档触发与执行方案", migration)

    def test_user_favorite_exists_in_baseline_and_migration(self):
        baseline = (ci.ROOT / "deploy" / "sql" / "30_conversation.sql").read_text(encoding="utf-8")
        migration = (
            ci.ROOT / "deploy" / "sql" / "migrations" / "007_user_favorite.sql"
        ).read_text(encoding="utf-8")
        for text in (baseline, migration):
            for needle in (
                "CREATE TABLE IF NOT EXISTS user_favorite",
                "UNIQUE KEY uk_user_message (user_id, message_id)",
                "KEY idx_user_created (user_id, created_at)",
                "content JSON NOT NULL",
            ):
                self.assertIn(needle, text)
        self.assertIn("USE fim_conversation;", migration)

    def test_message_edit_exists_in_migration_and_setup_applies_migrations(self):
        migration = (
            ci.ROOT / "deploy" / "sql" / "migrations" / "008_message_edit.sql"
        ).read_text(encoding="utf-8")
        self.assertIn("ALTER TABLE message ADD COLUMN edited_at DATETIME(3)", migration)
        self.assertIn("ALTER TABLE message_archive ADD COLUMN edited_at DATETIME(3)", migration)
        setup = (ci.ROOT / "deploy" / "wsl" / "setup.sh").read_text(encoding="utf-8")
        self.assertIn('for file in "${REPO_ROOT}"/deploy/sql/migrations/*.sql; do', setup)
        migrate = (ci.ROOT / "deploy" / "wsl" / "migrate.sh").read_text(encoding="utf-8")
        self.assertIn('files=("${REPO_ROOT}"/deploy/sql/migrations/*.sql)', migrate)

    def test_search_indexes_exist_in_baselines_and_migration(self):
        migration = (
            ci.ROOT / "deploy" / "sql" / "migrations" / "011_search_indexes.sql"
        ).read_text(encoding="utf-8")
        for needle in (
            "CREATE TABLE IF NOT EXISTS _fim_ft_stopwords",
            "SET SESSION innodb_ft_user_stopword_table = 'fim_conversation/_fim_ft_stopwords'",
            "ADD FULLTEXT KEY ft_file_name (file_name) WITH PARSER ngram",
            "ADD FULLTEXT KEY ft_account_nickname (account, nickname) WITH PARSER ngram",
            "ADD FULLTEXT KEY ft_name_no (name, group_no) WITH PARSER ngram",
            "ADD FULLTEXT KEY ft_event_type (event_type) WITH PARSER ngram",
        ):
            self.assertIn(needle, migration)
        baselines = {
            "30_conversation.sql": (
                "file_name VARCHAR(255) GENERATED ALWAYS AS",
                "FULLTEXT KEY ft_file_name (file_name) WITH PARSER ngram",
            ),
            "20_user.sql": ("FULLTEXT KEY ft_account_nickname (account, nickname) WITH PARSER ngram",),
            "40_group.sql": ("FULLTEXT KEY ft_name_no (name, group_no) WITH PARSER ngram",),
            "60_log_system.sql": ("FULLTEXT KEY ft_event_type (event_type) WITH PARSER ngram",),
        }
        for name, needles in baselines.items():
            text = (ci.ROOT / "deploy" / "sql" / name).read_text(encoding="utf-8")
            self.assertIn("CREATE TABLE IF NOT EXISTS _fim_ft_stopwords", text, name)
            self.assertIn("SET SESSION innodb_ft_user_stopword_table", text, name)
            for needle in needles:
                self.assertIn(needle, text, name)

    def test_expected_tables_follow_use_statements(self):
        scripts = [
            ("a.sql", "USE fim_verify_auth;\nCREATE TABLE IF NOT EXISTS t1 (id INT);"),
            ("b.sql", "USE fim_verify_user;\nCREATE TABLE IF NOT EXISTS `user` (id INT);\nCREATE TABLE t2 (id INT);"),
        ]
        self.assertEqual(
            ci.expected_baseline_tables(scripts),
            ["fim_verify_auth.t1", "fim_verify_user.t2", "fim_verify_user.user"],
        )


class DeployLeastPrivilegeTests(unittest.TestCase):
    def test_db_accounts_grants_are_per_service_and_drop_legacy_users(self):
        text = (ci.ROOT / "deploy" / "wsl" / "db_accounts.sh").read_text(encoding="utf-8")
        self.assertIn(
            "SELECT, INSERT, UPDATE, DELETE ON fim_${svc}.* TO 'fim_${svc}'", text
        )
        self.assertIn("accounts=(auth user conversation group file log system)", text)
        self.assertNotIn("GRANT ALL PRIVILEGES ON fim_auth.* TO 'fim_auth'", text)
        self.assertIn("DROP USER IF EXISTS 'fim_test'@'%'", text)
        self.assertIn("DROP USER IF EXISTS 'fim'@'127.0.0.1'", text)
        self.assertIn("DROP USER IF EXISTS 'root'@'127.0.0.1'", text)
        self.assertIn("'fim_migrator'", text)


class TrackedDocsTests(unittest.TestCase):
    def test_docs_gate_uses_versioned_markdown_only(self):
        files = ci.tracked_doc_files()
        self.assertIn((ci.ROOT / "docs" / "testing.md").resolve(), {p.resolve() for p in files})
        self.assertTrue(all(p.suffix.lower() in {".md", ".markdown"} for p in files))
        # Local ignored review attachments living under docs/ must not enter CI budgets.
        tracked = {
            p.resolve()
            for p in files
        }
        self.assertFalse(any("数据库审查" in str(p) for p in tracked))


class SelfApprovalTests(unittest.TestCase):
    def setUp(self):
        self.sha = "a" * 40
        self.policy = {
            "designated_approver": "xzgjj",
            "ci": {"allow_self_approval": True},
        }
        self.ctx = {
            "is_pr": True,
            "author": "xzgjj",
            "head_sha": self.sha,
            "approvals": set(),
            "comments": [{"author": "xzgjj", "body": f"/ci approve {self.sha}"}],
        }

    def test_comment_requires_exact_commit_bound_line(self):
        self.assertTrue(ci.is_self_approval_comment(f"/ci approve {self.sha}", self.sha))
        self.assertTrue(
            ci.is_self_approval_comment(f"note\n  /ci approve {self.sha}  \n", self.sha)
        )
        self.assertFalse(ci.is_self_approval_comment(f"/ci approve {self.sha[:-1]}", self.sha))
        self.assertFalse(ci.is_self_approval_comment(f"x /ci approve {self.sha}", self.sha))
        self.assertFalse(ci.is_self_approval_comment(f"/ci approve {self.sha} extra", self.sha))
        self.assertFalse(ci.is_self_approval_comment("", self.sha))

    def test_self_approval_only_for_solo_author_with_exact_head(self):
        self.assertTrue(ci.has_human_approval(self.ctx, self.policy))
        other_author = dict(self.ctx, author="someone-else")
        self.assertFalse(ci.has_human_approval(other_author, self.policy))
        wrong_commenter = dict(
            self.ctx,
            comments=[{"author": "someone-else", "body": f"/ci approve {self.sha}"}],
        )
        self.assertFalse(ci.has_human_approval(wrong_commenter, self.policy))
        stale_head = dict(self.ctx, head_sha="b" * 40)
        self.assertFalse(ci.has_human_approval(stale_head, self.policy))
        disabled = dict(self.policy, ci={"allow_self_approval": False})
        self.assertFalse(ci.has_human_approval(self.ctx, disabled))
        non_pr = dict(self.ctx, is_pr=False)
        self.assertFalse(ci.has_human_approval(non_pr, self.policy))

    def test_non_author_review_remains_supported(self):
        policy = {
            "designated_approver": "reviewer",
            "ci": {"allow_self_approval": True},
        }
        ctx = {
            "is_pr": True,
            "author": "contributor",
            "head_sha": self.sha,
            "approvals": {"reviewer"},
            "comments": [],
        }
        self.assertTrue(ci.has_human_approval(ctx, policy))
        ctx["approvals"] = set()
        self.assertFalse(ci.has_human_approval(ctx, policy))

    def test_author_cannot_use_regular_review_as_self_approval(self):
        ctx = dict(self.ctx, approvals={"xzgjj"}, comments=[])
        self.assertFalse(ci.has_human_approval(ctx, self.policy))

    def test_override_accepts_labeled_self_approval_without_failure(self):
        policy = {"designated_approver": "xzgjj", "ci": {"allow_self_approval": True}}
        ctx = dict(self.ctx, labels={"ci:override-test-change"})
        report = ci.Report()
        ci.require_override(
            report, ctx, policy, "ci:override-test-change", "1 violation"
        )
        self.assertEqual([], report.failures)
        self.assertTrue(any("override accepted" in note for note in report.notes))

        missing_label = ci.Report()
        ci.require_override(
            missing_label,
            dict(ctx, labels=set()),
            policy,
            "ci:override-test-change",
            "1 violation",
        )
        self.assertEqual(1, len(missing_label.failures))

        missing_approval = ci.Report()
        ci.require_override(
            missing_approval,
            dict(ctx, comments=[]),
            policy,
            "ci:override-test-change",
            "1 violation",
        )
        self.assertEqual(1, len(missing_approval.failures))

    def test_override_defers_pr_only_approvals_in_local_non_pr_runs(self):
        policy = {"designated_approver": "xzgjj", "ci": {"allow_self_approval": True}}
        for label in (
            "ci:override-test-change",
            "ci:override-diff-budget",
            "ci:override-scope",
        ):
            report = ci.Report()
            with contextlib.redirect_stdout(io.StringIO()) as buffer:
                ci.require_override(
                    report,
                    dict(self.ctx, is_pr=False),
                    policy,
                    label,
                    "violation",
                )
            self.assertEqual([], report.failures, label)
            self.assertTrue(
                any("PR CI enforces" in note for note in report.notes), label
            )
            self.assertIn("PR CI enforces", buffer.getvalue())

    def test_override_stays_strict_inside_pr_context(self):
        policy = {"designated_approver": "xzgjj", "ci": {"allow_self_approval": True}}
        ctx = dict(self.ctx, labels=set(), approvals=set(), comments=[])
        report = ci.Report()
        with contextlib.redirect_stdout(io.StringIO()):
            ci.require_override(
                report, ctx, policy, "ci:override-test-change", "1 violation"
            )
        self.assertEqual(1, len(report.failures))
        self.assertIn("ci:override-test-change", report.failures[0])

    def test_policy_loosening_flags_self_approval_enable(self):
        old = {"ci": {"allow_self_approval": False}}
        new = {"ci": {"allow_self_approval": True}}
        problems = ci.policy_loosenings(old, new)
        self.assertIn("ci.allow_self_approval enabled: false -> true", problems)
        self.assertEqual([], ci.policy_loosenings(new, new))

    def test_parse_name_status_keeps_old_and_new_for_modified_files(self):
        text = (
            "M\tpath/mod.go\n"
            "A\tpath/new.go\n"
            "D\tpath/old.go\n"
            "R100\tpath/before.go\tpath/after.go\n"
        )
        self.assertEqual(
            [
                ("M", "path/mod.go", "path/mod.go"),
                ("A", None, "path/new.go"),
                ("D", "path/old.go", None),
                ("R100", "path/before.go", "path/after.go"),
            ],
            ci.parse_name_status(text),
        )

    def test_modified_test_file_reports_no_false_deletion_regression(self):
        entries = ci.parse_name_status("M\ttest/unit/gateway/ratelimit_test.go\n")
        status, old, new = entries[0]
        self.assertEqual(("M", old, new), entries[0])
        self.assertEqual(old, new)
        self.assertFalse(status == "A" or new is None)


class ReportDiagnosticsTests(unittest.TestCase):
    def test_lint_timeout_reports_reason_and_fix(self):
        report = ci.Report()
        buffer = io.StringIO()
        with contextlib.redirect_stdout(buffer):
            report.fail(
                "golangci-lint failed: context loading failed: context deadline exceeded"
            )
        output = buffer.getvalue()
        self.assertIn("原因:", output)
        self.assertIn("修复:", output)
        self.assertIn("--timeout 5m", output)
        self.assertIn("--no-verify", output)

    def test_complexity_and_unknown_failures_are_actionable(self):
        reason, fix = ci.diagnose_failure(
            "cyclomatic complexity 18 > 15 in pkg/x/y.go:Run"
        )
        self.assertIn("复杂度", reason)
        self.assertIn("拆分", fix)

        reason, fix = ci.diagnose_failure("some unexpected broken invariant")
        self.assertIn("检查未通过", reason)
        self.assertIn("git push --no-verify", fix)

    def test_failure_summary_keeps_hints(self):
        report = ci.Report()
        with contextlib.redirect_stdout(io.StringIO()) as buffer:
            report.fail("testing strategy counts are stale")
        self.assertEqual(1, len(report.failure_hints))
        message, reason, fix = report.failure_hints[0]
        self.assertIn("testing strategy", message)
        self.assertIn("gen_testing.py", fix)

    def test_governance_failures_name_the_label_and_approval_path(self):
        reason, fix = ci.diagnose_failure(
            "1 test protection violation(s) detected: protected regression test "
            "changed or removed: test/regression/x_test.go (M); requires PR label "
            "ci:override-test-change plus an APPROVED review"
        )
        self.assertIn("受保护回归测试", reason)
        self.assertIn("ci:override-test-change", fix)
        self.assertIn("/ci approve", fix)

        reason, fix = ci.diagnose_failure(
            "diff touches 388 files > 25; requires PR label ci:override-diff-budget plus approval"
        )
        self.assertIn("budgets", reason)
        self.assertIn("ci:override-diff-budget", fix)

        reason, fix = ci.diagnose_failure(
            "CI rule files changed (scripts/ci.py); requires an APPROVED review"
        )
        self.assertIn("指定批准人", fix)


if __name__ == "__main__":
    unittest.main()
