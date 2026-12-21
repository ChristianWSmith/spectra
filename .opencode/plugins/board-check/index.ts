// Server plugin: the OpenCode counterpart of `.claude/hooks/board-check.py`.
//
// Claude Code has a Stop hook that can veto a turn end and hand the model its
// reason within the same turn. OpenCode V2 has no turn-end hook — the session
// hooks (`prompt`, `context`, `tool.*`, …) never intercept going idle — so
// this plugin drives the check from the session execution lifecycle instead:
//
//   session.execution.succeeded (top-level session of THIS location)
//     → run the same board checks as the Claude hook (./board.ts)
//     → push the reason back with ctx.session.synthetic(...)
//       (a harness-authored inbox item that wakes the session)
//
// Signals, verified live against OpenCode v2.5.1: `session.idle` and
// `session.status` exist in the event schema but are NOT published to
// `ctx.event.subscribe`; `session.execution.{started,succeeded,failed,
// interrupted}` always are, and `succeeded` lands when the assistant's
// message completes — the turn end. End signals are deduped by pairing them
// with `started` (a second end for the same run, should a future version
// publish idle as well, is ignored), and failed/interrupted runs only close
// the pair — a user abort is not a board problem.
//
// Deliberate differences from the Claude hook, mirrored in README.md:
// - the nudge arrives as a new message/turn, not a block inside the same turn;
// - only TOP-LEVEL sessions of THIS location are checked. Events carry no
//   `location`, so the filter resolves each session through
//   `Session.Info.location.directory` and `Session.Info.parentID` (Claude's
//   Stop hook fires on the main agent only; other projects sharing the
//   background service are never touched);
// - `stop_hook_active` (nudge once per turn) becomes a per-session nudge
//   cycle: after a nudge, the end of the nudge's own run is skipped, so a
//   nudge can never re-trigger itself — the next fresh check happens on a
//   turn started by something else (owner prompt, subagent report);
// - `background_tasks` (in-flight subagents) becomes: child sessions of this
//   session currently between `session.execution.started` and its end event.

import { createHash } from "node:crypto"
import { existsSync, readFileSync, appendFileSync, readdirSync, readlinkSync, realpathSync, statSync, writeFileSync } from "node:fs"
import { isAbsolute, join } from "node:path"
import { spawnSync } from "node:child_process"

import { Plugin } from "@opencode/plugin"

import {
  BOARD,
  DOC,
  OWNER_MARK,
  OWNER_TITLE,
  RECONCILE_FILE,
  STATE_FILE,
  boardRevision,
  boardState,
  checkBoard,
  liveFromRecord,
  nudgeText,
  ownerFailureProblem,
  ownerPushPlan,
  ownerQuestions,
} from "./board.ts"
import type { BoardItem } from "./board.ts"
import { procsInside } from "../lead-guards/guards.ts"

/** Same contract as the Python hook's git(): "" on any failure. */
function git(cwd: string, ...args: string[]): string {
  try {
    const r = spawnSync("git", ["-C", cwd, ...args], { encoding: "utf8", timeout: 10_000 })
    if (r.error || r.status !== 0) return ""
    return r.stdout.trim()
  } catch {
    return ""
  }
}

/**
 * Push each owner question not yet pushed through scripts/notify-owner -p high
 * (port of board-check.py `sync_owner_pushes`). Returns the questions whose push
 * failed; the marker under the git common dir keeps the pushed ones.
 */
function syncOwnerPushes(root: string, boardText: string): string[] {
  let items: BoardItem[]
  try {
    items = JSON.parse(boardText) as BoardItem[]
  } catch {
    return [] // an invalid board is reported by checkBoard, not here
  }
  if (!Array.isArray(items)) return []
  const commonDir = git(root, "rev-parse", "--git-common-dir")
  const mark = commonDir ? join(root, commonDir, OWNER_MARK) : null
  let pushed: string[] = []
  if (mark && existsSync(mark)) {
    try {
      const parsed: unknown = JSON.parse(readFileSync(mark, "utf8"))
      if (Array.isArray(parsed)) pushed = parsed.filter((q): q is string => typeof q === "string")
    } catch {
      pushed = []
    }
  }
  const { push, keep } = ownerPushPlan(ownerQuestions(items), pushed)
  const failed: string[] = []
  const notifier = join(root, "scripts", "notify-owner")
  for (const text of push) {
    let ok = false
    try {
      const r = spawnSync(notifier, ["-t", OWNER_TITLE, "-p", "high", "-m", text.slice("owner:".length).trim()], {
        timeout: 20_000,
        stdio: "ignore",
      })
      ok = !r.error && r.status === 0
    } catch {
      ok = false
    }
    if (ok) keep.push(text)
    else failed.push(text)
  }
  if (mark) {
    try {
      writeFileSync(mark, JSON.stringify(keep))
    } catch {
      /* an unwritable marker only means the next turn pushes again */
    }
  }
  return failed
}

/** Same as git() but only the exit status: true when the command exits 0. */
function gitOk(cwd: string, ...args: string[]): boolean {
  try {
    const r = spawnSync("git", ["-C", cwd, ...args], { encoding: "utf8", timeout: 10_000 })
    return !r.error && r.status === 0
  } catch {
    return false
  }
}

/** Same as Python's os.path.isdir(): an existing directory, not a file. */
/** One /proc pass: every readable process's pid, cwd (readlink) and command line. Linux only; [] elsewhere. */
function scanProcs(): Array<{ pid: number; cwd: string; cmd: string }> {
  let names: string[] = []
  try {
    names = readdirSync("/proc")
  } catch {
    return []
  }
  const out: Array<{ pid: number; cwd: string; cmd: string }> = []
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

/** Realpath-normalized worktree key, as lead-guards/guards.ts procsInside expects. */
function procKey(p: string): string {
  try {
    return realpathSync(p).replace(/\/+$/, "") || "/"
  } catch {
    return p.replace(/\/+$/, "") || "/"
  }
}

function isDir(p: string): boolean {
  try {
    return statSync(p).isDirectory()
  } catch {
    return false
  }
}

/** A JSON object read from path, or undefined when absent or unreadable. */
function readJsonFile(path: string): unknown {
  try {
    return JSON.parse(readFileSync(path, "utf8"))
  } catch {
    return undefined
  }
}

/**
 * The ids the latest reconcile record lists as live (port of board-check.py
 * `live_ids`): the record counts only at the current board revision, computed
 * from board-state.json and the sha256 of BOARD.json's bytes.
 */
function liveIdsFor(root: string, boardPath: string): string[] {
  let raw: Buffer
  try {
    raw = readFileSync(boardPath)
  } catch {
    return []
  }
  const common = git(root, "rev-parse", "--git-common-dir")
  if (common === "") return []
  const dir = isAbsolute(common) ? common : join(root, common)
  const sha = createHash("sha256").update(raw).digest("hex")
  const revision = boardRevision(readJsonFile(join(dir, STATE_FILE)), sha)
  return liveFromRecord(readJsonFile(join(dir, RECONCILE_FILE)), revision)
}

function gitRoot(cwd: string): string {
  return git(cwd, "rev-parse", "--show-toplevel") || cwd
}

function norm(p: string): string {
  try {
    return realpathSync(p).replace(/\/+$/, "")
  } catch {
    return p.replace(/\/+$/, "")
  }
}

function worktreePaths(root: string): string[] {
  return git(root, "worktree", "list", "--porcelain")
    .split("\n")
    .filter((l) => l.startsWith("worktree "))
    .map((l) => l.slice("worktree ".length))
}

/**
 * The session-start context — the same text the Claude SessionStart hook
 * injects: branch/HEAD, session-file state with a board summary, worktree
 * state, and the resume/discard ask when a previous session's files exist.
 * Also keeps both names in .git/info/exclude (the startup ritual).
 */
function startupContext(locationDir: string): string {
  const root = gitRoot(locationDir)

  // Startup ritual: both session-file names live in .git/info/exclude.
  const excludeRel = git(locationDir, "rev-parse", "--git-path", "info/exclude")
  if (excludeRel) {
    const excludePath = excludeRel.startsWith("/") ? excludeRel : join(locationDir, excludeRel)
    try {
      const current = readFileSync(excludePath, "utf8")
      const missing = [BOARD, DOC].filter((n) => !current.split("\n").includes(n))
      if (missing.length > 0) appendFileSync(excludePath, missing.map((n) => n + "\n").join(""))
    } catch {
      /* no exclude file — board-check still catches an actual git add */
    }
  }

  const branch = git(locationDir, "branch", "--show-current") || "(detached)"
  const head = git(locationDir, "rev-parse", "--short", "HEAD") || "unknown"
  const lines = [
    "[session start] repository state (session-start hook):",
    `- Branch: ${branch} · HEAD: ${head} — your session's starting branch and the default integration target for delegated work.`,
  ]

  const boardPath = join(root, BOARD)
  let boardExists = existsSync(boardPath)
  let boardText: string | null = null
  if (boardExists) {
    try {
      boardText = readFileSync(boardPath, "utf8")
    } catch {
      boardExists = false
    }
  }
  const docExists = existsSync(join(root, DOC))
  const state = boardState(boardExists, boardText)

  if (state.line === null && !docExists) {
    lines.push(`- ${BOARD} and ${DOC}: absent — continue with a normal startup ritual.`)
    return lines.join("\n")
  }

  if (state.line === null) {
    lines.push(
      `- ${BOARD}: absent while ${DOC} exists — on resume, create ${BOARD} ([]) next to it and move any queue and worktree entries there.`,
    )
  } else {
    lines.push(`- ${BOARD}: ${state.line}`)
  }
  lines.push(`- ${DOC}: ${docExists ? "present" : "absent"}`)
  lines.push(`- Both session files are git-ignored and guarded against \`git add\` — never add them.`)

  const others = worktreePaths(root).filter((p) => norm(p) !== norm(root))
  if (others.length > 0) {
    const live = new Set(state.liveWorktrees.map(norm))
    const stale = others.filter((p) => !live.has(norm(p)))
    let line = "- Worktrees on disk: " + others.join("; ")
    if (state.line !== null) {
      line +=
        stale.length > 0
          ? ` · NOT on any live board item (stale — retire them): ${stale.join("; ")}`
          : " (all on live board items)"
    }
    lines.push(line)
  } else {
    lines.push("- Worktrees on disk: none beyond the main checkout.")
  }

  const shown = [...new Set([...others, ...state.liveWorktrees])].sort()
  lines.push(
    "",
    `A previous session's ${BOARD} / ${DOC} exists. BEFORE ANY OTHER WORK, ask the owner: resume the previous session, or discard it?`,
    `- Resume → read ${BOARD} and ${DOC} and catch up (board state, live items, their worktrees) before doing anything else.`,
    `- Discard → delete ${BOARD} and ${DOC}, then retire the previous session's worktrees (${
      shown.length > 0 ? shown.join("; ") : "none"
    }): verify each one's content is in the starting branch first (two-dot tree diff or \`git cherry\`); if one holds unmerged or uncommitted work, report it instead of deleting. Then continue with a normal startup ritual.`,
  )
  return lines.join("\n")
}

interface SessionFacts {
  parent: string | null
  directory: string
}

export default Plugin.define({
  id: "board-check",
  async setup(ctx) {
    const locationDir = ctx.location.directory
    const controller = new AbortController()

    /** Sessions mid-execution anywhere on the server (children are filtered). */
    const executing = new Set<string>()
    /** sessionID → parentID + location, fetched once (immutable per session). */
    const sessions = new Map<string, SessionFacts | null>()
    /** sessionID → run pairing: a run started, or the last run already ended. */
    const runState = new Map<string, "open" | "closed">()
    /**
     * The stop_hook_active counterpart: sessionID → nudge cycle state.
     * "awaiting" = nudged, the wake-run has not started yet;
     * "ran"     = the wake-run started; its end is skipped, then cleared.
     */
    const nudgeCycle = new Map<string, "awaiting" | "ran">()

    const sessionFacts = async (sessionID: string): Promise<SessionFacts | null> => {
      const hit = sessions.get(sessionID)
      if (hit !== undefined) return hit
      try {
        const session = await ctx.session.get({ sessionID })
        const facts: SessionFacts = {
          parent: session.parentID ?? null,
          directory: session.location?.directory ?? "",
        }
        sessions.set(sessionID, facts)
        return facts
      } catch {
        return null // deleted or unreadable — not cached, so a transient failure retries
      }
    }

    /** The board check itself — only reached for a top-level session here. */
    const checkAndNudge = async (sessionID: string): Promise<void> => {
      const root = gitRoot(locationDir)
      const boardPath = join(root, BOARD)
      const docPath = join(root, DOC)
      let boardExists = existsSync(boardPath)
      const docExists = existsSync(docPath)
      const tracked = git(root, "ls-files", "--", BOARD, DOC)
        .split(/\s+/)
        .filter(Boolean)
      let boardText: string | null = null
      if (boardExists) {
        try {
          boardText = readFileSync(boardPath, "utf8")
        } catch {
          boardExists = false // vanished between exists and read
        }
      }

      let inFlight = 0
      for (const id of executing) {
        if (id === sessionID) continue
        if ((await sessionFacts(id))?.parent === sessionID) inFlight++
      }

      const ownerFailed = boardText === null ? [] : syncOwnerPushes(root, boardText)

      const mainCheckout = worktreePaths(root)[0]
      const result = checkBoard({
        tracked,
        boardExists,
        docExists,
        boardText,
        inFlight,
        worktreeExists: isDir,
        mainBranch: mainCheckout ? git(mainCheckout, "branch", "--show-current") : "",
        worktreeUnmerged: (worktree, base) => {
          const head = git(worktree, "rev-parse", "HEAD")
          return head !== "" && !gitOk(root, "merge-base", "--is-ancestor", head, base)
        },
        worktreeHead: (worktree) => git(worktree, "rev-parse", "HEAD"),
        liveIds: boardExists ? liveIdsFor(root, boardPath) : [],
        // One /proc scan, taken only when a done or queued worktree is asked about.
        procsIn: (() => {
          let procs: ReturnType<typeof scanProcs> | null = null
          return (worktree: string) => {
            procs ??= scanProcs()
            return procsInside(procKey(worktree), procs, [process.pid, process.ppid])
          }
        })(),
      })
      if (ownerFailed.length > 0) result.problems.push(ownerFailureProblem(ownerFailed))
      if (result.problems.length === 0) {
        if (result.notes.length > 0) console.log(`[board-check] ${result.notes.join(" | ")}`)
        return
      }

      nudgeCycle.set(sessionID, "awaiting")
      try {
        await ctx.session.synthetic({ sessionID, text: nudgeText(result) })
        console.log(`[board-check] nudged ${sessionID}: ${result.problems.join(" | ")}`)
      } catch (e) {
        nudgeCycle.delete(sessionID) // no message went out — allow a later check
        console.error(`[board-check] synthetic failed for ${sessionID}:`, e)
      }
    }

    /** One execution-lifecycle event: pairing, scope, cycle, then the check. */
    const onExecutionEvent = async (kind: "started" | "succeeded" | "failed" | "interrupted", sessionID: string): Promise<void> => {
      if (kind === "started") {
        executing.add(sessionID)
        runState.set(sessionID, "open")
        if (nudgeCycle.get(sessionID) === "awaiting") nudgeCycle.set(sessionID, "ran")
        return
      }

      executing.delete(sessionID)
      if (runState.get(sessionID) === "closed") return // duplicate end for one run
      runState.set(sessionID, "closed")
      if (kind !== "succeeded") return // abort/error closes the pair, no check

      const cycle = nudgeCycle.get(sessionID)
      if (cycle === "ran") {
        nudgeCycle.delete(sessionID) // the nudge's own run just ended — skip it
        return
      }
      if (cycle === "awaiting") return // nudge pending, its wake has not run yet

      const facts = await sessionFacts(sessionID)
      if (!facts) return
      if (facts.directory !== locationDir) return // another project on this server
      if (facts.parent !== null) return // subagent children never manage the board
      await checkAndNudge(sessionID)
    }

    // Startup context: injected once, into the first prompt of a fresh
    // top-level session of this location (the Claude SessionStart hook's
    // counterpart — see startupContext above for the text).
    const injected = new Set<string>()
    const promptRegistration = await ctx.session.hook("prompt", async (event) => {
      const sid = event.sessionID
      if (injected.has(sid)) return
      try {
        const facts = await sessionFacts(sid)
        if (!facts || facts.parent !== null || facts.directory !== locationDir) {
          injected.add(sid) // children and foreign sessions never get it
          return
        }
        if ((event.prompt.files?.length ?? 0) > 0) {
          injected.add(sid) // attachment mention offsets would shift; skip rather than corrupt
          return
        }
        const prior = await ctx.session.context({ sessionID: sid })
        if (prior.length > 0) {
          injected.add(sid) // not a fresh session (plugin reload / continued session)
          return
        }
        event.prompt.text = startupContext(locationDir) + "\n\n" + event.prompt.text
        injected.add(sid)
      } catch (e) {
        // not marked — a transient failure retries on the next prompt
        console.error("[board-check] startup context skipped:", e)
      }
    })

    let disposed = false
    void (async () => {
      try {
        for await (const ev of ctx.event.subscribe({
          types: [
            "session.execution.started",
            "session.execution.succeeded",
            "session.execution.failed",
            "session.execution.interrupted",
          ],
          signal: controller.signal,
        })) {
          await onExecutionEvent(ev.type.replace("session.execution.", "") as "started" | "succeeded" | "failed" | "interrupted", ev.data.sessionID)
        }
      } catch (e) {
        if (!disposed) console.error("[board-check] event stream ended:", e)
      }
    })()

    console.log(`[board-check] loaded: watching ${BOARD} for ${locationDir}`)
    return () => {
      disposed = true
      controller.abort()
      void promptRegistration.dispose()
    }
  },
})
