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

const STATUSES = ["queued", "running", "done"] as const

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
}

export interface CheckResult {
  problems: string[]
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
      return `${name} has status ${repr(status)}; use queued, running or done`
    }
    const blockers = (item as BoardItem).blocked_by ?? []
    if (!Array.isArray(blockers) || !blockers.every((b) => typeof b === "string")) {
      return `${name}: blocked_by must be a list of strings`
    }
  }
  return null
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
    return { problems, queueChecked: false }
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
    return { problems, queueChecked: false }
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
  if (queued.length > 0 && ready.length === 0 && running.length === 0 && !queued.some(onOwner)) {
    problems.push(
      "Every queued item is waiting on another queued item, so nothing can start: " +
        queued.map((i) => i.id).join(", ") +
        ". Correct blocked_by so one of them can launch.",
    )
  }
  return { problems, queueChecked: true }
}

/** The reason pushed back into the session (Claude hook's `reason` field). */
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
