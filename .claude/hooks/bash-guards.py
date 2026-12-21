#!/usr/bin/env python3
"""Bash guards (PreToolUse) + push notification (PostToolUse).

PreToolUse decisions:
- deny: an explicit `git add` naming BOARD.json / WORKING-DOC.md, or a
  force-add that could sweep them in (`git add -f .` / `-A` / `--all`);
- deny: `git worktree remove` of a worktree listed on a LIVE board item
  (BOARD.json is the recovery record — the lead retires worktrees at
  integration, never while an item is live);
- deny: `git worktree remove` of a worktree that still has a live process
  inside it (cwd in the worktree; the refusal names the PIDs and command
  lines), so no worker is left running in a directory git is deleting;
- deny: a detached shell launch (`( ... ) &`, a trailing `&`, nohup / setsid /
  disown) — background work uses the Bash tool's run_in_background option so
  the harness tracks it and notifies on exit;
- ask: destructive repository operations (`git push --force`, `git reset
  --hard`, `git clean -f...`) — the lead may not perform destructive
  operations without authorization, so the owner is asked.

PostToolUse:
- a successful `git push` sends the owner a phone notification
  (`scripts/notify-owner`, which reads its ntfy topic from
  SPECTRA_NTFY_TOPIC and is silent without it) naming the branch that
  moved, with the pushed SHA and subject — the lead no longer has to
  remember to do it in the same turn.

Never fails a command: denies use exit 2, asks use the documented JSON
permissionDecision, everything else exits 0.
"""
import json
import os
import re
import subprocess
import sys
from pathlib import Path

import procscan

BOARD = "BOARD.json"
DOC = "WORKING-DOC.md"


def git(cwd, *args):
    try:
        r = subprocess.run(["git", "-C", str(cwd), *args],
                           capture_output=True, text=True, timeout=10)
    except (OSError, subprocess.SubprocessError):
        return ""
    return r.stdout.strip() if r.returncode == 0 else ""


def deny(reason):
    sys.stderr.write(reason + "\n")
    sys.exit(2)


def ask(reason):
    print(json.dumps({
        "hookSpecificOutput": {
            "hookEventName": "PreToolUse",
            "permissionDecision": "ask",
            "permissionDecisionReason": reason,
        }
    }))
    sys.exit(0)


def segments(cmd):
    return [s.strip() for s in re.split(r"&&|\|\||[|;\n]", cmd) if s.strip()]


def has_add(seg):
    tokens = seg.split()
    return "git" in tokens and "add" in tokens[tokens.index("git") + 1:]


def check_git_add(seg, root):
    if not has_add(seg):
        return None
    if any(name in seg for name in (BOARD, DOC)):
        return (f"{BOARD} and {DOC} stay untracked forever — the session files "
                f"must never be staged. (If they are already tracked, run "
                f"`git rm --cached {BOARD} {DOC}`.)")
    force = "-f" in seg.split() or "--force" in seg.split()
    sweep = any(t in seg.split() for t in ("-A", "--all", ".", "./"))
    if force and sweep:
        return (f"`git add -f` with a sweep could force-stage the ignored "
                f"session files ({BOARD}, {DOC}) — stage explicit paths "
                "instead.")
    return None


def live_worktrees(root):
    """worktree path → live board item id (queued/running)."""
    p = root / BOARD
    try:
        items = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError, FileNotFoundError):
        return {}
    out = {}
    if isinstance(items, list):
        for item in items:
            if (isinstance(item, dict) and item.get("status") != "done"
                    and item.get("worktree")):
                try:
                    key = os.path.realpath(str(item["worktree"])).rstrip("/")
                except OSError:
                    key = str(item["worktree"]).rstrip("/")
                out[key] = str(item.get("id", "?"))
    return out


def check_worktree_remove(seg, root):
    tokens = seg.split()
    if "git" not in tokens or "worktree" not in tokens:
        return None
    try:
        wi = tokens.index("worktree")
    except ValueError:
        return None
    rest = tokens[wi + 1:]
    if not rest or rest[0] not in ("remove", "rm"):
        return None  # `worktree prune` only clears stale admin files
    path = None
    for tok in rest[1:]:
        if not tok.startswith("-"):
            path = tok
            break
    if not path:
        return None
    resolved = Path(os.path.expanduser(path))
    if not resolved.is_absolute():
        resolved = root / resolved
    try:
        key = os.path.realpath(str(resolved)).rstrip("/")
    except OSError:
        key = str(resolved).rstrip("/")
    live = live_worktrees(root)
    if key in live:
        return (f"{path} is listed on live board item {live[key]} — never "
                "remove a worktree an item still depends on. Finish the item "
                "(integrate and verify) or update BOARD.json first.")
    hits = procscan.inside(key, procscan.scan(), skip=(os.getpid(), os.getppid()))
    if hits:
        return (f"{path} still has a live process inside it: "
                f"{procscan.describe(hits)}. Stop those processes (or let them "
                "finish) before removing the worktree.")
    return None


DETACHED_MSG = ("Detached shell launches are blocked. Use the Bash tool's "
                "run_in_background option so the harness tracks the process and "
                "notifies on exit; do not background with & or nohup/setsid/disown.")
DETACH_WORDS = ("nohup", "setsid", "disown")


def check_detached(cmd):
    """Deny a detached launch: `( ... ) &`, a trailing or mid-line `&` that
    backgrounds a command, or nohup/setsid/disown as a command. Quoted text is
    blanked first so `echo "a & b"` is not a launch; `&&`, `>&`, `<&`, `&>`,
    `2>&1` are not standalone `&` and pass."""
    bare = re.sub(r"'[^']*'|\"[^\"]*\"", "''", cmd)
    if re.search(r"(?<=[\s)])&(?![&>])", bare):
        return DETACHED_MSG
    for s in segments(cmd):
        words = s.lstrip("({ ").split()
        if words and words[0] in DETACH_WORDS:
            return DETACHED_MSG
    return None


def check_destructive(seg):
    tokens = seg.split()
    if "git" not in tokens:
        return None
    gi = tokens.index("git")
    rest = tokens[gi + 1:]
    if not rest:
        return None
    if rest[0] == "push" and any(t in ("-f", "--force", "--force-with-lease")
                                 for t in rest[1:]):
        return ("Force-push requested — destructive repository operations "
                "need the owner's authorization.")
    if rest[0] == "reset" and "--hard" in rest[1:]:
        return ("`git reset --hard` discards work — destructive repository "
                "operations need the owner's authorization.")
    if rest[0] == "clean" and any(t.startswith("-f") for t in rest[1:]):
        return ("`git clean -f` deletes untracked files — destructive "
                "repository operations need the owner's authorization.")
    return None


def pre(event):
    cmd = (event.get("tool_input") or {}).get("command") or ""
    start = Path(os.environ.get("CLAUDE_PROJECT_DIR") or event.get("cwd") or ".")
    root = Path(git(start, "rev-parse", "--show-toplevel") or start)

    for seg in segments(cmd):
        reason = check_git_add(seg, root)
        if reason:
            deny(reason)
    for seg in segments(cmd):
        reason = check_worktree_remove(seg, root)
        if reason:
            deny(reason)
    reason = check_detached(cmd)
    if reason:
        deny(reason)
    for seg in segments(cmd):
        reason = check_destructive(seg)
        if reason:
            ask(reason)
    sys.exit(0)


def notify(root, title, message):
    script = root / "scripts" / "notify-owner"
    if not script.is_file():
        return  # no notifier in this checkout — never a hook failure
    try:
        subprocess.run(
            [str(script), "-t", title, "-m", message],
            capture_output=True, timeout=15)
    except (OSError, subprocess.SubprocessError):
        pass  # a missing notifier must never surface as a hook failure


def branch_from_output(text):
    """Destination of the last `src -> dst` ref line git printed for the push."""
    name = ""
    for line in text.splitlines():
        m = re.search(r"\s->\s(\S+)\s*$", line)
        if m:
            name = m.group(1)
    return name.split(":")[-1].removeprefix("refs/heads/")


def pushed_branch(refs, remotes, text, cwd, root):
    """Which branch this push moved: the command's own ref, else the ref line
    git printed (the authority when the hook's cwd is another checkout), else
    the current branch of the working directory."""
    rest = [r for r in refs if not r.startswith("-")]
    if rest and rest[0] in remotes:
        rest = rest[1:]
    if rest:
        return rest[0].split(":")[-1].removeprefix("refs/heads/")
    from_output = branch_from_output(text)
    if from_output:
        return from_output
    return git(cwd, "branch", "--show-current") or git(root, "branch", "--show-current")


def post(event):
    cmd = (event.get("tool_input") or {}).get("command") or ""
    if "git" not in cmd.split() or "push" not in cmd:
        sys.exit(0)
    resp = event.get("tool_response")
    out, err, failed = "", "", False
    if isinstance(resp, dict):
        out = resp.get("stdout") or ""
        err = resp.get("stderr") or ""
        failed = bool(resp.get("isError"))
    elif isinstance(resp, str):
        out = resp
    if failed or "Everything up-to-date" in out + err:
        sys.exit(0)
    if re.search(r"rejected|non-fast-forward|error:", err + out, re.I):
        sys.exit(0)

    cwd = event.get("cwd") or "."
    root = Path(git(cwd, "rev-parse", "--show-toplevel") or cwd)
    # What did the push target? No ref (or only a remote name) = the current
    # branch; an explicit ref names it (`main`, `HEAD:main`, `feat:feat`).
    tokens = cmd.split()
    gi = tokens.index("git")
    rest = tokens[gi + 1:]
    if "push" not in rest:
        sys.exit(0)
    after = rest[rest.index("push") + 1:]
    refs = [t for t in after if not t.startswith("-")]
    remotes = git(cwd, "remote").split() or git(root, "remote").split()
    branch = pushed_branch(refs, remotes, out + "\n" + err, cwd, root)
    sha = git(cwd, "rev-parse", "--short", "HEAD") or git(root, "rev-parse", "--short", "HEAD")
    subject = git(cwd, "log", "-1", "--format=%s") or git(root, "log", "-1", "--format=%s")
    if sha:
        title = f"Pushed to {branch}" if branch else "Pushed"
        notify(root, title, f"{sha} {subject}".strip())
    sys.exit(0)


def main():
    try:
        event = json.load(sys.stdin)
    except ValueError:
        sys.exit(0)
    if event.get("hook_event_name") == "PostToolUse":
        post(event)
    else:
        pre(event)


try:
    main()
except SystemExit:
    raise
except Exception as e:  # a broken guard must not block the session
    sys.stderr.write(f"bash-guards error (passing through): {e}\n")
    sys.exit(0)
