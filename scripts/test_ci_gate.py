import unittest

import ci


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

    def test_policy_loosening_flags_self_approval_enable(self):
        old = {"ci": {"allow_self_approval": False}}
        new = {"ci": {"allow_self_approval": True}}
        problems = ci.policy_loosenings(old, new)
        self.assertIn("ci.allow_self_approval enabled: false -> true", problems)
        self.assertEqual([], ci.policy_loosenings(new, new))


if __name__ == "__main__":
    unittest.main()