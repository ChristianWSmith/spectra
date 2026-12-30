# CLAUDE.md

Project instructions for Claude Code in this repo. The full project guide is
`AGENTS.md`; this file holds the rules that must hold in every session.

## The dev instance is free to break (pre-release)

Until the first release, ASSUME the owner is fine with breaking changes to his
dev instance: its database, sidecars, settings and imported matches. Do not ask
permission for them and do not soften them. Say in one line what has to be wiped
or re-imported, and carry on.

DO NOT write code for data or behaviour from older commits:

- no fallback, migration, upgrade path or compatibility branch;
- no check, message or "unknown" state whose only purpose is data written by an
  earlier commit;
- no fixture or test that pins how an old layout is handled;
- no comment describing what the code or format used to be.

Write for the current layout only. Guards against truly corrupt files stay, and
so do real unknowns in a demo itself (for example, encrypted voice with no key).
"Break freely" covers the dev instance's data. It does not cover the owner's demo
files, the golden demos, uncommitted work or git history.

Put this rule in every subagent brief that touches stored data or a format. The
version-number side of it is in `AGENTS.md`, "Versioning: build the machinery,
freeze every VALUE until release".

## Subagents run on Haiku only

Every Agent call specifies `model: "haiku"`. Do not use Opus or Sonnet for
subagents, and do not omit the model, since an omitted model inherits the
parent's. Reason: the 2026-11-20 session exhausted the account's 5-hour limit
with Opus and Sonnet workers. A PreToolUse hook (`.claude/hooks/require-haiku-agent.py`,
wired in `.claude/settings.json`) refuses any other model, so a violation fails
at the call rather than running.
