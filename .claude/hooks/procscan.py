"""Live-process scan shared by the worktree guards (bash-guards.py, board-check.py).

A process holds a worktree when its working directory is the worktree or
below it. One pass over /proc reads every process's cwd (readlink) and
cmdline; the matching is a pure function so it can be tested with fake
entries. Linux only: where /proc is absent the scan is empty and nothing is
reported. The OpenCode twin is procsInside / scanProc in
.opencode/plugins/lead-guards/guards.ts and index.ts.
"""
import os
from pathlib import Path


def scan(proc="/proc"):
    """[(pid, cwd, cmdline)] for every process whose cwd is readable. One /proc pass."""
    out = []
    try:
        names = os.listdir(proc)
    except OSError:
        return out
    for name in names:
        if not name.isdigit():
            continue
        try:
            cwd = os.readlink(os.path.join(proc, name, "cwd"))
        except OSError:
            continue  # gone, or not ours to read
        try:
            raw = Path(proc, name, "cmdline").read_bytes()
        except OSError:
            raw = b""
        cmd = raw.replace(b"\0", b" ").decode("utf-8", "replace").strip()
        out.append((int(name), cwd, cmd or "[pid %s]" % name))
    return out


def normalize(path):
    """The comparison key for a worktree path: realpath, no trailing slash."""
    try:
        return os.path.realpath(str(path)).rstrip("/") or "/"
    except OSError:
        return str(path).rstrip("/")


def inside(path, procs, skip=()):
    """[(pid, cmdline)] of the processes whose cwd is path or below it.

    skip holds pids to ignore (the hook's own process and its parent)."""
    key = normalize(path)
    prefix = key if key == "/" else key + "/"
    hits = []
    for pid, cwd, cmd in procs:
        if pid in skip:
            continue
        c = cwd.rstrip("/")
        if c == key or c.startswith(prefix):
            hits.append((pid, cmd))
    return hits


def describe(hits):
    """'pid 123 (cmd); pid 456 (cmd)' for a refusal message."""
    return "; ".join("pid %d (%s)" % (pid, cmd) for pid, cmd in hits)
