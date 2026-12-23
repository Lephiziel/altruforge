"""Exercise engineering task selection without network or model access."""

import contextlib
import io
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from scripts import plan


class PlanTest(unittest.TestCase):
    def setUp(self):
        self.queue = {
            "AF-01": dict(phase=1, needs=[], issue=1, accepted=None),
            "AF-02": dict(phase=2, needs=["AF-01"], issue=2, accepted=None),
        }
        self.cards = {key: "# " + key + " Example" for key in self.queue}

    def run_cli(self, *args):
        out, err = io.StringIO(), io.StringIO()
        with patch.object(plan, "load_plan", return_value=(self.queue, self.cards)):
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                code = plan.main(args)
        return code, out.getvalue(), err.getvalue()

    def test_committed_plan(self):
        queue, cards = plan.load_plan()
        index = (plan.PLAN / "README.md").read_text(encoding="utf-8")
        for key, task in queue.items():
            row = next(line for line in index.splitlines() if f"]({key}.md)" in line)
            self.assertIn(cards[key].splitlines()[0][len(key) + 3:], row)
            self.assertIn(" | " + (", ".join(task["needs"]) or "None") + " | ", row)
            if task["issue"]:
                self.assertIn(f"/issues/{task['issue']})", row)

    def test_ready_then_accepted(self):
        _, ready, _ = self.run_cli("ready")
        self.assertIn("AF-01", ready)
        self.assertNotIn("AF-02", ready)
        code, out, error = self.run_cli("brief", "af-02")
        self.assertEqual((code, out), (3, ""))
        self.assertIn("AF-01", error)
        self.queue["AF-01"]["accepted"] = plan.REPO + "/pull/200"
        plan.validate(self.queue)
        self.assertEqual(self.run_cli("brief", "AF-01")[0], 3)
        code, brief, _ = self.run_cli("brief", "AF-02")
        self.assertEqual(code, 0)
        self.assertIn("/pull/200", brief)
        self.assertIn("/issues/2", brief)

    def test_invalid_graphs(self):
        for fields in (dict(needs=["AF-00"]), dict(needs=["AF-01", "AF-01"]),
                       dict(issue=1), dict(phase=7), dict(accepted=True),
                       dict(accepted=plan.REPO + "/pull/3"), dict(extra=True)):
            with self.subTest(fields=fields), self.assertRaises(ValueError):
                plan.validate({**self.queue, "AF-02": {**self.queue["AF-02"], **fields}})
        self.queue["AF-01"]["needs"] = ["AF-02"]
        with self.assertRaisesRegex(ValueError, "later phase"):
            plan.validate(self.queue)
        self.queue["AF-02"]["phase"] = 1
        with self.assertRaisesRegex(ValueError, "cycle"):
            plan.validate(self.queue)

    def test_platform_brief_requires_pilot_decision(self):
        self.queue["AF-01"]["phase"] = 4
        self.queue["AF-02"]["phase"] = 4
        plan.validate(self.queue)
        code, brief, _ = self.run_cli("brief", "AF-01")
        self.assertEqual(code, 0)
        self.assertIn("/issues/82", brief)
        self.assertIn("before starting", brief)

    def test_duplicate_keys_and_missing_cards(self):
        with self.assertRaises(ValueError):
            json.loads('{"AF-01": {}, "AF-01": {}}', object_pairs_hook=plan.unique_pairs)
        with tempfile.TemporaryDirectory() as root:
            folder = Path(root)
            (folder / "queue.json").write_text(json.dumps(self.queue), encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "task files"):
                plan.load_plan(folder)


if __name__ == "__main__":
    unittest.main()
