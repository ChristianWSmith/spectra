import assert from "node:assert/strict"
import { test } from "node:test"

import { bashDecision, formatDeadline, gateDispatch, procsInside, pushNotification } from "./guards.ts"

// Local-time construction keeps date/time machine-independent; only the tz
// abbreviation varies by machine, so it is asserted as non-empty.
const NOW = new Date(2026, 11, 17, 8, 0, 0)

test("formatDeadline renders the literal DEADLINE format", () => {
  assert.match(formatDeadline(NOW), /^2026-12-17 08:00 \S+$/)
  assert.match(formatDeadline(new Date(NOW.getTime() + 45 * 60_000)), /^2026-12-17 08:45 \S+$/)
  assert.match(formatDeadline(new Date(2026, 11, 17, 0, 5)), /^2026-12-17 00:05 \S+$/) // h23, not 24
})

const gate = (input: Parameters<typeof gateDispatch>[0], exists = () => true) =>
  gateDispatch(input, { now: NOW, resolvePath: (t) => t, exists })

test("gateDispatch: a continuation (sessionID) passes untouched", () => {
  const out = gate({ prompt: "Continue the work.", sessionID: "ses_123" })
  assert.equal(out, "Continue the work.")
})

test("gateDispatch: BUDGET computes the absolute deadline line", () => {
  const out = gate({ prompt: "Do it. BUDGET: 45m", agent: "general" })
  assert.ok(out.startsWith("Do it. BUDGET: 45m"))
  assert.ok(out.endsWith(`DEADLINE (wall clock): ${formatDeadline(new Date(NOW.getTime() + 45 * 60_000))}`))
  const hours = gate({ prompt: "Do it. BUDGET: 2h", agent: "general" })
  assert.ok(hours.endsWith(`DEADLINE (wall clock): ${formatDeadline(new Date(NOW.getTime() + 120 * 60_000))}`))
})

test("gateDispatch: no budget → default by agent, with the note", () => {
  const explore = gate({ prompt: "Look around.", agent: "explore" })
  assert.ok(explore.endsWith(`DEADLINE (wall clock): ${formatDeadline(new Date(NOW.getTime() + 45 * 60_000))} (defaulted by the dispatch gate — state BUDGET: <n>m next time)`))
  const general = gate({ prompt: "Build it.", agent: "general" })
  assert.ok(general.includes(`${formatDeadline(new Date(NOW.getTime() + 120 * 60_000))} (defaulted`))
})

test("gateDispatch: an existing DEADLINE is never touched", () => {
  const out = gate({ prompt: "Do it. DEADLINE (wall clock): 2026-12-17 08:00 EST", agent: "general" })
  assert.equal(out, "Do it. DEADLINE (wall clock): 2026-12-17 08:00 EST")
})

test("gateDispatch: missing worktree warns; existing and placeholder do not", () => {
  const missing = gate(
    { prompt: "Do it. DEADLINE (wall clock): 2026-12-17 08:00 EST. work in /gone-wt — do not create another", agent: "general" },
    () => false,
  )
  assert.ok(missing.includes("WARNING (dispatch gate): work in /gone-wt does not exist"))
  const present = gate(
    { prompt: "Do it. DEADLINE (wall clock): 2026-12-17 08:00 EST. work in /here-wt — do not create another", agent: "general" },
    () => true,
  )
  assert.equal(present, "Do it. DEADLINE (wall clock): 2026-12-17 08:00 EST. work in /here-wt — do not create another")
  const placeholder = gate(
    { prompt: "Do it. DEADLINE (wall clock): 2026-12-17 08:00 EST. work in <path> — do not create another", agent: "general" },
    () => false,
  )
  assert.ok(!placeholder.includes("WARNING"))
})

const opts = (live: Record<string, string> = {}, procs: Array<{ pid: number; cmd: string }> = []) => ({
  liveWorktrees: live,
  resolvePath: (t: string) => t,
  procsIn: () => procs,
})

test("bashDecision: session-file adds are denied, ordinary adds allowed", () => {
  assert.equal(bashDecision("git add BOARD.json", opts()).decision, "deny")
  assert.equal(bashDecision("git add ./sub/WORKING-DOC.md", opts()).decision, "deny")
  assert.equal(bashDecision("git add -f WORKING-DOC.md", opts()).decision, "deny")
  assert.equal(bashDecision("git add . && git commit -m x", opts()).decision, "allow")
  assert.equal(bashDecision("git add -A", opts()).decision, "allow") // ignored files are skipped without -f
  assert.equal(bashDecision("git add -f -A", opts()).decision, "deny")
  assert.equal(bashDecision("git add -f .", opts()).decision, "deny")
  assert.equal(bashDecision("git add src/foo.go", opts()).decision, "allow")
})

test("bashDecision: removing a live-board worktree is denied", () => {
  const live = { "/wt/a": "w9" }
  assert.equal(bashDecision("git worktree remove /wt/a", opts(live)).decision, "deny")
  assert.equal(bashDecision("git worktree remove --force /wt/a", opts(live)).decision, "deny")
  assert.equal(bashDecision("git worktree remove /wt/b", opts(live)).decision, "allow")
  assert.equal(bashDecision("git worktree prune", opts(live)).decision, "allow")
  assert.equal(bashDecision("git worktree list", opts(live)).decision, "allow")
})

test("bashDecision: a worktree with a live process inside it cannot be removed", () => {
  const procs = [{ pid: 4242, cmd: "node server.js" }]
  const d = bashDecision("git worktree remove /wt/c", opts({}, procs))
  assert.equal(d.decision, "deny")
  assert.match(d.reason ?? "", /still has a live process inside it: pid 4242 \(node server\.js\)/)
  assert.equal(bashDecision("git worktree remove /wt/c", opts()).decision, "allow")
})

test("procsInside: the path and what is below it match; siblings and parents do not", () => {
  const procs = [
    { pid: 10, cwd: "/wt", cmd: "vim a.txt" },
    { pid: 11, cwd: "/wt/sub", cmd: "go test" },
    { pid: 12, cwd: "/wt2", cmd: "sleep 9" },
    { pid: 13, cwd: "/main", cmd: "bash" },
    { pid: 14, cwd: "/wt", cmd: "self" },
  ]
  assert.deepEqual(procsInside("/wt", procs, [14]), [
    { pid: 10, cmd: "vim a.txt" },
    { pid: 11, cmd: "go test" },
  ])
  assert.deepEqual(procsInside("/wt/none", procs), [])
})

test("bashDecision: destructive operations ask", () => {
  assert.equal(bashDecision("git push -f origin main", opts()).decision, "ask")
  assert.equal(bashDecision("git push --force-with-lease origin main", opts()).decision, "ask")
  assert.equal(bashDecision("git reset --hard HEAD~1", opts()).decision, "ask")
  assert.equal(bashDecision("git clean -fdx", opts()).decision, "ask")
  assert.equal(bashDecision("git push origin main", opts()).decision, "allow")
  assert.equal(bashDecision("git commit --amend", opts()).decision, "allow")
  assert.equal(bashDecision("rm -rf /", opts()).decision, "allow") // not git's business
})

test("bashDecision: detached shell launches are denied with the shared message", () => {
  const msg =
    "Detached shell launches are blocked. Use the Bash tool's run_in_background option so the harness tracks the process and notifies on exit; do not background with & or nohup/setsid/disown."
  const denied = [
    "( sleep 600; ./run-suite.sh ) &",
    "(sleep 600; ./run-suite.sh)&",
    "nohup ./run-suite.sh > out.log 2>&1",
    "setsid ./run-suite.sh",
    "make test && disown %1",
    "./run-suite.sh &",
    "./run-suite.sh > out.log 2>&1 &",
    "./run-suite.sh &   ",
    "sleep 9 & echo started",
  ]
  for (const cmd of denied) {
    const d = bashDecision(cmd, opts())
    assert.equal(d.decision, "deny", cmd)
    assert.equal(d.reason, msg, cmd)
  }
})

test("bashDecision: normal commands, &&, 2>&1, >&, &> and quoted & are allowed", () => {
  const allowed = [
    "go test ./...",
    "make build && make test",
    "make build || echo failed",
    "cat file | grep x",
    "go test ./... 2>&1 | tail -20",
    "go test ./... >&2",
    "go test ./... &> out.log",
    "cat <&3",
    "git status",
    'echo "R&D notes"',
    "echo 'a & b'",
  ]
  for (const cmd of allowed) assert.equal(bashDecision(cmd, opts()).decision, "allow", cmd)
})

test("bashDecision: run_in_background is not a command string, so the sanctioned route passes", () => {
  // The Bash tool's own flag is not part of the command; the command is plain.
  assert.equal(bashDecision("./run-suite.sh", opts()).decision, "allow")
})

test("bashDecision: a deny in an early segment beats an ask in a later one", () => {
  assert.equal(bashDecision("git add BOARD.json && git push -f origin main", opts()).decision, "deny")
})

test("pushNotification: every successful push notifies, naming the branch it moved", () => {
  const base = { branch: "main", output: "main -> main", remotes: ["origin"], sha: "abc1234", subject: "feat: thing" }
  assert.deepEqual(pushNotification({ ...base, cmd: "git push origin main" }), {
    title: "Pushed to main",
    message: "abc1234 feat: thing",
  })
  // an explicit ref names the branch, remote first or not
  assert.equal(pushNotification({ ...base, branch: "feature", cmd: "git push origin feature" })?.title, "Pushed to feature")
  assert.equal(pushNotification({ ...base, branch: "feature", cmd: "git push -u origin feature" })?.title, "Pushed to feature")
  assert.equal(pushNotification({ ...base, branch: "feature", cmd: "git push HEAD:main" })?.title, "Pushed to main")
  // a bare remote name is not a ref — the branch itself still names it
  assert.equal(pushNotification({ ...base, branch: "feature", output: "", cmd: "git push -u origin" })?.title, "Pushed to feature")
  // no ref: the ref line git printed is the authority (the hook's own checkout
  // may be another one), and only then does the current branch fall back
  assert.equal(
    pushNotification({ ...base, branch: "main", output: "  a1b2c3d..e4f5a6b  better-ntfy -> better-ntfy", cmd: "git push" })?.title,
    "Pushed to better-ntfy",
  )
  assert.equal(
    pushNotification({ ...base, branch: "better-ntfy", output: "* [new branch]      better-ntfy -> better-ntfy", cmd: "git push" })?.title,
    "Pushed to better-ntfy",
  )
  assert.equal(pushNotification({ ...base, branch: "feature", output: "", cmd: "git push" })?.title, "Pushed to feature")
  assert.equal(pushNotification({ ...base, output: "", cmd: "git push" })?.title, "Pushed to main")
  // nothing pushed, nothing to say
  assert.equal(pushNotification({ ...base, output: "Everything up-to-date", cmd: "git push" }), null)
  assert.equal(
    pushNotification({ ...base, output: "! [rejected] main -> main (non-fast-forward)", cmd: "git push" }),
    null,
  )
  assert.equal(pushNotification({ ...base, sha: "", cmd: "git push" }), null)
  assert.equal(pushNotification({ ...base, cmd: "git status" }), null)
})
