import assert from "node:assert/strict"
import { test } from "node:test"

import { BOARD, DOC, boardState, checkBoard, checkShape, nudgeText } from "./board.ts"

const json = (items: unknown): string => JSON.stringify(items)

test("clean board passes with no problems (queue checks ran)", () => {
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "w1", status: "running", worktree: "/wt/w1", blocked_by: [] }]),
    inFlight: 1,
    worktreeExists: () => true,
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
  assert.equal(checkShape([{ id: "w1", status: "nope" }]), "w1 has status 'nope'; use queued, running or done")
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
    { id: "w5", status: "running" },
  ])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 1,
    worktreeExists: () => true,
  })
  // w1 blocked by owner, w2 blocked only by a done item → ready, w4 blocked by running
  assert.equal(result.problems.length, 1)
  assert.match(result.problems[0], /^Unblocked but not launched: w2\./)
})

// Direction A: a running item is stale only when its DECLARED worktree is
// gone from disk. The old `running.length > inFlight` count comparison was
// removed because a subagent waiting on a long background command is between
// turns and stops counting as in-flight while its work is live (see the
// comment at the check in board.ts before ever restoring it).

test("a running item with a live worktree is never stale, even with 0 in flight (the reported false positive)", () => {
  const board = json([
    { id: "w-latency", status: "running", worktree: "/wt/w-latency" },
    { id: "w-battery", status: "queued", blocked_by: ["w-latency"] },
  ])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 0,
    worktreeExists: () => true,
  })
  assert.deepStrictEqual(result.problems, [])
  assert.strictEqual(result.queueChecked, true)
})

test("a running item whose declared worktree is gone is stale", () => {
  const board = json([
    { id: "w1", status: "running", worktree: "/wt/w1" },
    { id: "w2", status: "running", worktree: "/wt/gone" },
  ])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 0,
    worktreeExists: (p) => p === "/wt/w1",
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

test("a running item with no worktree field (lead-owned work) is never stale", () => {
  const board = json([{ id: "w-lead", status: "running" }])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 0,
    worktreeExists: () => false, // even a hostile probe: no declared worktree, no claim
  })
  assert.deepStrictEqual(result.problems, [])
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
  })
  assert.equal(result.problems.length, 1)
  assert.match(
    result.problems[0],
    /^Every queued item is waiting on another queued item, so nothing can start: w1, w2\. Correct blocked_by so one of them can launch\.$/,
  )
})

test("an owner-blocked queue alone is NOT a deadlock", () => {
  const board = json([{ id: "w1", status: "queued", blocked_by: ["owner: ship it?"] }])
  const result = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: board,
    inFlight: 0,
    worktreeExists: () => true,
  })
  assert.deepStrictEqual(result.problems, [])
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
  })
  assert.equal(none.problems.length, 1)
  assert.match(none.problems[0], /^2 subagent\(s\) in flight but no item marked running\./)

  const partial = checkBoard({
    tracked: [],
    boardExists: true,
    docExists: true,
    boardText: json([{ id: "w1", status: "running" }]),
    inFlight: 2,
    worktreeExists: () => true,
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
    boardText: json([{ id: "w1", status: "running" }]),
    inFlight: 1,
    worktreeExists: () => true,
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
