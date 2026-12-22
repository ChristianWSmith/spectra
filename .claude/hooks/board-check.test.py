#!/usr/bin/env python3
"""Tests for board-check.py (stdlib unittest): run the hook as a subprocess
against a scratch git repo holding a BOARD.json.

    python3 .claude/hooks/board-check.test.py
"""
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import procscan  # noqa: E402

HOOK = HERE / "board-check.py"
BOARD_SCRIPT = Path(__file__).resolve().parents[2] / "scripts" / "board"


def reconcile_at(root, *ids):
    """Run `scripts/board reconcile <ids>` on the scratch board under root."""
    env = dict(os.environ, SPECTRA_BOARD=str(root / "BOARD.json"))
    return subprocess.run([sys.executable, str(BOARD_SCRIPT), "reconcile", *ids],
                          capture_output=True, text=True, env=env, timeout=30)


def run_hook_at(root, items, reconciled=True):
    """Write BOARD.json into an existing repo root and run the Stop hook there.

    By default the lead has reconciled every running item as live (the state
    after a correct turn end); reconciled=False leaves no reconcile record."""
    (root / "BOARD.json").write_text(json.dumps(items), encoding="utf-8")
    if reconciled:
        r = reconcile_at(root, *[i["id"] for i in items if i.get("status") == "running"])
        if r.returncode != 0:
            raise AssertionError(f"reconcile exited {r.returncode}: {r.stderr}")
    event = {"cwd": str(root), "stop_hook_active": False}
    env = dict(os.environ, CLAUDE_PROJECT_DIR=str(root))
    r = subprocess.run([sys.executable, str(HOOK)], input=json.dumps(event),
                       capture_output=True, text=True, env=env, timeout=30)
    if r.returncode != 0:
        raise AssertionError(f"hook exited {r.returncode}: {r.stderr}")
    out = r.stdout.strip()
    return json.loads(out) if out else None


STUB_NOTIFIER = """#!/bin/sh
# Test stub for scripts/notify-owner: records its arguments, never sends.
printf '%s\\n' "$*" >> "$(dirname "$0")/../notify.log"
exit ${STUB_EXIT:-0}
"""


def install_stub_notifier(root, exit_code=0):
    """Give the scratch repo a notify-owner that logs instead of sending."""
    (root / "scripts").mkdir(exist_ok=True)
    stub = root / "scripts" / "notify-owner"
    stub.write_text(STUB_NOTIFIER, encoding="utf-8")
    stub.chmod(0o755)
    return exit_code


def run_hook(items, worktree_dirs=()):
    """Run the Stop hook on a scratch repo; return the decision dict or None."""
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        subprocess.run(["git", "init", "-q", str(root)], check=True)
        install_stub_notifier(root)
        return run_hook_at(root, items)


def git(cwd, *args):
    subprocess.run(["git", "-C", str(cwd), "-c", "user.name=t",
                    "-c", "user.email=t@example.com", *args],
                   check=True, capture_output=True, text=True)


class OrphanRunningItem(unittest.TestCase):
    def test_running_with_no_agent_and_no_worktree_blocks(self):
        decision = run_hook([{"id": "work-orphan", "title": "t", "status": "running",
                              "stage": "integrate", "blocked_by": []}])
        self.assertIsNotNone(decision)
        self.assertEqual(decision["decision"], "block")
        reason = decision["reason"]
        self.assertIn("Orphaned running item(s): work-orphan.", reason)
        self.assertIn("Re-link it (set agent=<id>)", reason)
        self.assertIn("scripts/board returned <id>", reason)
        self.assertIn("scripts/board done <id>", reason)
        self.assertIn("scripts/board set <id> status=queued", reason)
        self.assertTrue(reason.endswith("Update BOARD.json before ending the turn."))

    def test_empty_agent_and_empty_worktree_count_as_absent(self):
        decision = run_hook([{"id": "work-empty", "title": "t", "status": "running",
                              "stage": "implement", "blocked_by": [],
                              "agent": "", "worktree": ""}])
        self.assertIsNotNone(decision)
        self.assertIn("Orphaned running item(s): work-empty.", decision["reason"])

    def test_orphans_are_listed_together_and_live_items_are_not(self):
        decision = run_hook([
            {"id": "a", "title": "t", "status": "running", "stage": "implement", "blocked_by": []},
            {"id": "b", "title": "t", "status": "running", "stage": "implement", "blocked_by": []},
            {"id": "c", "title": "t", "status": "running", "stage": "implement", "blocked_by": [],
             "agent": "af35a6687ef460e59"},
        ])
        self.assertIsNotNone(decision)
        self.assertIn("Orphaned running item(s): a, b.", decision["reason"])
        self.assertNotIn(" c", decision["reason"].split("Orphaned")[1].split(".")[0])

    def test_running_with_agent_id_is_not_an_orphan(self):
        # Agent in flight, no worktree: nothing here to refuse on.
        self.assertIsNone(run_hook([{"id": "a", "title": "t", "status": "running",
                                     "stage": "research", "blocked_by": [],
                                     "agent": "a5d4516dbbaab7b15"}]))

    def test_running_with_live_worktree_but_no_agent_is_an_orphan(self):
        # A worktree alone is not a live owner: running needs an agent id.
        with tempfile.TemporaryDirectory() as wt:
            decision = run_hook([{"id": "a", "title": "t", "status": "running",
                                  "stage": "implement", "blocked_by": [],
                                  "worktree": wt}])
            self.assertIsNotNone(decision)
            self.assertIn("Orphaned running item(s): a.", decision["reason"])
            self.assertNotIn("Stalled", decision["reason"])

    def test_running_with_gone_worktree_gets_stale_message_not_orphan_message(self):
        decision = run_hook([{"id": "a", "title": "t", "status": "running",
                              "stage": "implement", "blocked_by": [], "agent": "agent-a",
                              "worktree": "/nonexistent/hook-audit-test"}])
        self.assertIsNotNone(decision)
        self.assertIn("a marked running but their worktree is gone.", decision["reason"])
        self.assertNotIn("Orphaned running item", decision["reason"])

    def test_queued_and_done_items_are_never_orphans(self):
        decision = run_hook([
            {"id": "q", "title": "t", "status": "queued", "stage": "implement",
             "blocked_by": ["owner: which way?"]},
            {"id": "d", "title": "t", "status": "done", "stage": "integrate", "blocked_by": []},
        ])
        self.assertNotIn("Orphaned running item", json.dumps(decision or {}))

    def test_stop_hook_active_passes_without_checking(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            subprocess.run(["git", "init", "-q", str(root)], check=True)
            (root / "BOARD.json").write_text(json.dumps([
                {"id": "a", "title": "t", "status": "running", "stage": "implement",
                 "blocked_by": []}]), encoding="utf-8")
            event = {"cwd": str(root), "stop_hook_active": True}
            env = dict(os.environ, CLAUDE_PROJECT_DIR=str(root))
            r = subprocess.run([sys.executable, str(HOOK)], input=json.dumps(event),
                               capture_output=True, text=True, env=env, timeout=30)
            self.assertEqual(r.returncode, 0)
            self.assertEqual(r.stdout.strip(), "")


class StallCheck(unittest.TestCase):
    AGENT = {"id": "a", "title": "t", "status": "running", "stage": "implement",
             "blocked_by": [], "agent": "agent-a"}

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name)
        subprocess.run(["git", "init", "-q", str(self.root)], check=True)
        install_stub_notifier(self.root)

    def tearDown(self):
        self._tmp.cleanup()

    def record(self):
        path = Path(subprocess.run(["git", "-C", str(self.root), "rev-parse",
                                    "--git-common-dir"], capture_output=True,
                                   text=True, check=True).stdout.strip())
        return json.loads((self.root / path / "board-reconcile.json").read_text(encoding="utf-8"))

    def test_running_item_not_in_the_record_blocks(self):
        decision = run_hook_at(self.root, [self.AGENT], reconciled=False)
        self.assertEqual(decision["decision"], "block")
        self.assertIn("Stalled running item(s): a. The harness does not report them live. "
                      "Reconcile against the live-agent list, then re-launch the work or send it "
                      "back with scripts/board set <id> status=running stage=implement, or mark "
                      "it queued with a blocker.", decision["reason"])

    def test_running_agent_with_worktree_not_in_the_record_blocks(self):
        with tempfile.TemporaryDirectory() as wt:
            item = dict(self.AGENT, worktree=wt)
            decision = run_hook_at(self.root, [item], reconciled=False)
            self.assertIn("Stalled running item(s): a.", decision["reason"])

    def test_running_worktree_without_agent_is_orphan_not_stall(self):
        with tempfile.TemporaryDirectory() as wt:
            item = dict(self.AGENT, agent="", worktree=wt)
            decision = run_hook_at(self.root, [item], reconciled=False)
            self.assertIn("Orphaned running item(s): a.", decision["reason"])
            self.assertNotIn("Stalled", decision["reason"])

    def test_running_item_in_the_record_passes(self):
        self.assertIn("Stalled", run_hook_at(self.root, [self.AGENT], reconciled=False)["reason"])
        self.assertEqual(reconcile_at(self.root, "a").returncode, 0)
        self.assertIsNone(run_hook_at(self.root, [self.AGENT], reconciled=False))

    def test_board_write_after_reconcile_makes_it_stalled_again(self):
        run_hook_at(self.root, [self.AGENT])
        self.assertIsNone(run_hook_at(self.root, [self.AGENT], reconciled=False))
        env = dict(os.environ, SPECTRA_BOARD=str(self.root / "BOARD.json"))
        r = subprocess.run([sys.executable, str(BOARD_SCRIPT), "set", "a", "note=edited"],
                           capture_output=True, text=True, env=env, timeout=30)
        self.assertEqual(r.returncode, 0, r.stderr)
        decision = run_hook_at(self.root, [dict(self.AGENT, note="edited")], reconciled=False)
        self.assertIn("Stalled running item(s): a.", decision["reason"])

    def test_hand_edit_after_reconcile_makes_it_stalled_again(self):
        run_hook_at(self.root, [self.AGENT])
        edited = [dict(self.AGENT, note="hand")]
        decision = run_hook_at(self.root, edited, reconciled=False)
        self.assertIn("Stalled running item(s): a.", decision["reason"])

    def test_reconcile_rejects_non_running_ids_and_keeps_the_old_record(self):
        run_hook_at(self.root, [self.AGENT])
        before = self.record()
        done = dict(self.AGENT, id="d", status="done", agent="")
        (self.root / "BOARD.json").write_text(json.dumps([self.AGENT, done]), encoding="utf-8")
        r = reconcile_at(self.root, "a", "d", "missing")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("not running items on the board: d, missing", r.stderr)
        self.assertEqual(self.record(), before)

    def test_empty_reconcile_leaves_every_running_item_stalled(self):
        run_hook_at(self.root, [self.AGENT])
        r = reconcile_at(self.root)
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.record()["live"], [])
        (self.root / "BOARD.json").write_text(json.dumps([self.AGENT]), encoding="utf-8")
        decision = run_hook_at(self.root, [self.AGENT], reconciled=False)
        self.assertIn("Stalled running item(s): a.", decision["reason"])

    def test_orphan_and_queued_items_are_not_stall_candidates(self):
        orphan = {"id": "o", "title": "t", "status": "running", "stage": "implement", "blocked_by": []}
        decision = run_hook_at(self.root, [orphan], reconciled=False)
        self.assertIn("Orphaned running item(s): o.", decision["reason"])
        self.assertNotIn("Stalled", decision["reason"])


class ReturnedItem(unittest.TestCase):
    def test_returned_item_blocks_with_integrate_instruction(self):
        decision = run_hook([{"id": "work-m-zones-cutover", "title": "t", "status": "returned",
                              "stage": "integrate", "blocked_by": []}])
        self.assertIsNotNone(decision)
        self.assertEqual(decision["decision"], "block")
        self.assertIn("Handed back but not integrated: work-m-zones-cutover.", decision["reason"])
        self.assertIn("scripts/board set <id> status=running stage=integrate", decision["reason"])
        self.assertTrue(decision["reason"].endswith("Update BOARD.json before ending the turn."))


class IntegrationNotMerged(unittest.TestCase):
    """A stage=integrate item whose worktree branch is not yet in main blocks."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        base = Path(self.tmp.name)
        self.root = base / "main"
        self.wt = base / "wt"
        self.root.mkdir()
        subprocess.run(["git", "init", "-q", "-b", "main", str(self.root)], check=True)
        git(self.root, "commit", "-q", "--allow-empty", "-m", "base")
        git(self.root, "worktree", "add", "-q", "-b", "feat", str(self.wt))
        git(self.wt, "commit", "-q", "--allow-empty", "-m", "work")

    def tearDown(self):
        self.tmp.cleanup()

    def item(self, **over):
        item = {"id": "w1", "title": "t", "status": "running", "stage": "integrate",
                "blocked_by": [], "worktree": str(self.wt)}
        item.update(over)
        return item

    def test_running_integrate_item_with_unmerged_branch_blocks(self):
        decision = run_hook_at(self.root, [self.item()])
        self.assertIsNotNone(decision)
        self.assertEqual(decision["decision"], "block")
        self.assertIn("Integration not merged: w1.", decision["reason"])
        self.assertIn("scripts/board set <id> status=running stage=implement", decision["reason"])

    def test_queued_integrate_item_with_unmerged_branch_blocks(self):
        decision = run_hook_at(self.root, [self.item(status="queued")])
        self.assertIsNotNone(decision)
        self.assertIn("Integration not merged: w1.", decision["reason"])

    def test_branch_merged_into_main_passes(self):
        git(self.root, "merge", "-q", "--ff-only", "feat")
        self.assertNotIn("decision", run_hook_at(self.root, [self.item(agent="int-1")]) or {})

    def test_live_integrator_with_unmerged_branch_does_not_block(self):
        # status=running with an agent set is a live integration mid-merge.
        self.assertNotIn("decision", run_hook_at(self.root, [self.item(agent="int-1")]) or {})

    def test_running_integrate_item_without_agent_still_blocks(self):
        decision = run_hook_at(self.root, [self.item(agent="")])
        self.assertIsNotNone(decision)
        self.assertIn("Integration not merged: w1.", decision["reason"])

    def test_queued_integrate_item_with_agent_still_blocks(self):
        decision = run_hook_at(self.root, [self.item(status="queued", agent="int-1")])
        self.assertIsNotNone(decision)
        self.assertIn("Integration not merged: w1.", decision["reason"])

    def test_returned_integrate_item_with_unmerged_branch_is_handback_not_integration(self):
        decision = run_hook_at(self.root, [self.item(status="returned")])
        self.assertIsNotNone(decision)
        self.assertIn("Handed back but not integrated: w1", decision["reason"])
        self.assertNotIn("Integration not merged", decision["reason"])

    def test_non_integrate_stage_is_not_checked(self):
        self.assertIsNone(run_hook_at(self.root, [self.item(stage="implement", agent="w-1")]))

    def test_gone_worktree_is_not_an_integration_problem(self):
        decision = run_hook_at(self.root, [self.item(worktree="/nonexistent/hook-audit-test")])
        self.assertIsNotNone(decision)
        self.assertIn("marked running but their worktree is gone", decision["reason"])
        self.assertNotIn("Integration not merged", decision["reason"])


class ShapeCheck(unittest.TestCase):
    def test_null_blocked_by_is_a_shape_error(self):
        decision = run_hook([{"id": "w1", "title": "t", "status": "queued", "stage": "implement",
                              "blocked_by": None}])
        self.assertIsNotNone(decision)
        self.assertIn("BOARD.json is invalid: w1: blocked_by must be a list of strings.", decision["reason"])


class OwnerRuling(unittest.TestCase):
    """An owner: blocker is pushed once per exact text; a failed push blocks."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        subprocess.run(["git", "init", "-q", str(self.root)], check=True)
        self.log = self.root / "notify.log"
        self.env = {k: v for k, v in os.environ.items() if k != "SPECTRA_NTFY_TOPIC"}

    def tearDown(self):
        self.tmp.cleanup()

    def stop(self, items, stub_exit=0):
        install_stub_notifier(self.root)
        (self.root / "BOARD.json").write_text(json.dumps(items), encoding="utf-8")
        reconcile_at(self.root, *[i["id"] for i in items if i["status"] == "running"])
        event = {"cwd": str(self.root), "stop_hook_active": False}
        env = dict(self.env, CLAUDE_PROJECT_DIR=str(self.root), STUB_EXIT=str(stub_exit))
        r = subprocess.run([sys.executable, str(HOOK)], input=json.dumps(event),
                           capture_output=True, text=True, env=env, timeout=30)
        self.assertEqual(r.returncode, 0, r.stderr)
        out = r.stdout.strip()
        return json.loads(out) if out else None

    def pushes(self):
        return self.log.read_text(encoding="utf-8").splitlines() if self.log.exists() else []

    def running(self, *blockers, status="running"):
        return {"id": "work-m-utility-cutover", "title": "t", "status": status,
                "stage": "implement", "agent": "a1", "blocked_by": list(blockers)}

    def test_owner_blocker_is_pushed_at_high_priority_with_the_question(self):
        self.assertIsNone(self.stop([self.running("owner: which way?")]))
        self.assertEqual(self.pushes(), ["-t Spectra: ruling needed -p high -m which way?"])

    def test_same_question_is_pushed_once_across_turns(self):
        items = [self.running("owner: which way?")]
        self.stop(items)
        self.stop(items)
        self.assertEqual(len(self.pushes()), 1)

    def test_a_new_question_is_pushed_again(self):
        self.stop([self.running("owner: which way?")])
        self.stop([self.running("owner: which way?", "owner: and why?")])
        self.assertEqual(len(self.pushes()), 2)
        self.assertIn("and why?", self.pushes()[1])

    def test_answered_question_is_pruned_and_asking_again_pushes_again(self):
        self.stop([self.running("owner: which way?")])
        self.stop([self.running()])  # ruling given: the blocker is gone
        mark = self.root / ".git" / "BOARD-OWNER-NOTIFIED.json"
        self.assertEqual(json.loads(mark.read_text(encoding="utf-8")), [])
        self.stop([self.running("owner: which way?")])
        self.assertEqual(len(self.pushes()), 2)

    def test_done_and_returned_items_are_not_pushed(self):
        self.stop([self.running("owner: which way?", status="done"),
                   {"id": "r", "title": "t", "status": "returned", "stage": "integrate",
                    "blocked_by": ["owner: x?"]}])
        self.assertEqual(self.pushes(), [])

    def test_failed_push_blocks_and_is_retried_next_turn(self):
        decision = self.stop([self.running("owner: which way?")], stub_exit=1)
        self.assertEqual(decision["decision"], "block")
        self.assertIn("Owner ruling not pushed to the phone: owner: which way?", decision["reason"])
        self.assertIsNone(self.stop([self.running("owner: which way?")]))
        self.assertEqual(len(self.pushes()), 2)

    def test_missing_notifier_blocks(self):
        (self.root / "BOARD.json").write_text(
            json.dumps([self.running("owner: which way?")]), encoding="utf-8")
        event = {"cwd": str(self.root), "stop_hook_active": False}
        env = dict(self.env, CLAUDE_PROJECT_DIR=str(self.root))
        r = subprocess.run([sys.executable, str(HOOK)], input=json.dumps(event),
                           capture_output=True, text=True, env=env, timeout=30)
        self.assertEqual(json.loads(r.stdout)["decision"], "block")


class OwnerOnlyQueuedItem(unittest.TestCase):
    """A queued item blocked on an owner ruling blocks the turn end until asked."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        subprocess.run(["git", "init", "-q", str(self.root)], check=True)
        install_stub_notifier(self.root)
        self.env = {k: v for k, v in os.environ.items() if k != "SPECTRA_NTFY_TOPIC"}

    def tearDown(self):
        self.tmp.cleanup()

    def stop(self, items):
        (self.root / "BOARD.json").write_text(json.dumps(items), encoding="utf-8")
        reconcile_at(self.root, *[i["id"] for i in items if i["status"] == "running"])
        event = {"cwd": str(self.root), "stop_hook_active": False}
        env = dict(self.env, CLAUDE_PROJECT_DIR=str(self.root))
        r = subprocess.run([sys.executable, str(HOOK)], input=json.dumps(event),
                           capture_output=True, text=True, env=env, timeout=30)
        self.assertEqual(r.returncode, 0, r.stderr)
        out = r.stdout.strip()
        return json.loads(out) if out else None

    def queued(self, id_, *blockers):
        return {"id": id_, "title": "t", "status": "queued", "stage": "implement",
                "blocked_by": list(blockers)}

    def running(self):
        return {"id": "run", "title": "t", "status": "running", "stage": "implement",
                "agent": "a1", "blocked_by": []}

    def reason(self, items):
        decision = self.stop(items)
        self.assertEqual(decision["decision"], "block", decision)
        return decision["reason"]

    def test_owner_blocked_queued_item_blocks_with_id_title_and_question(self):
        reason = self.reason([self.queued("work-main-green",
                                          "owner: how to finish cutover families?")])
        self.assertIn('Owner ruling needed for queued item(s): work-main-green "t": '
                      'how to finish cutover families?.', reason)
        self.assertIn("Ask the owner each question with the ask tool", reason)

    def test_block_repeats_on_every_turn_end(self):
        items = [self.queued("work-main-green", "owner: how to finish?")]
        self.assertIn("Owner ruling needed", self.reason(items))
        self.assertIn("Owner ruling needed", self.reason(items))

    def test_several_items_are_each_listed_with_their_questions(self):
        reason = self.reason([self.queued("a", "owner: which?"),
                              self.queued("b", "owner: which?", "owner: why?")])
        self.assertIn('a "t": which? | b "t": which?; why?', reason)

    def test_owner_blocked_item_with_running_sibling_blocks(self):
        reason = self.reason([self.running(), self.queued("q", "owner: which way?")])
        self.assertIn('q "t": which way?.', reason)
        self.assertNotIn("run", reason.split("Owner ruling needed")[0][-5:])

    def test_running_and_done_owner_blockers_do_not_block(self):
        decision = self.stop([
            {"id": "r", "title": "t", "status": "running", "stage": "implement",
             "agent": "a1", "blocked_by": ["owner: x?"]},
            {"id": "d", "title": "t", "status": "done", "blocked_by": ["owner: y?"]},
        ])
        self.assertNotIn("Owner ruling needed", json.dumps(decision or {}))

    def test_item_blocked_by_an_open_id_too_still_lists_its_question(self):
        reason = self.reason([self.queued("dep"),
                              self.queued("q", "dep", "owner: which way?")])
        self.assertIn('q "t": which way?.', reason)



BOARD_TOOL = Path(__file__).resolve().parent.parent.parent / "scripts" / "board"


def rev_parse(cwd):
    return subprocess.run(["git", "-C", str(cwd), "rev-parse", "HEAD"],
                          capture_output=True, text=True, check=True).stdout.strip()


class UnverifiedIntegrationNote(unittest.TestCase):
    """An integrate-stage item whose worktree HEAD is not its verified commit gets
    a non-blocking note. Running with an agent keeps it clear of the merge block."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        base = Path(self.tmp.name)
        self.root = base / "main"
        self.wt = base / "wt"
        self.root.mkdir()
        subprocess.run(["git", "init", "-q", "-b", "main", str(self.root)], check=True)
        install_stub_notifier(self.root)
        git(self.root, "commit", "-q", "--allow-empty", "-m", "base")
        git(self.root, "worktree", "add", "-q", "-b", "feat", str(self.wt))
        git(self.wt, "commit", "-q", "--allow-empty", "-m", "work")
        self.head = rev_parse(self.wt)

    def tearDown(self):
        self.tmp.cleanup()

    def stop(self, **over):
        item = {"id": "w1", "title": "t", "status": "running", "stage": "integrate",
                "blocked_by": [], "worktree": str(self.wt), "agent": "a1"}
        item.update(over)
        return run_hook_at(self.root, [item])

    def assertNote(self, decision, sha):
        self.assertIsNotNone(decision)
        self.assertNotIn("decision", decision)
        self.assertEqual(decision["systemMessage"],
                         "Unverified integration: w1; run lint and the full suite on %s, "
                         "then set verified=%s" % (sha, sha))

    def test_missing_verified_emits_non_blocking_note(self):
        self.assertNote(self.stop(), self.head)

    def test_empty_verified_emits_note(self):
        self.assertNote(self.stop(verified=""), self.head)

    def test_verified_differing_from_head_emits_note(self):
        self.assertNote(self.stop(verified="0123456789abcdef"), self.head)

    def test_verified_equal_to_head_is_silent(self):
        self.assertIsNone(self.stop(verified=self.head))

    def test_verified_prefix_of_head_is_silent(self):
        self.assertIsNone(self.stop(verified=self.head[:10]))

    def test_done_item_is_not_noted(self):
        self.assertIsNone(self.stop(status="done", verified=""))

    def test_non_integrate_stage_is_not_noted(self):
        self.assertIsNone(self.stop(stage="implement", verified=""))


class BoardVerifiedGate(unittest.TestCase):
    """scripts/board refuses done for an integrate item unless verified names its
    worktree HEAD, and validates the verified field. Runs against a scratch board."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        base = Path(self.tmp.name)
        self.root = base / "main"
        self.wt = base / "wt"
        self.root.mkdir()
        subprocess.run(["git", "init", "-q", "-b", "main", str(self.root)], check=True)
        git(self.root, "commit", "-q", "--allow-empty", "-m", "base")
        git(self.root, "worktree", "add", "-q", "--detach", str(self.wt))
        self.head = rev_parse(self.wt)
        self.board = self.root / "BOARD.json"
        self.board.write_text(json.dumps([
            {"id": "w1", "title": "t", "status": "running", "stage": "integrate",
             "blocked_by": [], "worktree": str(self.wt), "agent": "a1"},
            {"id": "n1", "title": "t", "status": "running", "stage": "integrate",
             "blocked_by": [], "agent": "a2"},
        ]), encoding="utf-8")

    def tearDown(self):
        self.tmp.cleanup()

    def tool(self, *args):
        env = dict(os.environ, SPECTRA_BOARD=str(self.board))
        return subprocess.run([sys.executable, str(BOARD_TOOL), *args],
                              capture_output=True, text=True, env=env, timeout=30)

    def status(self, ident):
        for it in json.loads(self.board.read_text(encoding="utf-8")):
            if it["id"] == ident:
                return it["status"]

    def test_done_refused_without_verified(self):
        r = self.tool("done", "w1")
        self.assertEqual(r.returncode, 1)
        self.assertIn("board: refusing to mark w1 done: no passing gate recorded for its commit "
                      "(set verified=<sha> after lint and the full suite pass on that commit)",
                      r.stderr)
        self.assertEqual(self.status("w1"), "running")

    def test_set_done_refused_when_verified_differs_from_head(self):
        r = self.tool("set", "w1", "verified=0123456789", "status=done")
        self.assertEqual(r.returncode, 1)
        self.assertIn("no passing gate recorded", r.stderr)
        self.assertEqual(self.status("w1"), "running")

    def test_done_allowed_when_verified_is_head_prefix(self):
        r = self.tool("set", "w1", "verified=%s" % self.head[:10])
        self.assertEqual(r.returncode, 0, r.stderr)
        r = self.tool("done", "w1")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.status("w1"), "done")

    def test_set_done_allowed_in_one_call_with_verified(self):
        r = self.tool("set", "w1", "verified=%s" % self.head, "status=done")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.status("w1"), "done")

    def test_item_without_worktree_is_not_checked(self):
        r = self.tool("done", "n1")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.status("n1"), "done")

    def test_invalid_sha_rejected_by_set_and_add(self):
        for bad in ("abc", "g" * 10, "a" * 41):
            r = self.tool("set", "w1", "verified=%s" % bad)
            self.assertEqual(r.returncode, 2, bad)
            self.assertIn("hex commit SHA of 7-40 characters", r.stderr)
        r = self.tool("add", "x1", "t", "stage=implement", "verified=zzzzzzz")
        self.assertEqual(r.returncode, 2)
        self.assertIn("hex commit SHA", r.stderr)

    def test_add_accepts_valid_verified(self):
        r = self.tool("add", "x1", "t", "stage=implement", "verified=%s" % self.head[:7])
        self.assertEqual(r.returncode, 0, r.stderr)
        item = next(it for it in json.loads(self.board.read_text(encoding="utf-8"))
                    if it["id"] == "x1")
        self.assertEqual(item["verified"], self.head[:7])

    def test_add_done_integrate_refused_without_verified(self):
        r = self.tool("add", "x2", "t", "stage=integrate", "status=done",
                      "worktree=%s" % self.wt)
        self.assertEqual(r.returncode, 1, r.stderr)
        self.assertIn("board: refusing to mark x2 done: no passing gate recorded for its commit "
                      "(set verified=<sha> after lint and the full suite pass on that commit)",
                      r.stderr)
        ids = [it["id"] for it in json.loads(self.board.read_text(encoding="utf-8"))]
        self.assertNotIn("x2", ids)

    def test_add_done_integrate_allowed_with_matching_verified(self):
        r = self.tool("add", "x2", "t", "stage=integrate", "status=done",
                      "worktree=%s" % self.wt, "verified=%s" % self.head)
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.status("x2"), "done")


class BurndownPush(unittest.TestCase):
    """scripts/board pushes one burndown line per material write through the
    repo's scripts/notify-owner. Scratch board, stub notifier that logs argv."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        (self.root / "scripts").mkdir()
        self.board = self.root / "BOARD.json"
        self.log = self.root / "notify.log"
        self.board.write_text(json.dumps([
            {"id": "a1", "title": "t", "status": "queued", "stage": "implement",
             "blocked_by": []},
            {"id": "b1", "title": "t", "status": "running", "stage": "implement",
             "blocked_by": [], "agent": "a2"},
        ]), encoding="utf-8")

    def tearDown(self):
        self.tmp.cleanup()

    def install_stub(self, exit_code=0):
        stub = self.root / "scripts" / "notify-owner"
        stub.write_text("#!%s\nimport json, sys\n"
                        "with open(%r, 'a', encoding='utf-8') as f:\n"
                        "    f.write(json.dumps(sys.argv[1:]) + '\\n')\n"
                        "sys.exit(%d)\n" % (sys.executable, str(self.log), exit_code),
                        encoding="utf-8")
        stub.chmod(0o755)

    def tool(self, *args):
        env = dict(os.environ, SPECTRA_BOARD=str(self.board))
        env.pop("SPECTRA_NTFY_TOPIC", None)
        return subprocess.run([sys.executable, str(BOARD_TOOL), *args],
                              capture_output=True, text=True, env=env, timeout=30)

    def pushes(self):
        if not self.log.exists():
            return []
        return [json.loads(l) for l in self.log.read_text(encoding="utf-8").splitlines()]

    def item(self, ident):
        return next(it for it in json.loads(self.board.read_text(encoding="utf-8"))
                    if it["id"] == ident)

    def test_status_change_pushes_once_low(self):
        self.install_stub()
        r = self.tool("set", "a1", "status=done")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.pushes(), [[
            "-t", "Spectra board", "-p", "low",
            "-m", "Board: a1 queued->done (blocked_by: none)"]])

    def test_note_only_edit_does_not_push(self):
        self.install_stub()
        r = self.tool("set", "a1", "note=edited")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.pushes(), [])

    def test_blocked_by_change_pushes(self):
        self.install_stub()
        r = self.tool("set", "a1", "blocked_by=b1,owner:ruling")
        self.assertEqual(r.returncode, 0, r.stderr)
        p = self.pushes()
        self.assertEqual(len(p), 1)
        self.assertEqual(p[0][-1], "Board: a1 queued->queued (blocked_by: b1, owner:ruling)")
        self.assertEqual(p[0][p[0].index("-p") + 1], "high")

    def test_done_pushes(self):
        self.install_stub()
        r = self.tool("set", "b1", "status=done")
        self.assertEqual(r.returncode, 0, r.stderr)
        p = self.pushes()
        self.assertEqual(len(p), 1)
        self.assertEqual(p[0][-1], "Board: b1 running->done (blocked_by: none)")
        self.assertEqual(p[0][p[0].index("-p") + 1], "low")

    def test_returned_pushes_high(self):
        self.install_stub()
        r = self.tool("returned", "b1")
        self.assertEqual(r.returncode, 0, r.stderr)
        p = self.pushes()
        self.assertEqual(len(p), 1)
        self.assertEqual(p[0][-1], "Board: b1 running->returned (blocked_by: none)")
        self.assertEqual(p[0][p[0].index("-p") + 1], "high")

    def test_add_done_pushes_and_add_queued_does_not(self):
        self.install_stub()
        r = self.tool("add", "c1", "t", "stage=implement", "status=done")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.pushes()[0][-1], "Board: c1 new->done (blocked_by: none)")
        r = self.tool("add", "c2", "t", "stage=implement")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(len(self.pushes()), 1)

    def test_failing_notifier_does_not_fail_command(self):
        self.install_stub(exit_code=1)
        r = self.tool("set", "a1", "status=done")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.item("a1")["status"], "done")
        self.assertEqual(len(self.pushes()), 1)

    def test_missing_notifier_does_not_fail_command(self):
        r = self.tool("set", "a1", "status=done")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(self.item("a1")["status"], "done")

    def test_validation_failure_still_exits_and_pushes_nothing(self):
        self.install_stub()
        r = self.tool("set", "a1", "status=bogus")
        self.assertEqual(r.returncode, 1, r.stderr)
        self.assertEqual(self.pushes(), [])


class RunningNeedsAgent(unittest.TestCase):
    """status=running needs a live owner: scripts/board refuses it without an
    agent id, and the Stop hook reports a running item whose agent is not in
    the reconcile record the same way it reports stalled items."""

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name)
        subprocess.run(["git", "init", "-q", str(self.root)], check=True)
        install_stub_notifier(self.root)
        self.board = self.root / "BOARD.json"
        self.board.write_text(json.dumps([
            {"id": "a", "title": "t", "status": "queued", "stage": "implement",
             "blocked_by": []}]), encoding="utf-8")

    def tearDown(self):
        self._tmp.cleanup()

    def scripts_board(self, *args):
        env = dict(os.environ, SPECTRA_BOARD=str(self.board))
        return subprocess.run([sys.executable, str(BOARD_SCRIPT), *args],
                              capture_output=True, text=True, env=env, timeout=30)

    def test_set_running_without_agent_is_refused(self):
        r = self.scripts_board("set", "a", "status=running", "worktree=/tmp")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("status running needs an agent (a worktree alone is not enough)", r.stderr)
        self.assertEqual(json.loads(self.board.read_text())[0]["status"], "queued")

    def test_set_running_with_agent_is_accepted(self):
        r = self.scripts_board("set", "a", "status=running", "agent=agent-a")
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_clearing_agent_on_running_item_is_refused(self):
        self.scripts_board("set", "a", "status=running", "agent=agent-a")
        r = self.scripts_board("set", "a", "agent=")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("needs an agent", r.stderr)

    def test_add_running_without_agent_is_refused(self):
        r = self.scripts_board("add", "b", "t", "stage=implement", "status=running")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("status running needs an agent", r.stderr)

    def test_running_agent_not_reconciled_is_reported_as_stalled(self):
        item = {"id": "a", "title": "t", "status": "running", "stage": "implement",
                "blocked_by": [], "agent": "agent-a"}
        decision = run_hook_at(self.root, [item], reconciled=False)
        self.assertEqual(decision["decision"], "block")
        self.assertIn("Stalled running item(s): a.", decision["reason"])

    def test_running_without_agent_on_existing_board_is_reported(self):
        # Migration: a running item with no agent (e.g. one with only a
        # worktree) is reported, not silently accepted.
        item = {"id": "m", "title": "t", "status": "running", "stage": "implement",
                "blocked_by": [], "worktree": str(self.root)}
        decision = run_hook_at(self.root, [item])
        self.assertEqual(decision["decision"], "block")
        self.assertIn("Orphaned running item(s): m.", decision["reason"])


class LiveProcessInWorktree(unittest.TestCase):
    """A done or queued item whose worktree still has a live process inside it
    is reported; procscan.inside is the matching rule, tested on fake entries."""

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name) / "main"
        self.root.mkdir()
        subprocess.run(["git", "init", "-q", str(self.root)], check=True)
        install_stub_notifier(self.root)
        self.wt = Path(self._tmp.name) / "wt"
        self.wt.mkdir()
        self.proc = None

    def tearDown(self):
        if self.proc is not None:
            self.proc.kill()
            self.proc.wait()
        self._tmp.cleanup()

    def start_in(self, directory):
        self.proc = subprocess.Popen(["sleep", "300"], cwd=str(directory))
        time.sleep(0.05)
        return self.proc.pid

    def test_done_item_with_live_process_in_worktree_is_reported(self):
        pid = self.start_in(self.wt)
        item = {"id": "d", "title": "t", "status": "done", "stage": "implement",
                "blocked_by": [], "worktree": str(self.wt)}
        decision = run_hook_at(self.root, [item])
        self.assertEqual(decision["decision"], "block")
        self.assertIn("Live process(es) still inside the worktree of a done or queued item", decision["reason"])
        self.assertIn("d (done,", decision["reason"])
        self.assertIn("pid %d (sleep 300)" % pid, decision["reason"])

    def test_queued_item_with_live_process_in_worktree_is_reported(self):
        self.start_in(self.wt)
        item = {"id": "q", "title": "t", "status": "queued", "stage": "implement",
                "blocked_by": [], "worktree": str(self.wt)}
        decision = run_hook_at(self.root, [item])
        self.assertIn("q (queued,", decision["reason"])

    def test_process_outside_the_worktree_is_not_reported(self):
        self.start_in(self.root)
        item = {"id": "d", "title": "t", "status": "done", "stage": "implement",
                "blocked_by": [], "worktree": str(self.wt)}
        self.assertNotEqual((run_hook_at(self.root, [item]) or {}).get("decision"), "block")

    def test_done_item_without_process_is_not_reported(self):
        item = {"id": "d", "title": "t", "status": "done", "stage": "implement",
                "blocked_by": [], "worktree": str(self.wt)}
        self.assertNotEqual((run_hook_at(self.root, [item]) or {}).get("decision"), "block")

    def test_inside_matches_path_and_below_not_siblings(self):
        procs = [(10, "/wt", "vim a.txt"), (11, "/wt/sub", "go test"),
                 (12, "/wt2", "sleep 9"), (13, "/main", "bash"), (14, "/wt", "self")]
        hits = procscan.inside("/wt", procs, skip=(14,))
        self.assertEqual(hits, [(10, "vim a.txt"), (11, "go test")])

    def test_scan_reads_this_process_cwd(self):
        pids = [pid for pid, cwd, _ in procscan.scan() if pid == os.getpid()]
        self.assertEqual(pids, [os.getpid()])


if __name__ == "__main__":
    unittest.main()
