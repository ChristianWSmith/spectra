/**
 * Pure guard logic of the `lead-guards` plugin — no OpenCode imports, no
 * filesystem access; unit-tested by `guards.test.ts` (`node --test`).
 *
 * Mirrors the Claude-side hooks so both harnesses enforce the same rules:
 * - `.claude/hooks/dispatch-gate.py`  → gateDispatch
 * - `.claude/hooks/bash-guards.py`    → bashDecision, pushNotification
 */

export const BOARD = "BOARD.json"
export const DOC = "WORKING-DOC.md"

export interface DispatchInput {
  agent?: unknown
  prompt?: unknown
  sessionID?: unknown
}

export interface GateOptions {
  now: Date
  /** Resolve a `work in <path>` token: ~-expanded, root-relative when relative, realpath'd. */
  resolvePath: (token: string) => string
  exists: (path: string) => boolean
}

const BUDGET_RE = /BUDGET:\s*(\d+)\s*(m|min|mins|minutes|h|hr|hrs|hours?)\b/i
const WORK_RE = /\bwork in\s+(\S+)/

/** The literal format the agent file's budget policy asks for. */
export function formatDeadline(when: Date): string {
  const parts = new Intl.DateTimeFormat("en-CA", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZoneName: "short",
  }).formatToParts(when)
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? ""
  return `${get("year")}-${get("month")}-${get("day")} ${get("hour")}:${get("minute")} ${get("timeZoneName")}`
}

/**
 * The dispatch gate: every NEW dispatch (no sessionID = fresh, continuations
 * pass untouched) ends up with an absolute `DEADLINE (wall clock): …` line —
 * computed from the brief's `BUDGET:` marker, or defaulted by agent — and any
 * `work in <path>` names a path that exists (the lead creates worktrees).
 * Returns the prompt to execute; unchanged means no mutation.
 */
export function gateDispatch(input: DispatchInput, opts: GateOptions): string {
  const prompt = typeof input.prompt === "string" ? input.prompt : ""
  if (typeof input.sessionID === "string" && input.sessionID.length > 0) return prompt

  let out = prompt
  if (!out.includes("DEADLINE (wall clock):")) {
    const budget = BUDGET_RE.exec(out)
    let minutes: number
    let note = ""
    if (budget) {
      const unit = budget[2].toLowerCase()
      minutes = parseInt(budget[1], 10) * (unit.startsWith("h") ? 60 : 1)
    } else {
      minutes = input.agent === "explore" ? 45 : 120
      note = " (defaulted by the dispatch gate — state BUDGET: <n>m next time)"
    }
    const deadline = formatDeadline(new Date(opts.now.getTime() + minutes * 60_000))
    out = `${out}\n\nDEADLINE (wall clock): ${deadline}${note}`
  }

  const work = WORK_RE.exec(out)
  if (work) {
    const token = work[1].replace(/[.,;:)'"]+$/, "")
    if (!token.startsWith("<")) {
      const path = opts.resolvePath(token)
      if (!opts.exists(path)) {
        out += `\n\nWARNING (dispatch gate): work in ${token} does not exist — the lead must create the worktree (git worktree add) before this dispatch; do not create your own — report back instead.`
      }
    }
  }
  return out
}

export interface BashDecision {
  decision: "allow" | "deny" | "ask"
  reason?: string
}

export interface BashOptions {
  /** realpath-normalized worktree path → live (queued/running) board item id. */
  liveWorktrees: Record<string, string>
  resolvePath: (token: string) => string
}

function segments(cmd: string): string[] {
  return cmd.split(/\s*(?:&&|\|\||[|;\n])\s*/).filter(Boolean)
}

function tokens(seg: string): string[] {
  return seg.split(/\s+/).filter(Boolean)
}

function gitRest(seg: string): string[] | null {
  const t = tokens(seg)
  const gi = t.indexOf("git")
  return gi < 0 ? null : t.slice(gi + 1)
}

function checkGitAdd(seg: string): string | null {
  const rest = gitRest(seg)
  if (!rest || !rest.includes("add")) return null
  if (seg.includes(BOARD) || seg.includes(DOC)) {
    return `${BOARD} and ${DOC} stay untracked forever — the session files must never be staged. (If they are already tracked, run \`git rm --cached ${BOARD} ${DOC}\`.)`
  }
  const force = rest.includes("-f") || rest.includes("--force")
  const sweep = rest.some((t) => t === "-A" || t === "--all" || t === "." || t === "./")
  if (force && sweep) {
    return `\`git add -f\` with a sweep could force-stage the ignored session files (${BOARD}, ${DOC}) — stage explicit paths instead.`
  }
  return null
}

function checkWorktreeRemove(seg: string, opts: BashOptions): string | null {
  const rest = gitRest(seg)
  if (!rest || rest[0] !== "worktree") return null
  const op = rest[1]
  if (op !== "remove" && op !== "rm") return null // `worktree prune` is harmless
  const path = rest.slice(2).find((t) => !t.startsWith("-"))
  if (!path) return null
  const id = opts.liveWorktrees[opts.resolvePath(path)]
  if (id) {
    return `${path} is listed on live board item ${id} — never remove a worktree an item still depends on. Finish the item (integrate and verify) or update ${BOARD} first.`
  }
  return null
}

function checkDestructive(seg: string): string | null {
  const rest = gitRest(seg)
  if (!rest || rest.length === 0) return null
  if (rest[0] === "push" && rest.slice(1).some((t) => t === "-f" || t === "--force" || t === "--force-with-lease")) {
    return "Force-push requested — destructive repository operations need the owner's authorization."
  }
  if (rest[0] === "reset" && rest.slice(1).includes("--hard")) {
    return "`git reset --hard` discards work — destructive repository operations need the owner's authorization."
  }
  if (rest[0] === "clean" && rest.slice(1).some((t) => t.startsWith("-f"))) {
    return "`git clean -f` deletes untracked files — destructive repository operations need the owner's authorization."
  }
  return null
}

/** Port of bash-guards.py's PreToolUse decisions, in the same order. */
export function bashDecision(cmd: string, opts: BashOptions): BashDecision {
  const segs = segments(cmd)
  for (const seg of segs) {
    const reason = checkGitAdd(seg)
    if (reason) return { decision: "deny", reason }
  }
  for (const seg of segs) {
    const reason = checkWorktreeRemove(seg, opts)
    if (reason) return { decision: "deny", reason }
  }
  for (const seg of segs) {
    const reason = checkDestructive(seg)
    if (reason) return { decision: "ask", reason }
  }
  return { decision: "allow" }
}

export interface PushNotifyInput {
  cmd: string
  branch: string
  /** Merged tool output (stdout + stderr) of the push. */
  output: string
  /** `git remote` names, to tell `git push origin` (current branch) from a ref. */
  remotes: string[]
  sha: string
  subject: string
}

/** Port of bash-guards.py's PostToolUse notify decision. */
export function pushNotification(input: PushNotifyInput): { title: string; message: string } | null {
  const t = input.cmd.split(/\s+/).filter(Boolean)
  const gi = t.indexOf("git")
  if (gi < 0) return null
  const rest = t.slice(gi + 1)
  const pi = rest.indexOf("push")
  if (pi < 0) return null
  if (/rejected|non-fast-forward|error:/i.test(input.output)) return null
  if (input.output.includes("Everything up-to-date")) return null

  // What did the push target? No ref (or only a remote name) = the current
  // branch; an explicit ref must be main (or main:…).
  const refs = rest.slice(pi + 1).filter((x) => !x.startsWith("-"))
  let targetsMain: boolean
  if (refs.length === 0) {
    targetsMain = input.branch === "main"
  } else if (refs.length === 1 && input.remotes.includes(refs[0])) {
    targetsMain = input.branch === "main"
  } else {
    targetsMain = refs.some((r) => r === "main" || r.endsWith(":main"))
  }
  if (!targetsMain) return null
  if (!input.sha) return null
  return { title: "Pushed to main", message: `${input.sha} ${input.subject}`.trim() }
}
