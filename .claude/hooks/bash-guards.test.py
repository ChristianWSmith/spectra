#!/usr/bin/env python3
"""Tests for bash-guards.py (stdlib unittest): run the PreToolUse hook as a
subprocess against an empty scratch repo and check its exit code.

    python3 .claude/hooks/bash-guards.test.py
"""
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

HOOK = Path(__file__).resolve().parent / "bash-guards.py"
DETACHED = "Detached shell launches are blocked."


def run_pre(command, root, **extra):
    """Run the PreToolUse hook on a Bash command; return (exit code, stderr)."""
    event = {"hook_event_name": "PreToolUse", "tool_name": "Bash",
             "tool_input": dict({"command": command}, **extra), "cwd": str(root)}
    env = dict(os.environ, CLAUDE_PROJECT_DIR=str(root))
    r = subprocess.run([sys.executable, str(HOOK)], input=json.dumps(event),
                       capture_output=True, text=True, env=env, timeout=30)
    return r.returncode, r.stderr


class DetachedGuard(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls._tmp = tempfile.TemporaryDirectory()
        cls.root = Path(cls._tmp.name)

    @classmethod
    def tearDownClass(cls):
        cls._tmp.cleanup()

    def assertDenied(self, command):
        code, err = run_pre(command, self.root)
        self.assertEqual(code, 2, f"expected deny for {command!r}, got exit {code}")
        self.assertIn(DETACHED, err)
        self.assertIn("run_in_background", err)

    def assertAllowed(self, command, **extra):
        code, err = run_pre(command, self.root, **extra)
        self.assertEqual(code, 0, f"expected allow for {command!r}: {err}")

    def test_paren_group_background_denied(self):
        self.assertDenied("( sleep 600; ./run-suite.sh ) &")
        self.assertDenied("(sleep 600; ./run-suite.sh)&")

    def test_nohup_setsid_disown_denied(self):
        self.assertDenied("nohup ./run-suite.sh > out.log 2>&1")
        self.assertDenied("setsid ./run-suite.sh")
        self.assertDenied("make test && disown %1")

    def test_trailing_background_denied(self):
        self.assertDenied("./run-suite.sh &")
        self.assertDenied("./run-suite.sh > out.log 2>&1 &")
        self.assertDenied("./run-suite.sh &   ")
        self.assertDenied("sleep 9 & echo started")

    def test_normal_commands_allowed(self):
        self.assertAllowed("go test ./...")
        self.assertAllowed("make build && make test")
        self.assertAllowed("make build || echo failed")
        self.assertAllowed("cat file | grep x")
        self.assertAllowed("go test ./... 2>&1 | tail -20")
        self.assertAllowed("go test ./... >&2")
        self.assertAllowed("go test ./... &> out.log")
        self.assertAllowed("cat <&3")
        self.assertAllowed("git status")
        self.assertAllowed('echo "R&D notes"')
        self.assertAllowed("echo 'a & b'")

    def test_run_in_background_is_not_a_command_string(self):
        # The sanctioned route: the Bash tool's own flag, command unchanged.
        self.assertAllowed("./run-suite.sh", run_in_background=True)

    def test_existing_guards_unchanged(self):
        code, err = run_pre("git add BOARD.json", self.root)
        self.assertEqual(code, 2)
        self.assertIn("stay untracked", err)
        code, _ = run_pre("git status", self.root)
        self.assertEqual(code, 0)


class WorktreeRemoveLiveProcess(unittest.TestCase):
    """`git worktree remove` is refused while a live process has its cwd inside
    the worktree; the refusal names the PID and command line."""

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name)
        self.wt = self.root / "wt-under-test"
        self.wt.mkdir()
        self.proc = None

    def tearDown(self):
        if self.proc is not None:
            self.proc.kill()
            self.proc.wait()
        self._tmp.cleanup()

    def remove_cmd(self):
        return f"git worktree remove {self.wt}"

    def test_worktree_with_live_process_inside_is_refused(self):
        self.proc = subprocess.Popen(["sleep", "300"], cwd=str(self.wt))
        time.sleep(0.05)
        code, err = run_pre(self.remove_cmd(), self.root)
        self.assertEqual(code, 2, err)
        self.assertIn("still has a live process inside it", err)
        self.assertIn("pid %d (sleep 300)" % self.proc.pid, err)

    def test_worktree_with_no_process_inside_is_allowed(self):
        self.proc = subprocess.Popen(["sleep", "300"], cwd=str(self.root))
        time.sleep(0.05)
        code, err = run_pre(self.remove_cmd(), self.root)
        self.assertEqual(code, 0, err)

    def test_fake_entries_match_only_inside_the_worktree(self):
        sys.path.insert(0, str(HOOK.parent))
        try:
            import procscan
        finally:
            sys.path.pop(0)
        procs = [(7, str(self.wt), "node server.js"), (8, str(self.root), "bash")]
        hits = procscan.inside(str(self.wt), procs, skip=())
        self.assertEqual(hits, [(7, "node server.js")])


if __name__ == "__main__":
    unittest.main()
