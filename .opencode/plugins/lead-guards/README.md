# lead-guards

OpenCode **server plugin** (V2 API): the counterpart of
`.claude/hooks/dispatch-gate.py` and `.claude/hooks/bash-guards.py` — the
process guardrails for the lead-developer agent, enforced at the point of
action instead of by prompt alone.

## What it enforces

1. **Dispatch gate** — `ctx.tool.hook("execute.before")` on `subagent`.
   Every NEW dispatch (a call with `sessionID` is a continuation and passes
   untouched) executes with an absolute `DEADLINE (wall clock): …` line
   appended to the brief:
   - computed from the brief's `BUDGET: <n>m|h` marker when present;
   - otherwise defaulted by agent (`explore` → 45 min, everything else →
     120 min) with a note telling the lead to state `BUDGET:` next time —
     the goal is that every dispatched subagent has a deadline, not that the
     lead typed it;
   - a `work in <path>` naming a missing path gets a warning appended
     (workers are told to report back, not to create their own worktree).

   OpenCode's tool hook can *replace* input but not deny, so the gate
   corrects rather than blocks; the Claude `PreToolUse` hook blocks with the
   same reasons instead. Pure logic: `guards.ts` `gateDispatch`.

2. **Bash guards** — `ctx.permission.hook("evaluate")` on `shell` (the hook
   runs for `allow` and `ask` decisions, so it can flip either):
   - **deny**: an explicit `git add` naming `BOARD.json`/`WORKING-DOC.md`, a
     force-add sweep (`git add -f .`/`-A`), and `git worktree remove` of a
     worktree listed on a **live** board item (cross-reads `BOARD.json`), and
     `git worktree remove` of a worktree that still has a live process with its
     cwd inside it (one `/proc` scan; the refusal names the PIDs);
   - **deny**: detached shell launches — `( ... ) &`, a trailing `&`, and
     `nohup`/`setsid`/`disown` — background work must use the Bash tool's
     `run_in_background` option so the harness tracks it;
   - **ask**: `git push --force*`, `git reset --hard`, `git clean -f*` —
     destructive operations need the owner's authorization.

   Pure logic: `guards.ts` `bashDecision`.

3. **Push notification** — `ctx.tool.hook("execute.after")` on `shell`: a
   successful `git push` sends
   `scripts/notify-owner -t "Pushed to <branch>" -m "<sha> <subject>"`
   (fire-and-forget; failed, rejected and up-to-date pushes are silent, a
   missing notifier never surfaces as a hook failure, and the notifier
   itself is silent — still exit 0 — when `SPECTRA_NTFY_TOPIC` is unset in
   the process environment, which is where the ntfy topic lives: it is
   never stored in the repo).
   Pure logic: `guards.ts` `pushNotification` (`pushedBranch` picks the
   branch: the command's own ref, else the `src -> dst` ref line git
   printed, else the current branch).

Rules deliberately NOT enforced here (they stay prompt-level judgment):
the push-to-main test-suite gate, the lead's own trivial one-liner edits,
and subagent deadline extensions after dispatch.

## Loading

No `package.json` on purpose: OpenCode's documented fallback loads the
directory's root `index.ts`, and the bare `@opencode/plugin` import resolves
from the **host**. `.opencode/plugins/` loads automatically.

## Dev (node_modules is gitignored)

`npm install --no-save` with no `package.json` prunes packages not named in
the command — always install everything in ONE shot:

```sh
npm install --no-save @opencode/plugin@2.5.1 typescript @types/node @types/json-schema
npx tsc --noEmit          # strict, no skipLibCheck
node --test guards.test.ts
```

## Verify loading

```sh
grep -a 'loading plugin.*lead-guards' ~/.local/share/opencode/log/opencode.log
```

Expected INFO line: `msg="loading plugin" id=<repo>/.opencode/plugins/lead-guards entrypoint=file://<repo>/.opencode/plugins/lead-guards/index.ts`,
plus stdout `[lead-guards] loaded: dispatch gate + bash guards + push notify for <repo>`
on a foreground server's output. Saves reload automatically (nudge with
`opencode reload` or a `touch index.ts`).

## Quick checks (no session needed)

```sh
# permission evaluate: what would the guards decide for this command?
# ( exercised live by running the command in a lead session )
```

Unit tests cover the decision tables (`guards.test.ts`); the wiring itself
is exercised by the hook types from `@opencode/plugin@2.5.1`, which
`npx tsc --noEmit` validates against.
