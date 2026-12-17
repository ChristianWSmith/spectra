#!/usr/bin/env python3
"""PreToolUse gate for the Agent tool: every dispatch carries a wall-clock budget.

- Neither BUDGET nor DEADLINE in the brief → block (exit 2) with the marker
  syntax to add; the retry passes.
- `BUDGET: <n>m|h` present → block once with the EXACT computed
  `DEADLINE (wall clock): ...` line to paste — the model never does date
  arithmetic (the policy in .claude/agents/lead-developer.md, mechanized).
- `DEADLINE (wall clock):` present → pass the budget check, then verify any
  `work in <path>` names a path that exists (the lead creates worktrees
  before dispatching; researchers and workers both get one).

A placeholder token (`<path>`) is not checked. SendMessage/continuations do
not go through the Agent tool, so every Agent call is a fresh dispatch.
"""
import json
import os
import re
import subprocess
import sys
from datetime import datetime, timedelta
from pathlib import Path

BUDGET_RE = re.compile(r"BUDGET:\s*(\d+)\s*(m|min|mins|minutes|h|hr|hrs|hours?)\b",
                       re.IGNORECASE)
WORK_RE = re.compile(r"\bwork in\s+(\S+)")

BUDGET_HINT = ("State the budget: add `BUDGET: <n>m` (research brief 20-45, "
               "trivial edit 15-30, standard wave 60-120, large wave 120-180) "
               "or a literal `DEADLINE (wall clock): YYYY-MM-DD HH:MM TZ` line "
               "to the brief.")


def deny(reason):
    sys.stderr.write(reason + "\n")
    sys.exit(2)


def git(cwd, *args):
    try:
        r = subprocess.run(["git", "-C", str(cwd), *args],
                           capture_output=True, text=True, timeout=10)
    except (OSError, subprocess.SubprocessError):
        return ""
    return r.stdout.strip() if r.returncode == 0 else ""


def computed_deadline(minutes):
    when = datetime.now() + timedelta(minutes=minutes)
    return when.strftime("%Y-%m-%d %H:%M %Z")


def main():
    try:
        event = json.load(sys.stdin)
    except ValueError:
        sys.exit(0)
    if event.get("tool_name") != "Agent":
        sys.exit(0)
    tool_input = event.get("tool_input") or {}
    prompt = tool_input.get("prompt") or ""
    if not isinstance(prompt, str):
        prompt = str(prompt)

    start = Path(os.environ.get("CLAUDE_PROJECT_DIR") or event.get("cwd") or ".")
    root = Path(git(start, "rev-parse", "--show-toplevel") or start)

    problems = []

    if "DEADLINE (wall clock):" not in prompt:
        budget = BUDGET_RE.search(prompt)
        if budget:
            unit = budget.group(2).lower()
            minutes = int(budget.group(1)) * (60 if unit.startswith("h") else 1)
            problems.append(
                "Dispatch gate: add this exact line to the brief (computed "
                "from your BUDGET marker):\n"
                f"DEADLINE (wall clock): {computed_deadline(minutes)}")
        else:
            problems.append("Dispatch gate: this dispatch has no wall-clock "
                            "budget. " + BUDGET_HINT)

    match = WORK_RE.search(prompt)
    if match:
        token = match.group(1).rstrip(".,;:)'\"")
        if not token.startswith("<"):  # a placeholder, not a path
            path = Path(os.path.expanduser(token))
            if not path.is_absolute():
                path = root / path
            if not path.exists():
                problems.append(
                    f"Dispatch gate: the brief says work in {token} but that "
                    f"path does not exist. Create the worktree first "
                    f"(`git worktree add {token}`), then re-dispatch — "
                    "workers and researchers never create their own.")

    if problems:
        deny("\n".join(problems))
    sys.exit(0)


try:
    main()
except SystemExit:
    raise
except Exception as e:  # a broken gate must not block the session
    sys.stderr.write(f"dispatch-gate error (passing through): {e}\n")
    sys.exit(0)
