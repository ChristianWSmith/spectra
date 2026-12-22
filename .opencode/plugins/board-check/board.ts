/**
 * Pure board-check core — port of `.claude/hooks/board-check.py`'s decision
 * logic for the OpenCode harness. No OpenCode imports, no filesystem access;
 * unit-tested by `board.test.ts` (`node --test`).
 *
 * Returns the problems to send back to the session (empty = pass), in the
 * same order and wording as the Claude hook, so the lead reads the same
 * reason on either harness.
 */

export const BOARD = "BOARD.json"
export const DOC = "WORKING-DOC.md"
/** Board revision state, under the git common dir: {"revision": R, "sha256": H}. */
export const STATE_FILE = "board-state.json"
/** Reconcile record, under the git common dir: {"seq": N, "revision": R, "live": [ids]}. */
export const RECONCILE_FILE = "board-reconcile.json"

const STATUSES = ["queued", "running", "returned", "done"] as const

export interface BoardItem {
  id?: unknown
  status?: unknown
  blocked_by?: unknown
  [key: string]: unknown
}

export interface CheckInput {
  /** `git ls-files -- BOARD.json WORKING-DOC.md`, split into names. */
  tracked: string[]
  boardExists: boolean
  docExists: boolean
  /** BOARD.json's text when it exists, else null. */
  boardText: string | null
  /** Subagent (child) sessions currently in flight for this session. */
  inFlight: number
  /**
   * Does a declared worktree path still exist on disk? Supplied by the host
   * (`index.ts`), because this module stays filesystem-free by contract.
   */
  worktreeExists: (path: string) => boolean
  /**
   * The integration branch: the one checked out in the main checkout ("" when
   * it cannot be determined). Supplied by the host, like worktreeExists.
   */
  mainBranch: string
  /**
   * Does the worktree's HEAD have commits that are not an ancestor of `base`?
   * Supplied by the host (read-only git). Only asked for existing worktrees.
   */
  worktreeUnmerged: (worktree: string, base: string) => boolean
  /**
   * The HEAD commit of a worktree ("" when unreadable). Supplied by the host
   * (read-only git), like worktreeUnmerged. Only asked for existing worktrees.
   */
  worktreeHead: (worktree: string) => string
  /**
   * Ids the latest reconcile record lists as live (see liveFromRecord). Empty
   * when there is no record or it is for an older board revision, so every
   * running item with an agent is then stalled.
   */
  liveIds: string[]
  /**
   * Live processes whose working directory is inside the given worktree, as
   * (pid, command line). Supplied by the host from one /proc scan (guards.ts
   * procsInside); a host that cannot scan returns [].
   */
  procsIn: (worktree: string) => Array<{ pid: number; cmd: string }>
}

export interface CheckResult {
  problems: string[]
  /** Non-blocking notes (e.g. unverified integration); they never block the turn. */
  notes: string[]
  /**
   * True when the final queue checks ran. Only that block appends
   * "Update BOARD.json before ending the turn." — the Claude hook's early
   * blocks (tracked files, missing board, invalid board) carry no suffix.
   */
  queueChecked: boolean
}

/** Closest cheap equivalent of Python's repr() for the error messages. */
function repr(value: unknown): string {
  if (value === null || value === undefined) return "None"
  if (typeof value === "string") return `'${value}'`
  if (typeof value === "number" || typeof value === "boolean") return String(value)
  try {
    return JSON.stringify(value) ?? String(value)
  } catch {
    return String(value)
  }
}

/** Port of board-check.py's check_shape(): first schema error, or null. */
export function checkShape(items: unknown): string | null {
  if (!Array.isArray(items)) return "the top level must be a list of items"
  const seen = new Set<string>()
  for (const item of items) {
    if (typeof item !== "object" || item === null || typeof (item as BoardItem).id !== "string") {
      return `every item needs a string id: ${repr(item)}`
    }
    const name = (item as BoardItem).id as string
    if (seen.has(name)) return `duplicate id ${name}`
    seen.add(name)
    const status = (item as BoardItem).status
    if (!(STATUSES as readonly unknown[]).includes(status)) {
      return `${name} has status ${repr(status)}; use queued, running, returned or done`
    }
    // Python's item.get("blocked_by", []): absent means [], null is an error.
    const blockers = Object.hasOwn(item, "blocked_by") ? (item as BoardItem).blocked_by : []
    if (!Array.isArray(blockers) || !blockers.every((b) => typeof b === "string")) {
      return `${name}: blocked_by must be a list of strings`
    }
  }
  return null
}

/**
 * The current board revision (port of board-check.py `board_revision`): the
 * revision recorded in board-state.json, plus 1 when BOARD.json's sha256 is
 * not the recorded one (a write that bypassed scripts/board).
 */
export function boardRevision(state: unknown, boardSha256: string): number {
  const s = typeof state === "object" && state !== null ? (state as Record<string, unknown>) : {}
  const rev = typeof s.revision === "number" && Number.isInteger(s.revision) ? s.revision : 0
  return s.sha256 === boardSha256 ? rev : rev + 1
}

/**
 * The ids a reconcile record lists as live, only when the record was written at
 * `revision` (port of board-check.py `live_ids`). Any other record, or a malformed
 * one, lists nothing.
 */
export function liveFromRecord(record: unknown, revision: number): string[] {
  if (typeof record !== "object" || record === null) return []
  const r = record as Record<string, unknown>
  if (r.revision !== revision) return []
  if (!Array.isArray(r.live) || !r.live.every((x) => typeof x === "string")) return []
  return r.live as string[]
}

/** A non-empty string: an agent id or worktree path that is actually set. */
function hasText(value: unknown): boolean {
  return typeof value === "string" && value !== ""
}

function onOwner(item: BoardItem): boolean {
  return (
    Array.isArray(item.blocked_by) &&
    item.blocked_by.some((b) => typeof b === "string" && b.startsWith("owner:"))
  )
}

/** Port of board-check.py's checks after the board file is read. */
export function checkBoard(input: CheckInput): CheckResult {
  const problems: string[] = []

  if (input.tracked.length > 0) {
    const names = input.tracked.join(" ")
    problems.push(
      `${names} must stay untracked. Run \`git rm --cached ${names}\` (this keeps the files on disk) and add the names to .git/info/exclude.`,
    )
  }

  if (!input.boardExists) {
    if (input.docExists) {
      problems.push(
        `${DOC} exists but ${BOARD} does not. Create ${BOARD} next to it and move any queue and worktree entries there (use [] if there are none).`,
      )
    }
    return { problems, notes: [], queueChecked: false }
  }

  let items: unknown
  let error: string | null = null
  try {
    items = JSON.parse(input.boardText ?? "")
    error = checkShape(items)
  } catch (e) {
    error = e instanceof Error ? e.message : String(e)
  }
  if (error) {
    problems.push(`${BOARD} is invalid: ${error}. Fix it, then re-check the board.`)
    return { problems, notes: [], queueChecked: false }
  }

  const list = items as BoardItem[]
  const openIds = new Set(list.filter((i) => i.status !== "done").map((i) => i.id as string))
  const queued = list.filter((i) => i.status === "queued")
  const running = list.filter((i) => i.status === "running")

  const ready = queued.filter(
    (i) =>
      !onOwner(i) &&
      !(Array.isArray(i.blocked_by) && i.blocked_by.some((b) => openIds.has(b as string))),
  )

  // Handed-back work is lead-owned: the worker has finished, so nothing is
  // running, and integration must begin before the turn ends. Integration
  // starts when the item moves to status=running stage=integrate.
  const returned = list.filter((i) => i.status === "returned")
  if (returned.length > 0) {
    problems.push(
      "Handed back but not integrated: " +
        returned.map((i) => i.id).join(", ") +
        ". Begin integration now: run `scripts/board set <id> status=running " +
        "stage=integrate agent=<id>` (running needs an agent id), then merge the branch, run the scoped verification, " +
        "and integrate or send it back.",
    )
  }

  // Integration in progress but not landed: an item at stage=integrate whose
  // worktree branch still has commits the integration branch lacks. Checked
  // against git's own ancestry (read-only), so a merged branch never trips it.
  // A LIVE integrator (status=running with an agent set) is mid-merge by design,
  // so it is exempt; running with no agent is an orphan (caught elsewhere) and
  // queued or returned at integrate still blocks.
  const landing = list.filter(
    (i) =>
      (i.status === "queued" || i.status === "running") &&
      i.stage === "integrate" &&
      typeof i.worktree === "string" &&
      i.worktree !== "" &&
      input.worktreeExists(i.worktree) &&
      !(i.status === "running" && hasText(i.agent)),
  )
  const base = input.mainBranch
  const unmerged = base === "" ? [] : landing.filter((i) => input.worktreeUnmerged(i.worktree as string, base))
  if (unmerged.length > 0) {
    problems.push(
      "Integration not merged: " +
        unmerged.map((i) => i.id).join(", ") +
        ". Each is at stage=integrate but its worktree branch has commits " +
        "the integration branch does not have. Merge the branch, run the scoped " +
        "verification, then mark it done; or send it back to its worker with " +
        "`scripts/board set <id> status=running stage=implement`.",
    )
  }

  if (ready.length > 0) {
    problems.push(
      "Unblocked but not launched: " +
        ready.map((i) => i.id).join(", ") +
        ". Launch each one now and mark it running. If one really is blocked, " +
        "record the blocking item id or 'owner: <question>' in blocked_by.",
    )
  }
  // Direction A — a RUNNING item is stale only when the worktree it DECLARES
  // is gone from disk. The worktree is the recovery record (README), so
  // "retired the worktree but never marked the item done" is provable, and a
  // paused agent's still-existing worktree can never false-positive.
  //
  // The previous rule compared counts (`running.length > input.inFlight`) and
  // was wrong: `inFlight` counts child sessions MID-TURN, while `running`
  // means dispatched-not-yet-reported-done. A subagent that returns a progress
  // prompt and then waits on a long background command is BETWEEN turns — it
  // is dropped from the in-flight set and stops counting while its work is
  // very much in progress (observed live: 3 modified files plus a `go test`
  // process still running, nudged as "0 subagent(s) in flight"). The two
  // counts can never be reconciled from the API — measured, do not restore
  // the comparison:
  //   1. `opencode api get /api/session` still lists child sessions hours
  //      after their agents finished — sessions are NOT removed on
  //      completion, so "the session exists" is not a completion signal;
  //   2. every one of those sessions — finished or live — reports
  //      `outcome: "succeeded"` — `outcome` is per-turn, not per-task;
  //   3. `Session.Info` exposes no task-completion field at all
  //      (`id, parentID, fork, projectID, agent, model, cost, tokens,
  //      outcome, time, title, subpath, metadata, permissions, revert,
  //      location`), and `time.idle`/`updated` look identical for a paused
  //      and a finished agent.
  // An item with NO `worktree` field (lead-owned work, e.g. a battery the
  // lead runs itself with no subagent) is deliberately never nudged by this
  // direction: the plugin cannot observe lead-owned work — no subagent, no
  // worktree — and the session-start summary reports board state anyway.
  const staleRunning = running.filter(
    (i) => typeof i.worktree === "string" && !input.worktreeExists(i.worktree as string),
  )
  if (staleRunning.length > 0) {
    problems.push(
      `${staleRunning.map((i) => i.id).join(", ")} marked running but their worktree is gone. ` +
        "If the work is integrated and verified, mark it done — otherwise the worktree is the recovery record and should exist.",
    )
  }
  // Orphan — a running item with no agent id has nothing that can be waiting on
  // it: no subagent to report back. A worktree alone does not make it live
  // (running needs a live owner), so it is reported here too. The count check
  // below cannot see it (it counts subagents, not items).
  const orphans = running.filter((i) => !hasText(i.agent))
  if (orphans.length > 0) {
    problems.push(
      `Orphaned running item(s): ${orphans.map((i) => i.id).join(", ")}. Each is marked running ` +
        "with no agent, so nothing can be waiting on it. Re-link it (set " +
        "agent=<id>) if the work is live, or mark it: " +
        "`scripts/board returned <id>` if a worker handed back, `scripts/board " +
        "done <id>` if integrated, `scripts/board set <id> status=queued` if it " +
        "never started.",
    )
  }
  // Stall — a running item with an agent is stalled unless the latest reconcile
  // record (written at the current board revision) lists it as live. Items with
  // no agent are the orphan check's, not counted here.
  const stalled = running.filter(
    (i) => hasText(i.agent) && !input.liveIds.includes(i.id as string),
  )
  if (stalled.length > 0) {
    problems.push(
      `Stalled running item(s): ${stalled.map((i) => i.id).join(", ")}. The harness does not ` +
        "report them live. Reconcile against the live-agent list, then re-launch the work or " +
        "send it back with scripts/board set <id> status=running stage=implement, or mark it " +
        "queued with a blocker.",
    )
  }
  // Direction B (inFlight > running) stays a plain count comparison: an
  // executing child session is ground truth — it is mid-turn right now, and
  // every dispatch must be recorded on the board.
  if (input.inFlight > running.length) {
    const detail =
      running.length > 0
        ? `only ${running.length} item(s) marked running (${running.map((i) => i.id).join(", ")})`
        : "no item marked running"
    problems.push(
      `${input.inFlight} subagent(s) in flight but ${detail}. Record each dispatch on ` +
        `${BOARD} as a running item (a one-line item is fine) — the board is the recovery record.`,
    )
  }
  // Live process in a retired or waiting worktree: a done or queued item whose
  // worktree still has a process with its cwd inside it (the host's one scan).
  const parked = list.filter(
    (i) => (i.status === "done" || i.status === "queued") && hasText(i.worktree),
  )
  const leftovers: string[] = []
  for (const i of parked) {
    const hits = input.procsIn(i.worktree as string)
    if (hits.length > 0) {
      leftovers.push(
        `${i.id} (${i.status}, ${i.worktree}): ` +
          hits.map((h) => `pid ${h.pid} (${h.cmd})`).join("; "),
      )
    }
  }
  if (leftovers.length > 0) {
    problems.push(
      "Live process(es) still inside the worktree of a done or queued item: " +
        leftovers.join("; ") +
        ". Stop them, or wait for them to exit, before the worktree is retired.",
    )
  }
  if (queued.length > 0 && ready.length === 0 && running.length === 0 && !queued.some(onOwner)) {
    problems.push(
      "Every queued item is waiting on another queued item, so nothing can start: " +
        queued.map((i) => i.id).join(", ") +
        ". Correct blocked_by so one of them can launch.",
    )
  }
  // A queued item blocked on an owner ruling cannot start, and nothing may wait
  // silently on the owner: the turn cannot end until the lead asks each question
  // with the ask tool. Only queued items count (mirrors board-check.py).
  const ownerWaiting: string[] = []
  for (const i of queued) {
    if (!onOwner(i)) continue
    const qs = (i.blocked_by as string[])
      .filter((b) => b.startsWith("owner:"))
      .map((b) => b.slice("owner:".length).trim())
    const title = typeof i.title === "string" && i.title !== "" ? ` "${i.title}"` : ""
    ownerWaiting.push(`${i.id}${title}: ${qs.join("; ")}`)
  }
  if (ownerWaiting.length > 0) {
    problems.push(
      "Owner ruling needed for queued item(s): " + ownerWaiting.join(" | ") +
        ". Ask the owner each question with the ask tool and end the turn with " +
        "that ask; do not end the turn while these wait silently on the owner.",
    )
  }
  const notes: string[] = []
  // Unverified integration: an item at stage=integrate (not done) with a live
  // worktree whose HEAD is not the `verified` commit. The gate (lint and the
  // full suite) has not been recorded on the commit being integrated. A note
  // only: the integration-not-merged block above still governs blocking.
  for (const i of list) {
    if (i.status === "done" || i.stage !== "integrate") continue
    if (typeof i.worktree !== "string" || i.worktree === "" || !input.worktreeExists(i.worktree)) continue
    const head = input.worktreeHead(i.worktree).toLowerCase()
    const ver = typeof i.verified === "string" ? i.verified.toLowerCase() : ""
    if (head === "") continue
    if (ver !== "" && (head.startsWith(ver) || ver.startsWith(head))) continue
    notes.push(
      `Unverified integration: ${i.id}; run lint and the full suite on ${head}, then set verified=${head}`,
    )
  }
  return { problems, notes, queueChecked: true }
}

/** The reason pushed back into the session (Claude hook's `reason` field). */
/** Title of the phone push for an owner ruling (matches board-check.py). */
export const OWNER_TITLE = "Spectra: ruling needed"

/** Name of the marker file, under the git common dir, that lists pushed rulings. */
export const OWNER_MARK = "BOARD-OWNER-NOTIFIED.json"

/**
 * The exact `owner: ...` blocker texts on queued or running items, in board
 * order (port of board-check.py `owner_questions`). Done and returned items
 * are not asking the owner anything.
 */
export function ownerQuestions(items: BoardItem[]): string[] {
  const out: string[] = []
  for (const it of items) {
    if (it.status !== "queued" && it.status !== "running") continue
    if (!Array.isArray(it.blocked_by)) continue
    for (const b of it.blocked_by) {
      if (typeof b === "string" && b.startsWith("owner:") && !out.includes(b)) out.push(b)
    }
  }
  return out
}

/**
 * Split the asked questions by whether they were already pushed. `keep` is the
 * new marker: pushed questions still asked (pruned to the current asks).
 */
export function ownerPushPlan(asked: string[], pushed: string[]): { push: string[]; keep: string[] } {
  return {
    push: asked.filter((q) => !pushed.includes(q)),
    keep: asked.filter((q) => pushed.includes(q)),
  }
}

/** The Stop-check problem for owner rulings whose phone push failed ("" = none). */
export function ownerFailureProblem(failed: string[]): string {
  if (failed.length === 0) return ""
  return (
    "Owner ruling not pushed to the phone: " + failed.join("; ") +
    `. Run \`scripts/notify-owner -t "${OWNER_TITLE}" -p high -m <question>\` for each ` +
    "and fix the notifier if it fails."
  )
}

export function nudgeText(result: CheckResult): string {
  const head = result.problems.join(" ")
  return result.queueChecked ? `${head} Update ${BOARD} before ending the turn.` : head
}

export interface BoardState {
  /** `present — …` / `present but invalid (…)`; null when BOARD.json is absent. */
  line: string | null
  /** Worktree paths referenced by live (not done) board items. */
  liveWorktrees: string[]
}

/**
 * One-line board summary for the session-start context — the same shape the
 * Claude session-start hook prints. Returns line: null when absent.
 */
export function boardState(boardExists: boolean, boardText: string | null): BoardState {
  if (!boardExists) return { line: null, liveWorktrees: [] }
  let items: unknown
  try {
    items = JSON.parse(boardText ?? "")
  } catch (e) {
    return { line: `present but invalid (${e instanceof Error ? e.message : String(e)})`, liveWorktrees: [] }
  }
  if (!Array.isArray(items)) return { line: "present but invalid (top level is not a list)", liveWorktrees: [] }

  const list = items as BoardItem[]
  const parts: string[] = []
  for (const status of ["running", "queued", "done"]) {
    const rows = list.filter((i) => i && typeof i === "object" && i.status === status)
    if (rows.length === 0) continue
    const ids = rows.map((i) => String(i.id ?? "?")).join(", ")
    let part = `${rows.length} ${status} (${ids})`
    if (status === "queued") {
      const blocked = rows
        .filter((i) => Array.isArray(i.blocked_by) && i.blocked_by.length > 0)
        .map((i) => `${String(i.id)}: ${(i.blocked_by as unknown[]).map(String).join(", ")}`)
      if (blocked.length > 0) part += " — blocked: " + blocked.join("; ")
    }
    parts.push(part)
  }
  const liveWorktrees = list
    .filter((i) => i && typeof i === "object" && i.status !== "done" && typeof i.worktree === "string")
    .map((i) => i.worktree as string)
  return { line: "present — " + (parts.length > 0 ? parts.join(", ") : "0 items"), liveWorktrees }
}
