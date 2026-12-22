import assert from "node:assert/strict"
import { test } from "node:test"

import {
  BOARD,
  DOC,
  boardRevision,
  boardState,
  checkBoard as checkBoardRaw,
  checkShape,
  liveFromRecord,
  nudgeText,
  ownerFailureProblem,
  ownerPushPlan,
  ownerQuestions,
} from "./board.ts"
import type { CheckInput } from "./board.ts"

const json = (items: unknown): string => JSON.stringify(items)

/** The owner-ruling block text for the given "id[ \"title\"]: questions" entries. */
const OWNER_NEEDED = (entries: string): string =>
  "Owner ruling needed for queued item(s): " + entries +
  ". Ask the owner each question with the ask tool and end the turn with that ask; " +
  "do not end the turn while these wait silently on the owner."

/** Ids of the running items in a board text: the default "all reconciled live" set. */
function runningIds(boardText: string | null): string[] {
  try {
    const items: unknown = JSON.parse(boardText ?? "[]")
    if (!Array.isArray(items)) return []
    return items
      .filter((i): i is { id: string; status: unknown } => typeof i === "object" && i !== null && (i as { status?: unknown }).status === "running")
      .map((i) => i.id)
  } catch {
    return []
  }
}

/**
 * checkBoard with liveIds defaulting to every running item (the state after a
 * correct turn end). Tests of the stall rule pass liveIds explicitly.
 */
function checkBoard(
  input: Omit<CheckInput, "liveIds" | "procsIn"> & { liveIds?: string[]; procsIn?: CheckInput["procsIn"] },
) {
  return checkBoardRaw({
    ...input,
    liveIds: input.liveIds ?? runningIds(input.boardText),
    procsIn: input.procsIn ?? (() => []),
  })
}

test("clean board passes with no problems (queue checks ran)", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "w1", status: "running", worktree: "/wt/w1", blocked_by: [], agent: "a1" }]),
    inFlight: 1,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.deepStrictEqual(result.problems, [])
  assert.strictEqual(result.queueChecked, true)
})

test("neither file present is a silent pass (the hook exits without a nudge)", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: false,
    docExists: false,
    boardText: null,
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.deepStrictEqual(result.problems, [])
  assert.strictEqual(result.queueChecked, false)
})

test("tracked BOARD.json and WORKING-DOC.md are a problem naming both files", () => {
  const result = checkBoard({
    tracked: [BOARD, DOC],
    boardExists: true,
    docExists: true,
    boardText: json([]),
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.match(result.problems[0], /BOARD\.json WORKING-DOC\.md must stay untracked/)
  assert.match(result.problems[0], /git rm --cached BOARD\.json WORKING-DOC\.md/)
})

test("WORKING-DOC.md without BOARD.json is a problem", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: false,
    docExists: true,
    boardText: null,
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.match(result.problems[0], /WORKING-DOC\.md exists but BOARD\.json does not/)
  assert.strictEqual(result.queueChecked, false)
})

test("tracked problems accumulate into the missing-board block (no suffix)", () => {
  const result = checkBoard({
    tracked: [BOARD],
    boardExists: false,
    docExists: true,
    boardText: null,
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 2)
  assert.strictEqual(result.queueChecked, false)
  assert.ok(!nudgeText(result).includes("Update BOARD.json"))
})

test("invalid board JSON is reported as an invalid board", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: "not json",
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.match(result.problems[0], /^BOARD\.json is invalid: .*\. Fix it, then re-check the board\.$/)
  assert.strictEqual(result.queueChecked, false)
})

test("checkShape pins the first schema error (mirrors the Python hook)", () => {
  assert.equal(checkShape({ not: "a list" }), "the top level must be a list of items")
  assert.match(String(checkShape([{ status: "queued" }])), /every item needs a string id/)
  assert.equal(
    checkShape([
      { id: "w1", status: "queued" },
      { id: "w1", status: "queued" },
    ]),
    "duplicate id w1",
  )
  assert.equal(checkShape([{ id: "w1", status: "nope" }]), "w1 has status 'nope'; use queued, running, returned or done")
  assert.equal(
    checkShape([{ id: "w1", status: "queued", blocked_by: "w0" }]),
    "w1: blocked_by must be a list of strings",
  )
  assert.equal(checkShape([{ id: "w1", status: "queued", blocked_by: [1] }]), "w1: blocked_by must be a list of strings")
})

test("a ready queued item is reported as unblocked but not launched", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "w1", status: "queued", stage: "research", blocked_by: [] }]),
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.match(result.problems[0], /^Unblocked but not launched: w1\. Launch each one now and mark it running\./)
  assert.strictEqual(result.queueChecked, true)
  assert.match(nudgeText(result), /Update BOARD\.json before ending the turn\.$/)
})

test("owner questions and open ids block; done ids do not", () => {
  const board = json([
    { id: "w1", status: "queued", blocked_by: ["owner: CSV or XLSX?"] },
    { id: "w2", status: "queued", blocked_by: ["w3"] },
    { id: "w3", status: "done" },
    { id: "w4", status: "queued", blocked_by: ["w5"] },
    { id: "w5", status: "running", agent: "a5d4516dbbaab7b15" },
  ])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 1,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  // w1 blocked by owner (blocks the turn end), w2 blocked only by a done item → ready, w4 blocked by running
  assert.equal(result.problems.length, 2)
  assert.ok(result.problems.some((p) => /^Owner ruling needed for queued item\(s\): w1: CSV or XLSX\?\./.test(p)))
  assert.ok(result.problems.some((p) => /^Unblocked but not launched: w2\./.test(p)))
})

// Direction A: a running item is stale only when its DECLARED worktree is
// gone from disk. The old `running.length > inFlight` count comparison was
// removed because a subagent waiting on a long background command is between
// turns and stops counting as in-flight while its work is live (see the
// comment at the check in board.ts before ever restoring it).

test("a running item with a live worktree is never stale, even with 0 in flight (the reported false positive)", () => {
  const board = json([
    { id: "w-latency", status: "running", worktree: "/wt/w-latency", agent: "a-latency" },
    { id: "w-battery", status: "queued", blocked_by: ["w-latency"] },
  ])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.deepStrictEqual(result.problems, [])
  assert.strictEqual(result.queueChecked, true)
})

test("a running item whose declared worktree is gone is stale", () => {
  const board = json([
    { id: "w1", status: "running", worktree: "/wt/w1", agent: "a1" },
    { id: "w2", status: "running", worktree: "/wt/gone", agent: "a2" },
  ])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 0,
    worktreeExists: (p) => p === "/wt/w1",
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.match(
    result.problems[0],
    /^w2 marked running but their worktree is gone\. If the work is integrated and verified, mark it done — otherwise the worktree is the recovery record and should exist\.$/,
  )
  // The live-worktree sibling is not named in the message.
  assert.ok(!result.problems[0].includes("w1"))
  assert.strictEqual(result.queueChecked, true)
  assert.match(nudgeText(result), /Update BOARD\.json before ending the turn\.$/)
})

test("a running item with an agent id and no worktree field is never stale", () => {
  const board = json([{ id: "w-lead", status: "running", agent: "a5d4516dbbaab7b15" }])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 0,
    worktreeExists: () => false, // even a hostile probe: no declared worktree, no claim
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.deepStrictEqual(result.problems, [])
})

test("a running item with no agent is an orphan (Stop-hook refusal, same text as board-check.py)", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "work-sk-wave-a", status: "running", stage: "integrate", blocked_by: [] }]),
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.strictEqual(
    result.problems[0],
    "Orphaned running item(s): work-sk-wave-a. Each is marked running with no agent, so nothing can be waiting on it. Re-link it (set agent=<id>) if the work is live, or mark it: `scripts/board returned <id>` if a worker handed back, `scripts/board done <id>` if integrated, `scripts/board set <id> status=queued` if it never started.",
  )
  assert.strictEqual(result.queueChecked, true)
  assert.match(nudgeText(result), /Update BOARD\.json before ending the turn\.$/)
})

test("empty-string agent and worktree count as absent (orphan), like the Python hook", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "work-empty", status: "running", agent: "", worktree: "" }]),
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.match(result.problems[0], /^Orphaned running item\(s\): work-empty\. /)
})

test("orphans are listed together; items with an agent are not orphans, a worktree alone is not enough", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([
      { id: "a", status: "running" },
      { id: "b", status: "running" },
      { id: "c", status: "running", agent: "af35a6687ef460e59" },
      { id: "d", status: "running", worktree: "/wt/d" },
    ]),
    inFlight: 2,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.match(result.problems[0], /^Orphaned running item\(s\): a, b, d\. /)
})

test("a running item with a gone worktree is stale, not an orphan", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "g", status: "running", worktree: "/wt/gone", agent: "a-g" }]),
    inFlight: 0,
    worktreeExists: () => false,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.match(result.problems[0], /^g marked running but their worktree is gone\./)
})

test("a deadlock (every queued item blocked by another queued item) is a problem", () => {
  const board = json([
    { id: "w1", status: "queued", blocked_by: ["w2"] },
    { id: "w2", status: "queued", blocked_by: ["w1"] },
  ])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.match(
    result.problems[0],
    /^Every queued item is waiting on another queued item, so nothing can start: w1, w2\. Correct blocked_by so one of them can launch\.$/,
  )
})

test("an owner-blocked queue alone is NOT a deadlock but blocks the turn end", () => {
  const board = json([{ id: "w1", status: "queued", blocked_by: ["owner: ship it?"] }])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.deepStrictEqual(result.problems, [OWNER_NEEDED("w1: ship it?")])
  assert.deepStrictEqual(result.notes, [])
})

test("nudgeText joins problems and suffixes only the queue-checked block", () => {
  const early = { problems: ["a", "b"], queueChecked: false }
  assert.equal(nudgeText(early), "a b")
  const final = { problems: ["a", "b"], queueChecked: true }
  assert.equal(nudgeText(final), `a b Update ${BOARD} before ending the turn.`)
})

test("in-flight subagents with no running item on the board are a problem (reverse dispatch check)", () => {
  const none = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([]),
    inFlight: 2,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(none.problems.length, 1)
  assert.match(none.problems[0], /^2 subagent\(s\) in flight but no item marked running\./)

  const partial = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "w1", status: "running", agent: "a5d4516dbbaab7b15" }]),
    inFlight: 2,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(partial.problems.length, 1)
  assert.match(
    partial.problems[0],
    /^2 subagent\(s\) in flight but only 1 item\(s\) marked running \(w1\)\./,
  )

  const balanced = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "w1", status: "running", agent: "a5d4516dbbaab7b15" }]),
    inFlight: 1,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.deepStrictEqual(balanced.problems, [])
})

test("boardState summarizes for the session-start context", () => {
  assert.deepStrictEqual(boardState(false, null), { line: null, liveWorktrees: [] })

  const invalid = boardState(true, "not json")
  assert.match(String(invalid.line), /^present but invalid \(/)
  assert.deepStrictEqual(invalid.liveWorktrees, [])

  const notList = boardState(true, '{"a":1}')
  assert.equal(notList.line, "present but invalid (top level is not a list)")

  const state = boardState(
    true,
    json([
      { id: "w1", status: "running", worktree: "/tmp/wt-a" },
      { id: "w2", status: "queued", blocked_by: ["owner: CSV or XLSX?"], worktree: "/tmp/wt-b" },
      { id: "w3", status: "done", worktree: "/tmp/wt-c" },
    ]),
  )
  assert.equal(
    state.line,
    "present — 1 running (w1), 1 queued (w2) — blocked: w2: owner: CSV or XLSX?, 1 done (w3)",
  )
  assert.deepStrictEqual(state.liveWorktrees, ["/tmp/wt-a", "/tmp/wt-b"])
})

test("returned item blocks with the integrate instruction (same text as board-check.py)", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "work-m-zones-cutover", status: "returned", stage: "integrate", blocked_by: [] }]),
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.equal(result.problems.length, 1)
  assert.match(
    result.problems[0],
    /^Handed back but not integrated: work-m-zones-cutover\. Begin integration now: run `scripts\/board set <id> status=running stage=integrate agent=<id>` \(running needs an agent id\), then merge the branch, run the scoped verification, and integrate or send it back\.$/,
  )
  assert.match(nudgeText(result), /Update BOARD\.json before ending the turn\.$/)
})

test("checkShape rejects blocked_by: null, as the Python hook does (absent is fine)", () => {
  assert.equal(checkShape([{ id: "w1", status: "queued", blocked_by: null }]), "w1: blocked_by must be a list of strings")
  assert.equal(checkShape([{ id: "w1", status: "queued" }]), null)
})

// An integrate-stage item whose worktree branch has commits the integration
// branch lacks blocks the Stop check. `probe` records the calls it receives.
const HEAD = "4a6223426fcd12a9c20125b1ab4ea7b96ccf3456"

function integrateCheck(
  over: Record<string, unknown>,
  opts: { unmerged?: boolean; mainBranch?: string; exists?: boolean; head?: string } = {},
) {
  const probe: string[][] = []
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "w1", status: "running", stage: "integrate", worktree: "/wt/w1", blocked_by: [], ...over }]),
    inFlight: 0,
    worktreeExists: () => opts.exists ?? true,
    mainBranch: opts.mainBranch ?? "main",
    worktreeUnmerged: (wt, base) => {
      probe.push([wt, base])
      return opts.unmerged ?? true
    },
    worktreeHead: () => opts.head ?? HEAD,
  })
  return { result, probe }
}

const unverifiedNote = (sha: string) =>
  `Unverified integration: w1; run lint and the full suite on ${sha}, then set verified=${sha}`

test("an integrate item with no verified field gets a non-blocking unverified note", () => {
  const { result } = integrateCheck({ agent: "int-1" })
  assert.deepStrictEqual(result.problems, [])
  assert.deepStrictEqual(result.notes, [unverifiedNote(HEAD)])
})

test("an integrate item whose verified is empty gets the note too", () => {
  const { result } = integrateCheck({ agent: "int-1", verified: "" })
  assert.deepStrictEqual(result.notes, [unverifiedNote(HEAD)])
})

test("verified differing from the worktree HEAD gets the note", () => {
  const { result } = integrateCheck({ agent: "int-1", verified: "0123456789abcdef" })
  assert.deepStrictEqual(result.notes, [unverifiedNote(HEAD)])
})

test("verified equal to the worktree HEAD gets no note", () => {
  const { result } = integrateCheck({ agent: "int-1", verified: HEAD })
  assert.deepStrictEqual(result.notes, [])
})

test("verified as a HEAD prefix gets no note", () => {
  const { result } = integrateCheck({ agent: "int-1", verified: HEAD.slice(0, 10) })
  assert.deepStrictEqual(result.notes, [])
})

test("the unverified note never blocks, even when the integrate check blocks", () => {
  const { result } = integrateCheck({ status: "queued", verified: "" }, { unmerged: true })
  assert.ok(result.problems.some((p) => /^Integration not merged: w1\./.test(p)))
  assert.deepStrictEqual(result.notes, [unverifiedNote(HEAD)])
})

test("a done or non-integrate item gets no unverified note", () => {
  assert.deepStrictEqual(integrateCheck({ status: "done", verified: "" }).result.notes, [])
  assert.deepStrictEqual(integrateCheck({ stage: "implement", verified: "" }).result.notes, [])
  assert.deepStrictEqual(integrateCheck({ verified: "" }, { exists: false }).result.notes, [])
})

test("a running integrate item whose branch is not in the integration branch blocks", () => {
  const { result, probe } = integrateCheck({})
  const integration = result.problems.filter((p) => p.startsWith("Integration not merged"))
  assert.equal(integration.length, 1)
  assert.match(
    integration[0],
    /^Integration not merged: w1\. Each is at stage=integrate but its worktree branch has commits the integration branch does not have\. Merge the branch, run the scoped verification, then mark it done; or send it back to its worker with `scripts\/board set <id> status=running stage=implement`\.$/,
  )
  assert.deepStrictEqual(probe, [["/wt/w1", "main"]])
  assert.match(nudgeText(result), /Update BOARD\.json before ending the turn\.$/)
})

test("a queued integrate item is checked the same way", () => {
  const { result } = integrateCheck({ status: "queued" })
  // Also "Unblocked but not launched" (no blockers); only the integrate line is pinned here.
  assert.ok(result.problems.some((p) => /^Integration not merged: w1\./.test(p)))
})

test("a live integrator (running, agent set) with an unmerged branch does not block", () => {
  const { result, probe } = integrateCheck({ agent: "int-1" })
  assert.ok(!result.problems.some((p) => p.startsWith("Integration not merged")))
  assert.deepStrictEqual(probe, [])
})

test("a running integrate item with no agent (orphan) still blocks", () => {
  const { result } = integrateCheck({ agent: "" })
  assert.ok(result.problems.some((p) => /^Integration not merged: w1\./.test(p)))
})

test("a queued integrate item with an agent set still blocks", () => {
  const { result } = integrateCheck({ status: "queued", agent: "int-1" })
  assert.ok(result.problems.some((p) => /^Integration not merged: w1\./.test(p)))
})

test("a returned integrate item is a handback problem, not an integration one", () => {
  const { result } = integrateCheck({ status: "returned" })
  assert.ok(result.problems.some((p) => p.startsWith("Handed back but not integrated: w1")))
  assert.ok(!result.problems.some((p) => p.startsWith("Integration not merged")))
})

test("a merged integrate branch passes", () => {
  const { result } = integrateCheck({ agent: "int-1" }, { unmerged: false })
  assert.deepStrictEqual(result.problems, [])
})

test("only stage=integrate is checked, and a gone worktree is not probed", () => {
  const notIntegrate = integrateCheck({ stage: "implement", agent: "w-1" })
  assert.deepStrictEqual(notIntegrate.result.problems, [])
  assert.deepStrictEqual(notIntegrate.probe, [])

  const gone = integrateCheck({}, { exists: false })
  assert.deepStrictEqual(gone.probe, [])
  assert.ok(!gone.result.problems.some((p) => p.startsWith("Integration not merged")))
})

test("with no integration branch known, the integrate check is skipped", () => {
  const { result, probe } = integrateCheck({ agent: "int-1" }, { mainBranch: "" })
  assert.deepStrictEqual(result.problems, [])
  assert.deepStrictEqual(probe, [])
})

test("owner questions: exact texts on queued or running items, deduped, board order", () => {
  const items = [
    { id: "a", status: "running", blocked_by: ["owner: which way?", "b"] },
    { id: "b", status: "queued", blocked_by: ["owner: which way?", "owner: and why?"] },
    { id: "c", status: "done", blocked_by: ["owner: stale?"] },
    { id: "d", status: "returned", blocked_by: ["owner: returned?"] },
    { id: "e", status: "queued", blocked_by: null },
  ]
  assert.deepStrictEqual(ownerQuestions(items), ["owner: which way?", "owner: and why?"])
})

test("owner push plan: unpushed questions push, pushed-and-still-asked are kept, answered ones are pruned", () => {
  const plan = ownerPushPlan(["owner: new?", "owner: old?"], ["owner: old?", "owner: gone?"])
  assert.deepStrictEqual(plan.push, ["owner: new?"])
  assert.deepStrictEqual(plan.keep, ["owner: old?"])
})

test("owner failure problem names the failed questions and the retry command", () => {
  assert.strictEqual(ownerFailureProblem([]), "")
  const text = ownerFailureProblem(["owner: which way?"])
  assert.ok(text.startsWith("Owner ruling not pushed to the phone: owner: which way?."))
  assert.ok(text.includes('scripts/notify-owner -t "Spectra: ruling needed" -p high -m <question>'))
})

function checkOwnerBoard(items: unknown[], inFlight = 0) {
  return checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json(items),
    inFlight,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
}

test("owner-only queued item blocks the turn end with its id, title and question", () => {
  const items = [{ id: "work-main-green", title: "Green main", status: "queued", blocked_by: ["owner: how to finish cutover families?"] }]
  for (let turn = 0; turn < 2; turn++) {
    const result = checkOwnerBoard(items)
    assert.deepStrictEqual(result.problems, [
      OWNER_NEEDED('work-main-green "Green main": how to finish cutover families?'),
    ])
    assert.deepStrictEqual(result.notes, [])
  }
})

test("several owner-blocked items are each listed with their questions", () => {
  const result = checkOwnerBoard([
    { id: "a", status: "queued", blocked_by: ["owner: which?"] },
    { id: "b", status: "queued", blocked_by: ["owner: which?", "owner: why?"] },
  ])
  assert.deepStrictEqual(result.problems, [OWNER_NEEDED("a: which? | b: which?; why?")])
  assert.deepStrictEqual(result.notes, [])
})

test("owner-blocked queued item with a running sibling blocks, the running item does not", () => {
  const result = checkOwnerBoard(
    [
      { id: "run", status: "running", agent: "a1", blocked_by: [] },
      { id: "q", status: "queued", blocked_by: ["owner: which way?"] },
    ],
    1,
  )
  assert.deepStrictEqual(result.problems, [OWNER_NEEDED("q: which way?")])
  assert.deepStrictEqual(result.notes, [])
})

test("running or done items with owner blockers never block", () => {
  const result = checkOwnerBoard([
    { id: "r", status: "running", agent: "a1", blocked_by: ["owner: x?"] },
    { id: "d", status: "done", blocked_by: ["owner: y?"] },
  ])
  assert.ok(!result.problems.some((p) => p.startsWith("Owner ruling needed")))
})

test("an item also blocked by an open id still lists its owner question", () => {
  const result = checkOwnerBoard([
    { id: "dep", status: "queued", blocked_by: [] },
    { id: "q", status: "queued", blocked_by: ["dep", "owner: which way?"] },
  ])
  assert.ok(result.problems.includes(OWNER_NEEDED("q: which way?")))
})

const STALL_TEXT =
  "Stalled running item(s): a. The harness does not report them live. Reconcile against " +
  "the live-agent list, then re-launch the work or send it back with scripts/board set <id> " +
  "status=running stage=implement, or mark it queued with a blocker."

function stallInput(items: unknown[], liveIds: string[]): Parameters<typeof checkBoardRaw>[0] {
  return {
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json(items),
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
    worktreeHead: () => "",
    liveIds,
    procsIn: () => [],
  }
}

const agentA = { id: "a", title: "t", status: "running", stage: "implement", blocked_by: [], agent: "agent-a" }

test("a running item with an agent that the record does not list is stalled", () => {
  const result = checkBoardRaw(stallInput([agentA], []))
  assert.deepStrictEqual(result.problems, [STALL_TEXT])
})

test("a running item with only a worktree is an orphan, not a stall candidate", () => {
  const result = checkBoardRaw(stallInput([{ ...agentA, agent: undefined, worktree: "/wt/a" }], []))
  assert.equal(result.problems.length, 1)
  assert.match(result.problems[0] ?? "", /^Orphaned running item\(s\): a\. /)
})

test("a running item the record lists as live passes", () => {
  const result = checkBoardRaw(stallInput([agentA], ["a"]))
  assert.deepStrictEqual(result.problems, [])
})

test("an empty live set leaves every running item stalled", () => {
  const result = checkBoardRaw(stallInput([agentA, { ...agentA, id: "b" }], []))
  assert.match(result.problems[0] ?? "", /^Stalled running item\(s\): a, b\. /)
})

test("an orphan (no agent) is not a stall candidate", () => {
  const result = checkBoardRaw(stallInput([{ id: "o", title: "t", status: "running", stage: "implement", blocked_by: [] }], []))
  assert.equal(result.problems.length, 1)
  assert.match(result.problems[0] ?? "", /^Orphaned running item\(s\): o\./)
})

test("board revision: the recorded revision while the sha matches, one more when it does not", () => {
  assert.equal(boardRevision({ revision: 4, sha256: "abc" }, "abc"), 4)
  assert.equal(boardRevision({ revision: 4, sha256: "abc" }, "def"), 5)
  assert.equal(boardRevision(undefined, "def"), 1)
  assert.equal(boardRevision("junk", "def"), 1)
})

test("a reconcile record lists its live ids whatever revision it was written at", () => {
  const record = { seq: 2, revision: 4, live: ["a"] }
  assert.deepStrictEqual(liveFromRecord(record), ["a"])
  assert.deepStrictEqual(liveFromRecord(undefined), [])
  assert.deepStrictEqual(liveFromRecord({ revision: 4, live: [1] }), [])
})

test("a malformed reconcile record lists nothing, so every running agent item stays stalled", () => {
  assert.deepStrictEqual(liveFromRecord({ seq: 1 }), [])
  assert.deepStrictEqual(liveFromRecord({ seq: 1, live: "a" }), [])
  assert.deepStrictEqual(liveFromRecord({ seq: 1, live: ["a", 2] }), [])
  assert.deepStrictEqual(liveFromRecord(["a"]), [])
  assert.deepStrictEqual(liveFromRecord("a"), [])
  assert.deepStrictEqual(liveFromRecord(null), [])
  const result = checkBoardRaw(stallInput([agentA], liveFromRecord({ seq: 1, live: ["a", 2] })))
  assert.deepStrictEqual(result.problems, [STALL_TEXT])
})

test("a reconcile record with no revision field is still valid", () => {
  assert.deepStrictEqual(liveFromRecord({ seq: 1, live: ["a"] }), ["a"])
})

test("a board write after the reconcile keeps the item live", () => {
  const reconciledAt = { seq: 1, revision: 3, live: ["a"] }
  const live = liveFromRecord(reconciledAt)
  assert.deepStrictEqual(checkBoardRaw(stallInput([agentA], live)).problems, [])
})

test("a hand edit (sha differs from the recorded one) after the reconcile keeps the item live", () => {
  assert.deepStrictEqual(liveFromRecord({ seq: 1, revision: 3, live: ["a"] }), ["a"])
})

test("a done item with a live process in its worktree is reported (same text as board-check.py)", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "d", status: "done", stage: "implement", blocked_by: [], worktree: "/wt/d" }]),
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
    procsIn: (wt) => (wt === "/wt/d" ? [{ pid: 4242, cmd: "sleep 300" }] : []),
  })
  assert.deepStrictEqual(result.problems, [
    "Live process(es) still inside the worktree of a done or queued item: d (done, /wt/d): pid 4242 (sleep 300). Stop them, or wait for them to exit, before the worktree is retired.",
  ])
})

test("a queued item with a live process in its worktree is reported", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "q", status: "queued", stage: "implement", blocked_by: ["owner: which way?"], worktree: "/wt/q" }]),
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
    procsIn: () => [{ pid: 7, cmd: "vim" }],
  })
  assert.equal(result.problems.length, 2)
  assert.match(result.problems[0], /^Live process\(es\) still inside the worktree of a done or queued item: q \(queued, \/wt\/q\): pid 7 \(vim\)\./)
  assert.match(result.problems[1], /^Owner ruling needed for queued item\(s\): q: which way\?\./)
})

test("a done item with no live process in its worktree is not reported", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "d", status: "done", stage: "implement", blocked_by: [], worktree: "/wt/d" }]),
    inFlight: 0,
    worktreeExists: () => true,
    mainBranch: "main",
    worktreeUnmerged: () => false,
  })
  assert.deepStrictEqual(result.problems, [])
})

test("a running agent item whose agent is not in the live record is stalled, the same as before", () => {
  const result = checkBoardRaw(stallInput([agentA], []))
  assert.deepStrictEqual(result.problems, [STALL_TEXT])
})
