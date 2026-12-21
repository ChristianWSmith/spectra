# board-check

OpenCode **server plugin** (V2 API): the counterpart of
`.claude/hooks/board-check.py`. When a top-level session of this location
goes idle, it runs the same `BOARD.json` checks as the Claude Stop hook and,
if something was left behind, pushes the reason back into the session so the
lead picks the work up again.

## Why a plugin, and how it differs from the Claude hook

Claude Code has a **Stop hook**: the model tries to end its turn, the hook
returns `{"decision": "block", "reason": ...}` and the model continues the
*same turn* with the reason in front of it. OpenCode V2 has no turn-end hook
— its session hooks (`prompt`, `context`, `tool.execute.*`,
`permission.evaluate`, …) never intercept going idle — so the equivalent is
built from the session execution lifecycle:

| Claude Stop hook (`board-check.py`) | OpenCode (`board-check` plugin) |
|---|---|
| fires when the main agent stops | `session.execution.succeeded` (verified live on v2.5.1: `session.idle` and `session.status` exist in the event schema but are **not** published to `ctx.event.subscribe`; the execution lifecycle always is, and `succeeded` lands when the assistant's message completes). Scope: top-level sessions only, resolved per session through `Session.Info.parentID` and `Session.Info.location.directory` (events carry no `location`, so this is what keeps other projects on the shared service untouched; Claude's Stop fires on the main agent too) |
| reason returned in-turn | `ctx.session.synthetic(...)` — a harness-authored inbox item that wakes the session; the reason arrives as a new message, so the nudge is a **new turn**, not a block inside the old one |
| `stop_hook_active`: one nudge per turn | per-session **nudge cycle**: after a nudge, the end of the nudge's own run is skipped, so a nudge can never re-trigger itself; the next fresh check happens on a turn started by something else (owner prompt, subagent report). End signals are paired with `started`, so a duplicate end for one run is ignored |
| `background_tasks` = in-flight subagents | child sessions of this session between `session.execution.started` and its end event |
| `CLAUDE_PROJECT_DIR` / event `cwd` | `ctx.location.directory`, repo root resolved with `git rev-parse --show-toplevel` |
| exit 2 / JSON `decision: block` | `ctx.session.synthetic({ sessionID, text })`, logged as `[board-check] nudged …` |

Everything else — the `git ls-files` untracked guard, the missing-board /
invalid-board / shape checks, the ready · stale-running-worktree · deadlock
checks (a running item is nudged only when the worktree it declares is gone —
a paused subagent's live worktree never trips it; see board.ts for why the old
running-vs-in-flight count comparison was removed), running needs a live owner
(a running item with no agent is an orphan, a running item with an agent that
the reconcile record does not list is stalled), a done or queued item whose
worktree still has a live process inside it, the reverse dispatch
check (subagents in flight with no `running`
item on the board — the board is the recovery record), and the exact
wording of every reason — lives in `board.ts`, a direct port of the
Python, and is pinned by `board.test.ts`.

## Startup context (session-start)

board-check also owns the session-start ritual. On the **first prompt of a
fresh top-level session** of this location it prepends the repository
state: branch + HEAD (the session's starting branch), `BOARD.json` /
`WORKING-DOC.md` presence with a one-line board summary (status counts,
queued blockers), worktree state (stale = not on any live board item), and
`.git/info/exclude` kept current with both names. When a previous
session's files exist, the context instructs the lead to **ask the owner
first: resume or discard** — resume = read both files and catch up;
discard = delete both and retire the previous session's worktrees (from
the union of board-referenced and on-disk ones), after verifying each for
unmerged or uncommitted work.

Claude's counterpart is `.claude/hooks/session-start.py` (a `SessionStart`
hook whose stdout becomes context). OpenCode has no SessionStart event, so
the `session.hook("prompt")` injection is the equivalent — the one
structural difference: the text is prepended to the owner's first prompt
rather than arriving as separate context. Injection is skipped for child
sessions, other locations, sessions that already have messages (plugin
reload / `--continue`), and prompts carrying attachments (attachment
mention offsets would shift).

## Loading

No `package.json` on purpose: OpenCode's documented fallback loads the
directory's root `index.ts`, and the bare `@opencode/plugin` import resolves
from the **host** (no `node_modules` needed at runtime). `.opencode/plugins/`
loads automatically; no `opencode.json` entry is needed.

## Dev (node_modules is gitignored)

`npm install --no-save` with no `package.json` prunes packages not named in
the command — always install everything in ONE shot:

```sh
npm install --no-save @opencode/plugin@2.5.1 typescript @types/node @types/json-schema
npx tsc --noEmit          # strict, no skipLibCheck
node --test board.test.ts
```

## Verify loading

```sh
grep -a 'loading plugin.*board-check' ~/.local/share/opencode/log/opencode.log
```

Expected INFO line: `msg="loading plugin" id=<repo>/.opencode/plugins/board-check entrypoint=file://<repo>/.opencode/plugins/board-check/index.ts`.
The plugin's own stdout (`[board-check] loaded: watching BOARD.json for <repo>`) shows on a foreground
server's output (`opencode serve --print-logs`), not necessarily in the service log.
The entry file and `board.ts` are watcher-subscribed, so saves reload
automatically (nudge with `opencode reload` or a `touch index.ts`).

## Live check (once, by hand)

With a `BOARD.json` at the repo root containing a queued item with no
blockers, end a turn in a top-level session: the plugin logs
`[board-check] nudged <session>` and the session receives a message ending
`Update BOARD.json before ending the turn.` — and, because the nudge's own
turn-end is skipped, no second nudge follows until something else starts a
turn. Never point a live board with ready items at a session you do not want
nudged; the plugin checks every top-level session of this location.
