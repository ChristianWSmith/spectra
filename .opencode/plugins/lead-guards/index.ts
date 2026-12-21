// Server plugin: the OpenCode counterpart of `.claude/hooks/dispatch-gate.py`
// and `.claude/hooks/bash-guards.py`, plus the push notification
// (Claude's PostToolUse half of bash-guards.py).
//
// 1. Dispatch gate — `tool.execute.before` on `subagent`: every NEW dispatch
//    (no sessionID; continuations pass untouched) executes with an absolute
//    `DEADLINE (wall clock): …` line appended — computed from the brief's
//    `BUDGET:` marker, or defaulted by agent — and a `work in <path>` that
//    names a missing path gets a warning appended (OpenCode's tool hook
//    replaces input but cannot deny; the Claude hook blocks instead).
// 2. Bash guards — `permission.evaluate` on `shell`: explicit adds of the
//    session files, removals of live-board worktrees, and removals of
//    worktrees with a live process inside them are denied;
//    force-push / reset --hard / clean -f ask the owner. The hook runs for
//    allow and ask decisions, so it can flip either to deny/ask with a reason.
// 3. Push notification — `tool.execute.after` on `shell`: a successful push
//    sends the owner a phone notification naming the branch that moved, with
//    the pushed SHA and subject (fire-and-forget; a missing notifier, or a
//    machine without SPECTRA_NTFY_TOPIC, is silent).

import { existsSync, readFileSync, readdirSync, readlinkSync, realpathSync } from "node:fs"
import { homedir } from "node:os"
import { isAbsolute, join } from "node:path"
import { spawnSync } from "node:child_process"

import { Plugin } from "@opencode/plugin"

import { BOARD, bashDecision, gateDispatch, procsInside, pushNotification } from "./guards.ts"
import type { Proc } from "./guards.ts"

/** Same contract as the Claude hooks' git(): "" on any failure. */
function git(cwd: string, ...args: string[]): string {
  try {
    const r = spawnSync("git", ["-C", cwd, ...args], { encoding: "utf8", timeout: 10_000 })
    if (r.error || r.status !== 0) return ""
    return r.stdout.trim()
  } catch {
    return ""
  }
}

function gitRoot(cwd: string): string {
  return git(cwd, "rev-parse", "--show-toplevel") || cwd
}

function expanduser(p: string): string {
  if (p === "~") return homedir()
  if (p.startsWith("~/")) return join(homedir(), p.slice(2))
  return p
}

/** The one path normalization: ~-expand, root-relative when relative, realpath. */
function makeResolvePath(root: string): (token: string) => string {
  return (token) => {
    const expanded = expanduser(token)
    const abs = isAbsolute(expanded) ? expanded : join(root, expanded)
    try {
      return realpathSync(abs)
    } catch {
      return abs // not on disk (e.g. an already-removed worktree) — raw absolute
    }
  }
}

/** Live (queued/running) board items by their normalized worktree path. */
function liveWorktrees(root: string): Record<string, string> {
  const resolve = makeResolvePath(root)
  try {
    const items: unknown = JSON.parse(readFileSync(join(root, BOARD), "utf8"))
    if (!Array.isArray(items)) return {}
    const out: Record<string, string> = {}
    for (const item of items) {
      if (
        item &&
        typeof item === "object" &&
        (item as { status?: unknown }).status !== "done" &&
        typeof (item as { worktree?: unknown }).worktree === "string"
      ) {
        const rec = item as { id?: unknown; worktree: string }
        out[resolve(rec.worktree)] = String(rec.id ?? "?")
      }
    }
    return out
  } catch {
    return {} // no board (or invalid) — nothing is protected, git's own errors still apply
  }
}

/** One /proc pass: every readable process's pid, cwd (readlink) and command line. Linux only; [] elsewhere. */
function scanProcs(): Proc[] {
  let names: string[] = []
  try {
    names = readdirSync("/proc")
  } catch {
    return []
  }
  const out: Proc[] = []
  for (const name of names) {
    if (!/^\d+$/.test(name)) continue
    let cwd: string
    try {
      cwd = readlinkSync(`/proc/${name}/cwd`)
    } catch {
      continue // gone, or not ours to read
    }
    let cmd = ""
    try {
      cmd = readFileSync(`/proc/${name}/cmdline`, "utf8").replace(/\0/g, " ").trim()
    } catch {
      /* no cmdline: keep the pid only */
    }
    out.push({ pid: Number(name), cwd, cmd: cmd || `[pid ${name}]` })
  }
  return out
}

export default Plugin.define({
  id: "lead-guards",
  async setup(ctx) {
    const locationDir = ctx.location.directory

    // 1. Dispatch gate: every new subagent dispatch carries a deadline.
    await ctx.tool.hook("execute.before", (event) => {
      if (event.tool !== "subagent") return
      const input = event.input
      if (!input || typeof input !== "object" || Array.isArray(input)) return
      const rec = input as Record<string, unknown>
      if (typeof rec.prompt !== "string") return
      const root = gitRoot(locationDir)
      const gated = gateDispatch(rec, {
        now: new Date(),
        resolvePath: makeResolvePath(root),
        exists: existsSync,
      })
      if (gated !== rec.prompt) event.input = { ...rec, prompt: gated }
    })

    // 2. Bash guards: deny session-file adds and live-worktree removals,
    //    ask on destructive operations; a worktree with a live process inside
    //    it cannot be removed.
    await ctx.permission.hook("evaluate", (event) => {
      if (event.action !== "shell") return
      const cmd = event.resources.map(String).join(" ")
      const root = gitRoot(locationDir)
      const decision = bashDecision(cmd, {
        liveWorktrees: liveWorktrees(root),
        resolvePath: makeResolvePath(root),
        procsIn: (path) => procsInside(path, scanProcs(), [process.pid, process.ppid]),
      })
      if (decision.decision === "allow") return
      event.effect = decision.decision
      if (decision.reason) event.message = decision.reason
    })

    // 3. Push notification: a successful push notifies with the branch it moved.
    await ctx.tool.hook("execute.after", (event) => {
      if (event.tool !== "shell" || event.status !== "completed") return
      const input = event.input
      if (!input || typeof input !== "object") return
      const cmd = String((input as Record<string, unknown>).command ?? "")
      if (!cmd) return
      const result = event.result as { content?: Array<{ type?: string; text?: string }> }
      const output = (result?.content ?? [])
        .filter((p) => p.type === "text")
        .map((p) => p.text ?? "")
        .join("\n")
      const root = gitRoot(locationDir)
      const rec = input as Record<string, unknown>
      const cwd = typeof rec.workdir === "string" && rec.workdir ? rec.workdir : root
      // The push ran in the shell's working directory; the plugin's own
      // location may be another checkout, so resolve there first.
      const at = (...args: string[]): string => git(cwd, ...args) || git(root, ...args)
      const note = pushNotification({
        cmd,
        branch: at("branch", "--show-current"),
        output,
        remotes: at("remote").split(/\s+/).filter(Boolean),
        sha: at("rev-parse", "--short", "HEAD"),
        subject: at("log", "-1", "--format=%s"),
      })
      if (!note) return
      const notifier = join(root, "scripts", "notify-owner")
      if (!existsSync(notifier)) return
      try {
        const child = spawnSync(notifier, ["-t", note.title, "-m", note.message], {
          timeout: 15_000,
          stdio: "ignore",
        })
        void child
      } catch {
        /* a missing notifier must never surface as a hook failure */
      }
    })

    // 4. Question notification: any question put to the owner pings the phone,
    //    so a waiting question is never silent (counterpart of the Claude
    //    PreToolUse hook on AskUserQuestion in .claude/settings.json).
    await ctx.tool.hook("execute.before", (event) => {
      if (event.tool !== "question" && event.tool !== "AskUserQuestion") return
      const root = gitRoot(locationDir)
      const notifier = join(root, "scripts", "notify-owner")
      if (!existsSync(notifier)) return
      try {
        spawnSync(
          notifier,
          ["-t", "Spectra: question waiting", "-m", "The lead has a question for you in the session.", "-p", "high"],
          { timeout: 15_000, stdio: "ignore" },
        )
      } catch {
        /* a missing notifier must never surface as a hook failure */
      }
    })

    console.log(`[lead-guards] loaded: dispatch gate + bash guards + push notify + question notify for ${locationDir}`)
  },
})
