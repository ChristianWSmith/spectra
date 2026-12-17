#!/usr/bin/env python3
"""Stop hook: refuse to end the lead's turn while the board has work it could move.

Reads BOARD.json at the repo root, next to WORKING-DOC.md. The board holds item
state only; rulings, specs and research belong in WORKING-DOC.md. Neither file
may be tracked by git.

Each item needs "id", "status" (queued | running | done) and, optionally,
"blocked_by": a list of other items' ids or "owner: <question>". An id stops
blocking once that item is done or removed from the board.
"""
import json
import os
import subprocess
import sys
from pathlib import Path

BOARD = "BOARD.json"
DOC = "WORKING-DOC.md"
STATUSES = ("queued", "running", "done")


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
                    "use queued, running or done")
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


def on_owner(item):
    return any(b.startswith("owner:") for b in item.get("blocked_by", []))


ready = [i["id"] for i in queued
         if not on_owner(i)
         and not any(b in open_ids for b in i.get("blocked_by", []))]
agents = [t for t in event.get("background_tasks", []) if t.get("agent_type")]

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
# (lead-owned work) is never nudged here: the hook cannot observe it, and the
# session-start summary reports board state anyway.
stale = [i["id"] for i in running_items
         if isinstance(i.get("worktree"), str)
         and not os.path.isdir(i["worktree"])]
if stale:
    problems.append(
        f"{', '.join(stale)} marked running but their worktree is gone. If the "
        "work is integrated and verified, mark it done — otherwise the "
        "worktree is the recovery record and should exist.")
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
if queued and not ready and not running and not any(map(on_owner, queued)):
    problems.append(
        "Every queued item is waiting on another queued item, so nothing can "
        "start: " + ", ".join(i["id"] for i in queued)
        + ". Correct blocked_by so one of them can launch.")
if problems:
    block(" ".join(problems) + f" Update {BOARD} before ending the turn.")
