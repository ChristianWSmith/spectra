#!/usr/bin/env python3
"""Stop hook: refuse to end the lead's turn while the board has work it could move.

Reads BOARD.json at the repo root, next to WORKING-DOC.md. The board holds item
state only; rulings, specs and research belong in WORKING-DOC.md. Neither file
may be tracked by git.

Each item needs "id", "status" (queued | running | returned | done). "returned" means a worker handed its
work back and the lead has not begun integration. Optionally "blocked_by": a list of other items' ids or "owner: <question>". An id stops
blocking once that item is done or removed from the board.

An "owner: <question>" blocker is a ruling the owner must give, so the owner is
pushed to the phone for it here, at the turn end: scripts/notify-owner -p high,
once per exact question text. A queued item with an owner
blocker blocks the turn end, listing its id, title and owner question, so the
lead asks the owner with the ask tool instead of leaving the item waiting
silently. Running and done items with owner blockers do not block. The texts already pushed are kept in
BOARD-OWNER-NOTIFIED.json under the git common dir (untracked, shared by the
worktrees); a text leaves that list when no queued or running item asks it any
more, so a re-asked question is pushed again. A failed push blocks the turn.

An item at stage=integrate whose worktree HEAD is not its `verified` commit
gets a non-blocking "Unverified integration" note (systemMessage).

Running needs a live owner: status=running requires an agent id (scripts/board
refuses it without one). A running item with no agent is an ORPHAN and is
reported, a worktree alone is not enough. A running item with an agent is
STALLED unless its id is in the latest reconcile record (`scripts/board reconcile <id>...`, run by
the lead with the ids the harness's live-agent list reports). The record lives
under the git common dir as board-reconcile.json:
  {"seq": N, "revision": R, "live": [ids]}
R is the board revision the record saw. The board revision lives in
board-state.json beside it: {"revision": R, "sha256": H}, where H is the sha256
of BOARD.json's bytes at the last write. A hand edit (bytes differ from H)
counts as one unrecorded write, so the current revision is state R + 1 then.
A record whose revision is not the current one is ignored: every running item
is stalled until the lead reconciles again.

Live processes: a done or queued item whose worktree still has a live process
inside it (cwd in the worktree; one /proc scan, see procscan.py) is a blocking
error. OpenCode mirrors this in .opencode/plugins/board-check/board.ts.
"""
import hashlib
import json
import os
import subprocess
import sys
from pathlib import Path

import procscan

BOARD = "BOARD.json"
DOC = "WORKING-DOC.md"
STATUSES = ("queued", "running", "returned", "done")
OWNER_MARK = "BOARD-OWNER-NOTIFIED.json"
OWNER_TITLE = "Spectra: ruling needed"
STATE = "board-state.json"
RECONCILE = "board-reconcile.json"


def block(reason):
    print(json.dumps({"decision": "block", "reason": reason}))
    sys.exit(0)


def git(cwd, *args):
    try:
        r = subprocess.run(["git", "-C", str(cwd), *args],
                           capture_output=True, text=True, timeout=10)
    except (OSError, subprocess.SubprocessError):
        return ""
    return r.stdout.strip() if r.returncode == 0 else ""


def git_ok(cwd, *args):
    """True when a read-only git command exits 0."""
    try:
        r = subprocess.run(["git", "-C", str(cwd), *args],
                           capture_output=True, text=True, timeout=10)
    except (OSError, subprocess.SubprocessError):
        return False
    return r.returncode == 0


def main_branch(root):
    """The integration branch: the one checked out in the main checkout (first
    worktree git lists). "" when it cannot be determined."""
    listed = [line[len("worktree "):] for line in
              git(root, "worktree", "list", "--porcelain").splitlines()
              if line.startswith("worktree ")]
    return git(listed[0], "branch", "--show-current") if listed else ""


def has_unmerged_commits(root, worktree, base):
    """True when the worktree's HEAD is not an ancestor of the base branch."""
    head = git(worktree, "rev-parse", "HEAD")
    return bool(head) and not git_ok(root, "merge-base", "--is-ancestor", head, base)


def read_json_file(path):
    """The parsed JSON object at path, or None when absent or unreadable."""
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None
    return data if isinstance(data, dict) else None


def board_sha(raw):
    return hashlib.sha256(raw).hexdigest()


def load_state(common):
    return read_json_file(common / STATE) or {}


def board_revision(common, raw):
    """The current board revision: the recorded one, plus 1 when BOARD.json's
    bytes differ from the recorded sha (a write that bypassed scripts/board)."""
    state = load_state(common)
    rev = state.get("revision") if isinstance(state.get("revision"), int) else 0
    if state.get("sha256") == board_sha(raw):
        return rev
    return rev + 1


def live_ids(common, raw):
    """Ids the latest reconcile record calls live. Empty unless the record was
    written at the current board revision (any later write makes all stalled)."""
    rec = read_json_file(common / RECONCILE)
    if rec is None or rec.get("revision") != board_revision(common, raw):
        return set()
    live = rec.get("live")
    if not isinstance(live, list) or not all(isinstance(x, str) for x in live):
        return set()
    return set(live)


def has_text(value):
    """A non-empty string: an agent id or worktree path that is actually set."""
    return isinstance(value, str) and value != ""


def owner_questions(items):
    """The exact "owner: ..." blocker texts on queued or running items, in board order."""
    out = []
    for it in items:
        if it["status"] not in ("queued", "running"):
            continue
        for b in it.get("blocked_by", []):
            if b.startswith("owner:") and b not in out:
                out.append(b)
    return out


def push_owner(root, text):
    """Push one owner question through scripts/notify-owner. False on any failure."""
    notifier = root / "scripts" / "notify-owner"
    if not notifier.exists():
        return False
    try:
        r = subprocess.run([str(notifier), "-t", OWNER_TITLE, "-p", "high",
                            "-m", text[len("owner:"):].strip()],
                           capture_output=True, text=True, timeout=20)
    except (OSError, subprocess.SubprocessError):
        return False
    return r.returncode == 0


def sync_owner_pushes(root, items):
    """Push every owner question not yet pushed; return the questions whose push failed.

    The marker file holds the pushed texts. It is pruned to the questions still
    asked, so a question that is answered and asked again is pushed again.
    """
    mark_dir = git(root, "rev-parse", "--git-common-dir")
    mark = root / mark_dir / OWNER_MARK if mark_dir else None
    pushed = []
    if mark and mark.exists():
        try:
            pushed = json.loads(mark.read_text(encoding="utf-8"))
        except ValueError:
            pushed = []
    asked = owner_questions(items)
    kept, failed = [], []
    for text in asked:
        if text in pushed:
            kept.append(text)
        elif push_owner(root, text):
            kept.append(text)
        else:
            failed.append(text)
    if mark:
        mark.write_text(json.dumps(kept, ensure_ascii=False), encoding="utf-8")
    return failed


def check_shape(items):
    """Return a description of the first schema error, or None."""
    if not isinstance(items, list):
        return "the top level must be a list of items"
    seen = set()
    for item in items:
        if not isinstance(item, dict) or not isinstance(item.get("id"), str):
            return f"every item needs a string id: {item!r}"
        name = item["id"]
        if name in seen:
            return f"duplicate id {name}"
        seen.add(name)
        if item.get("status") not in STATUSES:
            return (f"{name} has status {item.get('status')!r}; "
                    "use queued, running, returned or done")
        blockers = item.get("blocked_by", [])
        if not isinstance(blockers, list) or not all(
                isinstance(b, str) for b in blockers):
            return f"{name}: blocked_by must be a list of strings"
    return None


event = json.load(sys.stdin)

# Nudge once per turn. The next subagent notification gets a fresh check.
if event.get("stop_hook_active"):
    sys.exit(0)

start = Path(os.environ.get("CLAUDE_PROJECT_DIR") or event.get("cwd") or ".")
root = Path(git(start, "rev-parse", "--show-toplevel") or start)
board = root / BOARD

problems = []

tracked = git(root, "ls-files", "--", BOARD, DOC).split()
if tracked:
    names = " ".join(tracked)
    problems.append(
        f"{names} must stay untracked. Run `git rm --cached {names}` (this "
        "keeps the files on disk) and add the names to .git/info/exclude.")

raw = board.read_bytes() if board.exists() else b""
if not board.exists():
    if (root / DOC).exists():
        problems.append(
            f"{DOC} exists but {BOARD} does not. Create {BOARD} next to it and "
            "move any queue and worktree entries there (use [] if there are none).")
    if problems:
        block(" ".join(problems))
    sys.exit(0)

try:
    items = json.loads(board.read_text(encoding="utf-8"))
    error = check_shape(items)
except ValueError as e:
    error = str(e)
if error:
    problems.append(f"{BOARD} is invalid: {error}. Fix it, then re-check the board.")
    block(" ".join(problems))

open_ids = {i["id"] for i in items if i["status"] != "done"}
queued = [i for i in items if i["status"] == "queued"]
running_items = [i for i in items if i["status"] == "running"]
running = [i["id"] for i in running_items]
returned = [i["id"] for i in items if i["status"] == "returned"]

owner_failed = sync_owner_pushes(root, items)


def on_owner(item):
    return any(b.startswith("owner:") for b in item.get("blocked_by", []))


if owner_failed:
    problems.append(
        "Owner ruling not pushed to the phone: " + "; ".join(owner_failed)
        + ". Run `scripts/notify-owner -t \"%s\" -p high -m <question>` for each "
        "and fix the notifier if it fails." % OWNER_TITLE)
ready = [i["id"] for i in queued
         if not on_owner(i)
         and not any(b in open_ids for b in i.get("blocked_by", []))]
# A queued item blocked on an owner ruling cannot start, and nothing may wait
# silently on the owner: the turn cannot end until the lead asks each question
# with the ask tool. Only queued items count; running and done items are not
# affected. Items blocked on other item ids are handled by the ready check.
owner_waiting = []
for i in queued:
    if not on_owner(i):
        continue
    qs = [b[len("owner:"):].strip() for b in i["blocked_by"] if b.startswith("owner:")]
    title = i.get("title") if isinstance(i.get("title"), str) and i.get("title") else ""
    owner_waiting.append(f'{i["id"]}' + (f' "{title}"' if title else "")
                         + ": " + "; ".join(qs))
if owner_waiting:
    problems.append(
        "Owner ruling needed for queued item(s): " + " | ".join(owner_waiting)
        + ". Ask the owner each question with the ask tool and end the turn with "
        "that ask; do not end the turn while these wait silently on the owner.")
notes = []
# Unverified integration: an item at stage=integrate (not done) with a live
# worktree whose HEAD is not the `verified` commit. The gate (lint and the full
# suite) has not been recorded on the commit being integrated. A note only:
# the integration-not-merged block above still governs the blocking case.
for i in items:
    if i["status"] == "done" or i.get("stage") != "integrate":
        continue
    if not (has_text(i.get("worktree")) and os.path.isdir(i["worktree"])):
        continue
    head = git(i["worktree"], "rev-parse", "HEAD").lower()
    ver = i.get("verified")
    if not head or (has_text(ver) and (head.startswith(ver.lower()) or ver.lower().startswith(head))):
        continue
    notes.append("Unverified integration: %s; run lint and the full suite on %s, "
                 "then set verified=%s" % (i["id"], head, head))
agents = [t for t in event.get("background_tasks", []) if t.get("agent_type")]

# Handed-back work is lead-owned: the worker is finished, so nothing is
# running, and the lead must integrate it before the turn can end. Integration
# starts when the item moves to status=running stage=integrate.
if returned:
    problems.append(
        "Handed back but not integrated: " + ", ".join(returned)
        + ". Begin integration now: run `scripts/board set <id> status=running "
        "stage=integrate agent=<id>` (running needs an agent id), then merge the branch, run the scoped verification, "
        "and integrate or send it back.")
# Integration in progress but not landed: an item at stage=integrate whose
# worktree branch still has commits the integration branch lacks. Checked
# against git's own ancestry (read-only), so a merged branch never trips it.
# A LIVE integrator (status=running with an agent set) is mid-merge by design,
# so it is exempt; running with no agent is an orphan (caught below) and queued
# or returned at integrate still blocks.
landing = [i for i in items
           if i["status"] in ("queued", "running") and i.get("stage") == "integrate"
           and has_text(i.get("worktree")) and os.path.isdir(i["worktree"])
           and not (i["status"] == "running" and has_text(i.get("agent")))]
integration = main_branch(root) if landing else ""
unmerged = [i["id"] for i in landing
            if integration and has_unmerged_commits(root, i["worktree"], integration)]
if unmerged:
    problems.append(
        "Integration not merged: " + ", ".join(unmerged)
        + ". Each is at stage=integrate but its worktree branch has commits "
        "the integration branch does not have. Merge the branch, run the scoped "
        "verification, then mark it done; or send it back to its worker with "
        "`scripts/board set <id> status=running stage=implement`.")
if ready:
    problems.append(
        "Unblocked but not launched: " + ", ".join(ready)
        + ". Launch each one now and mark it running. If one really is blocked, "
        "record the blocking item id or 'owner: <question>' in blocked_by.")
# Direction A — a running item is stale only when the worktree it DECLARES is
# gone from disk (the worktree is the recovery record). The old count
# comparison `len(running) > len(agents)` was a false positive: agents counts
# subagents MID-TURN, while running means dispatched-not-yet-reported-done —
# a subagent waiting on a long background command is between turns and stops
# counting while its work is live. The two counts cannot be reconciled from
# the API (child sessions persist after their agents finish, every one of them
# reports outcome "succeeded" because outcome is per-turn, and Session.Info
# has no task-completion field) — see the comment at the check in
# .opencode/plugins/board-check/board.ts. An item with no worktree field
# (lead-owned work) is never nudged here; an item with neither a worktree nor
# an agent is caught by the orphan check below instead.
stale = [i["id"] for i in running_items
         if isinstance(i.get("worktree"), str)
         and not os.path.isdir(i["worktree"])]
if stale:
    problems.append(
        f"{', '.join(stale)} marked running but their worktree is gone. If the "
        "work is integrated and verified, mark it done — otherwise the "
        "worktree is the recovery record and should exist.")
# Orphan — a running item with no agent id has nothing that can be waiting on
# it: no subagent to report back. A worktree alone does not make it live
# (running needs a live owner), so it is reported here too. The stale check
# above cannot see it when there is no worktree, and the count check below
# cannot either (it counts subagents, not items). Refuse the turn end and make
# the lead re-link the item or mark it.
orphans = [i["id"] for i in running_items if not has_text(i.get("agent"))]
if orphans:
    problems.append(
        f"Orphaned running item(s): {', '.join(orphans)}. Each is marked running "
        "with no agent, so nothing can be waiting on it. Re-link it (set "
        "agent=<id>) if the work is live, or mark it: "
        "`scripts/board returned <id>` if a worker handed back, `scripts/board "
        "done <id>` if integrated, `scripts/board set <id> status=queued` if it "
        "never started.")
# Stall — a running item with an agent is stalled unless the latest reconcile
# record (written at the current board revision) lists it as live. The lead
# reconciles against the harness's live-agent list; any board write after that
# makes every running item stalled again. Items with no agent are the orphan
# check's and are not counted here.
common_rel = git(root, "rev-parse", "--git-common-dir")
live = live_ids(root / common_rel, raw) if common_rel else set()
stalled = [i["id"] for i in running_items
           if has_text(i.get("agent")) and i["id"] not in live]
if stalled:
    problems.append(
        f"Stalled running item(s): {', '.join(stalled)}. The harness does not "
        "report them live. Reconcile against the live-agent list, then re-launch "
        "the work or send it back with scripts/board set <id> status=running "
        "stage=implement, or mark it queued with a blocker.")
# Direction B (agents > running) stays a plain count comparison: an executing
# subagent is ground truth — it is mid-turn right now, and every dispatch must
# be recorded on the board.
if len(agents) > len(running):
    detail = (f"only {len(running)} item(s) marked running "
              f"({', '.join(running)})" if running else "no item marked running")
    problems.append(
        f"{len(agents)} subagent(s) in flight but {detail}. Record each "
        "dispatch on BOARD.json as a running item (a one-line item is fine) — "
        "the board is the recovery record.")
# Live process in a retired or waiting worktree: a done or queued item whose
# worktree still has a process with its cwd inside it. The worker is finished
# (done) or not started (queued), so such a process is a leftover that the
# lead must stop before the worktree is removed. One /proc scan, and only when
# such an item exists.
parked = [i for i in items if i["status"] in ("done", "queued") and has_text(i.get("worktree"))]
if parked:
    procs = procscan.scan()
    skip = (os.getpid(), os.getppid())
    leftovers = []
    for i in parked:
        hits = procscan.inside(i["worktree"], procs, skip=skip)
        if hits:
            leftovers.append(f"{i['id']} ({i['status']}, {i['worktree']}): "
                             + procscan.describe(hits))
    if leftovers:
        problems.append(
            "Live process(es) still inside the worktree of a done or queued item: "
            + "; ".join(leftovers) + ". Stop them, or wait for them to exit, "
            "before the worktree is retired.")
if queued and not ready and not running and not any(map(on_owner, queued)):
    problems.append(
        "Every queued item is waiting on another queued item, so nothing can "
        "start: " + ", ".join(i["id"] for i in queued)
        + ". Correct blocked_by so one of them can launch.")
out = {}
if problems:
    out["decision"] = "block"
    out["reason"] = " ".join(problems) + f" Update {BOARD} before ending the turn."
if notes:
    out["systemMessage"] = " ".join(notes)
if out:
    print(json.dumps(out))
