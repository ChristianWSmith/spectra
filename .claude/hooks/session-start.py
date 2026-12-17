#!/usr/bin/env python3
"""SessionStart hook: inject the repository state and the resume/discard ask.

Injected as context (plain stdout — Claude Code adds SessionStart stdout to
the conversation): the starting branch and HEAD, BOARD.json/WORKING-DOC.md
presence with a board summary, worktree state (stale = not on a live board
item), and — when a previous session's files exist — the instruction to ask
the owner to resume or discard before any other work.

Also keeps both session-file names in .git/info/exclude (the startup
ritual, automated). Never fails the session: any error falls back to the
branch/HEAD line only.
"""
import json
import os
import subprocess
import sys
from pathlib import Path

BOARD = "BOARD.json"
DOC = "WORKING-DOC.md"


def git(cwd, *args):
    try:
        r = subprocess.run(["git", "-C", str(cwd), *args],
                           capture_output=True, text=True, timeout=10)
    except (OSError, subprocess.SubprocessError):
        return ""
    return r.stdout.strip() if r.returncode == 0 else ""


def ensure_excluded(start, root):
    """The startup ritual: both names live in .git/info/exclude."""
    rel = git(start, "rev-parse", "--git-path", "info/exclude")
    if not rel:
        return
    path = Path(rel)
    if not path.is_absolute():
        path = start / path
    try:
        current = path.read_text(encoding="utf-8")
    except OSError:
        return
    missing = [n for n in (BOARD, DOC)
               if n not in current.splitlines()]
    if not missing:
        return
    try:
        with path.open("a", encoding="utf-8") as f:
            for name in missing:
                f.write(name + "\n")
    except OSError:
        pass  # the board-check hook still catches an actual git add


def board_state(root):
    """(summary line, live worktree paths) for BOARD.json."""
    p = root / BOARD
    if not p.exists():
        return None, []
    try:
        items = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError) as e:
        return f"present but invalid ({e})", []
    if not isinstance(items, list):
        return "present but invalid (top level is not a list)", []
    parts, live = [], []
    for status in ("running", "queued", "done"):
        rows = [i for i in items
                if isinstance(i, dict) and i.get("status") == status]
        if not rows:
            continue
        ids = ", ".join(str(i.get("id", "?")) for i in rows)
        part = f"{len(rows)} {status} ({ids})"
        if status == "queued":
            blocked = [f"{i.get('id')}: {', '.join(map(str, i.get('blocked_by', [])))}"
                       for i in rows if i.get("blocked_by")]
            if blocked:
                part += " — blocked: " + "; ".join(blocked)
        parts.append(part)
    for i in items:
        if isinstance(i, dict) and i.get("status") != "done" and i.get("worktree"):
            live.append(str(i["worktree"]))
    summary = "present — " + (", ".join(parts) if parts else "0 items")
    return summary, live


def worktree_paths(root):
    out = git(root, "worktree", "list", "--porcelain")
    return [line[len("worktree "):] for line in out.splitlines()
            if line.startswith("worktree ")]


def norm(p):
    try:
        return os.path.realpath(str(p)).rstrip("/")
    except OSError:
        return str(p).rstrip("/")


def main():
    try:
        event = json.load(sys.stdin)
    except ValueError:
        event = {}
    source = event.get("source", "startup")
    start = Path(os.environ.get("CLAUDE_PROJECT_DIR") or event.get("cwd") or ".")
    root = Path(git(start, "rev-parse", "--show-toplevel") or start)

    ensure_excluded(start, root)

    branch = git(start, "branch", "--show-current") or "(detached)"
    head = git(start, "rev-parse", "--short", "HEAD") or "unknown"
    lines = [
        "[session start] repository state (session-start hook):",
        f"- Branch: {branch} · HEAD: {head} — your session's starting branch "
        "and the default integration target for delegated work.",
    ]

    summary, live = board_state(root)
    doc_exists = (root / DOC).exists()
    if summary is None and not doc_exists:
        lines.append(f"- {BOARD} and {DOC}: absent — continue with a normal "
                     "startup ritual.")
    else:
        if summary is None:
            lines.append(f"- {BOARD}: absent while {DOC} exists — on resume, "
                         f"create {BOARD} ([]) next to it and move any queue "
                         "and worktree entries there.")
        else:
            lines.append(f"- {BOARD}: {summary}")
        lines.append(f"- {DOC}: {'present' if doc_exists else 'absent'}")
        lines.append(f"- Both session files are git-ignored and guarded "
                     f"against `git add` — never add them.")

        disk = worktree_paths(root)
        others = [p for p in disk if norm(p) != norm(root)]
        if others:
            stale = [p for p in others if norm(p) not in {norm(w) for w in live}]
            line = "- Worktrees on disk: " + "; ".join(others)
            if summary.startswith("present — ") or summary.startswith("present"):
                if stale:
                    line += (" · NOT on any live board item (stale — retire "
                             "them): " + "; ".join(stale))
                else:
                    line += " (all on live board items)"
            lines.append(line)
        else:
            lines.append("- Worktrees on disk: none beyond the main checkout.")

        if source in ("startup", "clear"):
            shown = sorted(set(others) | set(live)) or ["none"]
            wt = "; ".join(shown)
            lines += [
                "",
                f"A previous session's {BOARD} / {DOC} exists. BEFORE ANY OTHER "
                "WORK, ask the owner: resume the previous session, or discard it?",
                f"- Resume → read {BOARD} and {DOC} and catch up (board state, "
                "live items, their worktrees) before doing anything else.",
                f"- Discard → delete {BOARD} and {DOC}, then retire the "
                f"previous session's worktrees ({wt}): verify each one's "
                "content is in the starting branch first (two-dot tree diff "
                "or `git cherry`); if one holds unmerged or uncommitted work, "
                "report it instead of deleting. Then continue with a normal "
                "startup ritual.",
            ]
        else:
            lines.append(f"- Resuming this session — no resume/discard ask.")

    print("\n".join(lines))


try:
    main()
except Exception as e:  # never break a session start
    sys.stdout.write(f"[session start] hook error: {e}\n")
    sys.exit(0)
