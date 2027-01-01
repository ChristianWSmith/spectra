# AGENTS.md

Guide for AI agents (and humans) working in this repository. This is a
Wails v3 desktop app (*A powerful, feature-rich CS2 demo viewer and match
analysis toolkit.*; Go services + Svelte 5 frontend): single Go
module in `src/`, GitHub Releases distribution, framework in-app
auto-updater.

**The project root is `src/`: all relative paths and raw
`go`/`npm`/`wails3`/`golangci-lint` commands in this document are
relative to `src/`; `make` targets run from the repo root via the
forwarding Makefile.** Exception: `scripts/…`, `.opencode/…`, `.claude/…`,
`.github/`, `roadmap/` and the repo-root `Makefile` are repo-root-relative (the
make targets run them from the repo root, and `scripts/heavy-test` etc.
are only reachable from there).

Product vision, philosophy, and feature policy: see `PRODUCT.md` at the
repo root — it is the authority on what Spectra is and isn't. The
roadmap execution plan (with per-item research reports and completion
checkboxes) is `roadmap/PATH.md`.

**Pre-release: the owner's dev instance is free to break** (owner,
2026-12-30). Assume breaking changes to it are fine, without asking: say
in one line what must be wiped or re-imported. DO NOT write code, checks,
messages, tests, fixtures or comments for data written by older commits:
no fallbacks, no migrations, no compatibility branches. Write for the
current layout only. Corruption guards stay. The version-number side is
under "Versioning: build the machinery" below.

**Roadmap work happens only on explicit request.** Assume any ad-hoc
request does NOT pertain to the roadmap unless the product owner says
otherwise: do not search `roadmap/` to check whether the change maps to
a roadmap item, do not tick `PATH.md` checkboxes, and do not fold a
request into roadmap execution. When it is time to work the roadmap,
they will be explicit about it.

Supported platforms: **Linux, Windows** (desktop only). The stock
Wails mobile scaffolding (iOS/Android) is removed from `build/` and
gitignored — `wails3 update build-assets` may re-extract it locally; do
not commit or wire it up.

## Commands

```sh
make build          # wails3 build → src/bin/spectra (bootstraps pinned wails3 CLI)
make run            # build + run the DEV instance (<repo>/.xdg, see "Instance isolation")
make run PERSONAL=1 # same, against the personal install (~/.config, ~/.local/share, ~/.cache)
make dev            # hot reload: wails3 dev (Go rebuilds + Vite dev server), dev instance
make build-assets   # regenerate platform metadata from build/config.yml
make bindings       # generate the Wails bindings the frontend build imports (gitignored)
make test           # go test -short ./...   (CI's test command)
make test-golden    # the long golden tests, without -short (90 min): the ones `make test` skips; lists the golden checks skipped for missing CS2 geometry
make test-auto-fast # vet + lint + the tests the change set selects, speed-first profile
make test-auto      # vet + lint + the tests the change set selects, confidence-first profile
make test-select    # print that selection plan (PROFILE=fast|normal, JSON=1, VERBOSE=1); runs nothing
make lint           # golangci-lint via go tool; version lives in go.mod
make fmt            # gofmt -w .
make vet            # go vet ./...
make deadscan      # report-only dead-code scan: Go, frontend JS/Svelte, CSS (never edits)
make package        # platform release payload (binary on Linux/Windows — `package` is `build` there; see Makefile)
make artifact       # produce the release asset the updater downloads for this OS
make artifact-name  # print that asset's name (CI uses it for the artifact name)
make deps           # ensure dev toolchain: wails3 CLI at go.mod's pin, Node 22+
make linux-deps     # apt install GTK4 + WebKitGTK 6.0 build deps (Linux only)
make cs2find ARGS='find --prefix sounds/weapons/c4/'  # in-repo dev tool (read-only VPK search/decode; cs2find --help)
make deep-clean CONFIRM=1   # DESTRUCTIVE: wipes the dev instance's data+config+cache dirs (library DB included); runs `clean` FIRST (bin/dist/bindings), then without CONFIRM=1 prints the listing and refuses (also refuses while spectra runs); add PERSONAL=1 for the personal install
```

**`WINE=1` (Linux only): the same targets for the Windows app, under Wine.**
`make build WINE=1`, `make run WINE=1`, `make test WINE=1`, `make lint WINE=1`,
`make test-full WINE=1`, `make clean WINE=1` and the other targets of
`scripts/make/wine.mk` build, analyse, test or run `spectra.exe` in the prefix
`<repo>/.xdg/wine` with its data in `<repo>/.xdg/windows`, never `~/.wine` and never
the Linux instance's data. Each Wine run stops its own `wineserver` afterwards.
Linters and dead-code scans run as host-built Linux tools that analyse the
Windows build. `make linux-deps` refuses `WINE=1`, and so does any
other target that is not in the list in `scripts/make/wine.mk`; the refusal says why.
`make clean WINE=1` deletes the Windows instance's library too.

On Windows the same targets run from PowerShell or cmd: the Makefiles locate
a POSIX shell for the recipes themselves (Git for Windows' bundled sh.exe and
its coreutils, or any sh.exe already on PATH — `scripts/make/shell.mk`), and
`make run` starts `bin/spectra.exe`.

`make run`, `make dev` and `make deep-clean` use the development instance
by default (`<repo>/.xdg/`, see "Instance isolation (XDG)"). Each run prints
one `spectra: ... data dir ...` line naming the directory in use. A fresh
checkout's first `make run` therefore starts with an empty library: the
personal install is never touched unless `PERSONAL=1` is given.

**Non-interactive replay probe session** (frame-time numbers without a GUI
operator): `make probe-matches` lists the dev library's most recent match ids
(read-only sqlite query); `make probe-run MATCH=<id> [SECS=20]` builds and
launches the dev instance on `#/replay/<id>?probe=1` (autoplays), and the app
quits on its own `SECS` seconds after play start. The report is written to
`<repo>/.xdg/data/spectra/probe/latest.json` (plus a timestamped copy
`probe/<YYYYmmdd-HHMMSS>-<id>.json`); the path is printed on the way out. The
report carries `reason`, `matchId`, `summary` (aggregates, `phases`, `marks`),
`timeline` (per-frame entries with the marks before each frame) and
`markEvents`. Mechanics: `probesink.go` and
`frontend/src/lib/replay/probereport.js`; the probe itself is documented in
`frontend/src/lib/replay/frameprobe.js`. `EXP=a,b` on probe-run enables dev-only
experiment switches (`frontend/src/lib/replay/expflags.js`; `summary.jank` is the
frames-≥25 ms share after 3 s). `NAV=1` starts on `#/?probe=1` and navigates to the
replay 2 s after boot (the in-app path, via the dev-only `SPECTRA_PROBE_NAV`); the staggered warm walk (lib/warm.js) is measured in every report as `summary.warmWalk` (`steps` per view, `walkJank` = frames >= 25 ms inside the walk; `frontend/src/lib/warmwalkprobe.js`), so a before/after walk run is `make probe-run MATCH=<id> NAV=1`; `FULLSCREEN=1`
starts the window fullscreen (`SPECTRA_WINDOW_FULLSCREEN=1`, the jank repro switch).
`CLOSE_REOPEN=C,R` (dev-only, `SPECTRA_PROBE_CLOSE_REOPEN`) closes the replay C s after play start and reopens it R s after (the demo-close repro; `frontend/src/lib/replay/closereopenprobe.js`): marks `cycle.*` record the AudioContext state and engine presence before and after the close.
`SWITCH=1` (`make probe-run MATCH=<id> SWITCH=1 [SECS=40]`, dev-only `SPECTRA_PROBE_SWITCH=<id>`, `frontend/src/lib/replay/switchprobe.js`) is a match-only run with no replay: it starts on the library, opens `#/match/<id>`, switches to the library and back, and writes one report at the end whose `switches` section has a frame window per switch (`steps`: `durationMs`, `frames` with `n`, `medianMs`, `p95Ms`, `maxMs`, `jank`) and the `switch.*.start`/`.end` marks. It overrides `NAV`.

### The canonical full suite

`make test-full` is the one full suite. It is reserved for the run before a push to
main; commits and normal integrations use `make test-auto-fast`. It runs, in order:

1. `make vet`, `make lint`, `make test` (Go). Before a push to main, also run
   `make test-golden`: the golden tests that `make test` cannot run (the
   `-short` skip), without `-short`. It needs the CS2 render geometry for the
   golden checks; without it the tests skip and the run prints their names, so
   read that list before a push.
2. the dead-code scans (`make deadscan` performs these two between the
   Go and the frontend halves): `go run ./cmd/deadscan -js
   frontend/src,frontend/test` and `cd frontend && node
   scripts/deadscan.mjs`.
3. `cd frontend && npm test`: generates the builtin sources, then the node unit suite
   (`src/**/*.test.js` plus `scripts/deadscan.test.mjs`).
4. `npm run test:dom`: every jsdom harness (`test/*.dom.mjs`). A harness fails on a
   non-zero exit **or** any `FAIL`/`UNCAUGHT` line, because a harness can print a failure
   and still exit 0, **or** on executing fewer checks than its pinned floor: the runner
   counts each harness's checks with `countChecks` as it goes and compares them against
   `EXPECTED` — both from `test/driverchecks.mjs` — so a harness that silently loses
   checks, a new driver that never opted in, or a stale floor for a deleted driver
   fails the sweep. `scripts/test-dom.mjs` is the runner; CI calls the same
   script.
5. `npm run build`: the production build (Svelte compile, Vite, no circular-import errors).
   The suite generates the Wails bindings first (`make bindings`, ~2 s): they are
   gitignored and only a `wails3 build`/`dev` produces them, so a checkout that has
   never been built would otherwise run the whole suite and fail on this last step.

Not in the suite: `test/browser/*.browser.mjs` (needs a Chromium binary, run locally), and
the GUI checks (see Visual smoke tests). `npm run test:all` is the frontend half
(steps 3–5).

### Automatic test selection

`make test-auto-fast`, `make test-auto` and `make test-select` are a
convenience over the suite above — they select tests from the change set and
**never redefine `test-full`**, which stays THE complete suite. The selector is
`frontend/scripts/test-select.mjs`; it is generic (changed files, packages,
import edges, fallbacks), knows nothing about Spectra's features, and persists
nothing (both graphs are rebuilt per run, ~0.4 s, so no metadata can go stale).

- **Baseline** = the merge point with `main`, `BASE=<ref>` to re-baseline; the
  change set is that diff plus untracked, non-ignored files.
- **Both auto targets** run `make vet` + `make lint` first (fail-fast), then
  the selected tests — and run **nothing at all** when the change set is empty:
  "no changes" is information, not missing information. `FORCE=1` runs
  everything anyway.
- **Frontend build:** when the change set touches `src/frontend`, the auto targets also run
  `npm run build` (the warning-gated `vite build`, the same gate `make build` puts on the
  Svelte compile), after the frontend tests. It runs unlocked.
- **Locking:** the selector takes the heavy lock (`scripts/heavy-test`) only for the Go
  runs that load the machine: the full suite (`./...`), three or more packages after the
  dependency closure, or a package at or above the `HEAVY_DEPS` line (200 transitive
  dependencies; `internal/store`, `internal/extract` and `internal/metrics` are above it,
  `internal/annotation` and `internal/models` below). The vet/lint gate, the frontend node
  tests, the DOM harnesses and the frontend build run unlocked. A caller that wraps the
  whole target in `scripts/heavy-test` is safe (re-entry, see "Heavy work shares one
  machine" above).
- **`test-auto-fast` prunes on positive evidence only.** Go runs the reverse
  dependency closure of the changed packages as **whole packages** (dependents
  are never skipped, and there is no `-run` name filtering). A frontend test
  runs when an edge reaches it: the import graph (`scripts/modgraph.mjs`,
  shared with deadscan), a textual reference to the changed path or an
  ancestor directory (the edge that catches runtime file reads and string-built
  dynamic imports), or a stem pair (`foo.js` ↔ `foo.test.js`). A test with no
  edge is excluded with the printed reason `no-edge-found` — never called
  irrelevant, and never proof that it is unaffected.
- **`test-auto` adds what a graph cannot see**: tests that read the filesystem
  and tests with unresolvable or dynamic imports always run, co-located tests
  run, a selection reaching 80 % of the entries becomes the suite, and Go runs
  `./...` — the native test cache (content-keyed, and it records file reads)
  is the impact analysis there, and it is more accurate than any graph.
- **Fallbacks only broaden.** A Go module manifest (`src/go.mod`, `go.sum`),
  unreadable git state, a Go source outside every package, or a frontend source no edge
  reaches → that language's full test set. Every fallback taken is listed in the plan.
  **A non-Go file never runs the full Go suite.** A docs, Makefile, golden, frontend or
  other file runs only the Go packages that embed it (`go list`'s `EmbedFiles`, then the
  package's dependents, as for Go code) or whose source names it: the basename, a path
  tail, or a directory glob (`dir/*`). Comments do not count as reads. No such package
  means no Go test, and the plan says `no-go-reader`.
- **`make test-select [PROFILE=fast|normal] [JSON=1] [VERBOSE=1]`** prints
  the plan and runs nothing (no gates, no tests) — the diagnostic surface.
  `VERBOSE=1` lists every selected and excluded test file; `JSON=1` is the
  machine-readable form for agents: read `fallbacks` and escalate to
  `make test-full` when it is non-empty.
- **Accuracy is measured, not assumed**: `node frontend/scripts/test-select.mjs --audit 5`
  samples recent commits, runs **both profiles' selections and the whole
  suite** for each in a throwaway worktree, and classifies every failure a
  selection missed by re-running it at the commit's parent — a **baseline
  omission** (already failing before the change) is reported, a **regression
  miss** (introduced by the change) fails the audit. A green selected run
  alone says nothing about what was excluded.

**DOM harness caches live in `frontend/.dom-cache/<driver>/`, never under
`node_modules/`.** A harness compiles its mirror files into that directory, relative to
the checkout it runs from (`frontend/`). Because the directory belongs to the checkout, two
worktrees never share compiled output even when they symlink the same `node_modules`.
Put any new harness's cache there too (`join('.dom-cache', '<driver>')`), and keep
`.dom-cache/` in `frontend/.gitignore`. Do not write a harness cache into `node_modules`, a
path a symlinked install shares across worktrees.

**Heavy work shares one machine. Lock only what loads it.** Several agents work in
parallel on one 16-core, 15 GB box. `scripts/heavy-test <command>` takes ONE machine-wide
lock, so heavy runs queue behind each other across worktrees. Wrap a command in it only
when it is heavy:

- **Takes the lock:** the full suite (`./...`, `make test-full`), any `-race` run, a Go
  run of several packages, a Go test of a heavy package (200+ transitive dependencies, the
  selector's `HEAVY_DEPS`: `internal/store`, `internal/extract`, `internal/metrics`, the
  root package), and memory-heavy renders or probes.
- **Does not take the lock:** `make vet lint` (measured with a warm cache: the full repo
  lints in about 5 s at about 256 MiB peak, a store test build peaks at about 370 MiB), a
  single light Go package test (`internal/annotation`: about 110 MiB test build), the
  frontend node tests (`npm test`, `node --test`), the DOM harnesses (`test/*.dom.mjs`,
  `npm run test:dom`), a frontend build, git, grep.
- **Rule for a new case:** if it loads many Go packages, compiles with the race detector,
  or holds gigabytes of memory, wrap it; otherwise do not. Measure a package before you
  add it to the heavy set (`/usr/bin/time -v` or a `getrusage` wrapper; build peak with
  `go test -short -run '^$' ./pkg/`).

Wrapping is re-entrant: `scripts/heavy-test` exports `SPECTRA_HEAVY_HELD=1`, and a nested
`heavy-test` inside it passes straight through, so a caller may wrap a whole make target
without deadlocking on its own inner steps. The auto targets take the lock themselves (see
Automatic test selection), so `make test-auto-fast` needs no wrapper.

- Heavy Go run from `src/`:
  `../scripts/heavy-test go test ./internal/store/ -run '^TestName$' -count=1`.
- Select tests. Quote the `-run` regex, which keeps the shell from reading `|` as a pipe,
  and anchor it (`'^TestName$'`). Never run a whole Go package from a worker branch
  unless the change needs it.
- Run the DOM harnesses that cover your change from `src/frontend`:
  `node scripts/test-dom.mjs test/<name>.dom.mjs`. They run in parallel up to a fixed
  count (`SPECTRA_DOM_JOBS`, default in `scripts/test-dom.mjs`); `SPECTRA_DOM_SERIAL=1`
  forces one at a time.
- Never run `make test-full`, `npm run test:dom`, or `npm test` from a worker branch. The lead
  checks a normal integration with `make test-auto-fast`, and runs the full suite only before a
  push to main.

`make test` / `make vet` / `make lint` create a stub `frontend/dist/` when
missing so `//go:embed` compiles on a fresh clone; the first real build
replaces it. The `wails3` CLI is required on PATH for build/package (the
stock Taskfiles shell out to it) — `make deps` handles that (it also checks
Node is 22+ and warns on missing Linux WebKitGTK libs), and
the Makefile prepends `$(go env GOPATH)/bin` to PATH.

### Visual smoke tests (Linux/KDE)

**GUI testing is only done on request — never by default.** The human
runs live-app checks; agents verify with builds and unit tests only
(`npm run build`, `node --test`, `make test`/`vet`/`lint`) unless the
user explicitly asks them to drive the GUI. The reason: several agents
typically work on this repo in parallel (worktrees on one machine); a
launched app steals focus, and `xdotool`/`spectacle` will click and
screenshot whichever window is frontmost — usually another agent's. So
even when asked, only run GUI checks in a solo pass after any parallel
agents have finished.

Interactive UI checks (on request) drive the live app with `xdotool`
and screenshot with `spectacle`. On KDE the app must run on
**X11** (native Wayland windows are invisible to xdotool), detached
(tool runners kill background process groups when a command times out):

```sh
REPO=$(git rev-parse --show-toplevel)
export XDG_CONFIG_HOME=$REPO/.xdg/config
export XDG_DATA_HOME=$REPO/.xdg/data
export XDG_CACHE_HOME=$REPO/.xdg/cache     # per-worktree instance — see "Instance isolation (XDG)"
setsid -f env GDK_BACKEND=x11 ./src/bin/spectra >/tmp/spectra.log 2>&1
sleep 5
WID=$(xdotool search --class "spectra" | head -1)
xdotool windowactivate "$WID"
xdotool mousemove X Y click 1            # X11 logical coords
xdotool type --delay 60 "text"
xdotool key Return
spectacle -b -n -o /tmp/shot.png         # then Read the PNG
```

- Click targets come from reading a prior screenshot, not window
  geometry: screenshots are physical pixels and the screen scale
  (~1.14× here) makes them drift from xdotool's logical coordinates.
  `xdotool mousemove` is **screen**-absolute: add the window origin
  (`xdotool getwindowgeometry --shell`, which also gives the logical
  size to derive the scale) to in-window coordinates, and mind that
  the screenshot includes the titlebar (~31 logical px at top).
- Input injection needs KWin's EIS permission — the one-time "Remote
  Control" prompt (tick "Always allow") writes
  `XwaylandEisNoPromptApps=xdotool` into `~/.config/kwinrc`.
- Kill with `pkill -x spectra` — never `pkill -f src/bin/spectra`
  (nor the old `pkill -f bin/spectra`, which still substring-matches
  the path but can match the invoking shell's own command line).
- If other instances may be alive, kill by recorded PID instead (e.g.
  `xdotool getwindowpid $WID`, then `kill <pid>`) — bare
  `pkill -x spectra` kills **every** instance (see "Instance isolation
  (XDG)").
- Known quirk: the KWin titlebar can steal the first click after
  activation; verify effects with a screenshot after each step.

All perf figures and visual smoke runs are Linux/X11 only — Windows
timings are unmeasured.

**New worktrees:** `scripts/new-worktree NAME [BASE]`. It leaves the golden demos out of the
checkout and links `golden/` to the main checkout's copy, which is read-only by rule.

**Never `git stash` in this repo (owner, 2026-12-14).** `refs/stash` is
repo-global: it is shared by EVERY worktree, so concurrent stashes collide —
one agent's `stash pop` has already grabbed another agent's entry and leaked
its files into the wrong tree (incident, 2026-12-14), and an unrelated owner
stash lives in this repo whose pop would destroy owner work. Agents do not
run `stash push/pop/apply/drop` at all (briefs say so; there is no
per-worktree stash in git to fall back on). For a clean-tree baseline
comparison, use a detached temp worktree instead —
`git worktree add --detach /tmp/opencode/<name>-base <sha>` — and remove it
when done (the lead does the same; scratch work that must survive goes in a
commit on your own branch, never a stash).

## Warnings are errors

A warning from a build, compiler, linter, test or tool fails that step. The gates:

- Svelte: `src/frontend/svelte.config.js` `onwarn` fails the build on every compiler warning; `src/frontend/src/lib/svelte-warnings.test.js` compiles every `.svelte` under `src/` and `test/` and expects none.
- Everything else prints through `scripts/no-warnings.mjs`, which runs a step, streams its output unchanged, and fails it on a warning line (compiler `warning:`, `(!)`, `[vite-plugin-svelte]`, `npm WARN`, `DeprecationWarning`, `WARN`). It is wired into `npm run build`, `npm test`, `npm run test:dom`, and the Makefile `build` (so `run`, `package` and `artifact` too), `bindings`, `lint`, `vet`, `deadscan`, `test`, `test-golden`, `test-auto-fast` and `test-auto`. `make dev` prints warnings and keeps running. Frontend Tests runs `npm run build` in CI. A run that covers only part of a step (the auto selector) passes `--partial`, so it never reports an exception as stale.
- Its unit test: `node --test scripts/no-warnings.test.mjs` (from the repo root); `npm test` runs it too.

Fix the cause first. An exception is the last resort, and it is written in one of two places:

1. In the code, beside the cause: `// svelte-ignore <code> (<reason>)`, or the tool's own suppression comment with a one-line reason.
2. In `scripts/no-warnings.exceptions.json`, for output that cannot be suppressed at its source: `{"step", "pattern", "reason", "removal"}`. `pattern` is a regex matched against one output line, `step` is the name the make recipe or npm script passes to the wrapper, and `removal` says what would let us delete the entry.

An exception covers one warning in one place, never a category or a folder. An exception that matches nothing in a run of its step fails that run, so stale entries get removed.

## Instance isolation (XDG)

All runtime state lives in three XDG dirs, resolved exactly like the app
(`adrg/xdg`: env wins, then the defaults):

- `~/.config/spectra/` — `prefs.json` (the only file).
- `~/.local/share/spectra/` — `spectra.db` + `-wal`/`-shm` = **the imported
  library, IRRECOVERABLE**; `spectra.wbj` + `wbj/` = the write-back journal
  and its spill files, beside the DB and **IRRECOVERABLE too** (losing them
  loses acknowledged-but-unapplied Durable writes; the DB alone is still
  consistent); `demos/` (managed demo copies), `matches/<id>/`
  sidecars, `plugins/`, `tmp/`, `render/` (map render geometry),
  `probe/` (frame-probe reports, see the probe session below), `avatars/`
  (Steam profile pictures, fetched after an import), WebKitGTK
  `storage/`+`mediakeys/`, and on Windows `webview/` (the WebView2
  profile, see the Windows note below);
  `maps/ icons/ sounds/` (~76M) are re-extractable from the CS2 install in
  minutes; `map-renders/` (the high-res renders, one `<map>/` folder each,
  written only by the CS2 data dialog's Render) is re-made the same way.
- `~/.cache/spectra/` — WebKitGTK only (no Go code reads it).

The three `XDG_*` env vars relocate a whole instance at once (prefs, db,
sidecars, assets, WebKit profile; on Windows the WebView2 profile too, see
below).

**The make targets do this for you.** `make run`, `make dev` and
`make deep-clean` (src/Makefile) select `$REPO/.xdg/{config,data,cache}`
when the developer has not set an `XDG_*` variable; `$REPO` is the checkout
that make runs in (the root forwarder and `make -C src` both resolve to the
same `<repo>/.xdg`). Rules:

- An `XDG_*` variable set in the environment or on the command line wins
  (`XDG_DATA_HOME=/x make run`). A value equal to the standard default
  (`~/.config`, `~/.local/share`, `~/.cache`) counts as unset, because some
  desktops export those globally.
- `PERSONAL=1` (`make run PERSONAL=1`, `make dev PERSONAL=1`,
  `make deep-clean CONFIRM=1 PERSONAL=1`) runs against the personal install:
  nothing is exported and the app sees the environment as it is.
- The variables are passed only to the recipes that start or wipe the app
  (`run`, `dev`, `deep-clean`), never exported globally: `GOCACHE` derives
  from `XDG_CACHE_HOME` and `go env -w` settings from `XDG_CONFIG_HOME`, so
  builds and tests keep the normal Go cache. `dev` pins `GOCACHE` and
  `GOENV` to their normal values before setting the XDG vars, because
  `wails3 dev` compiles Go in that same environment.
- Steam/CS2 discovery does not use the XDG dirs (it reads `$HOME`, e.g.
  `~/.local/share/Steam`), so the dev instance still finds the real install.
- Windows: `$(CURDIR)`-derived paths are `C:/...` form, which Go accepts. The
  app sets the WebView2 profile (`WebviewUserDataPath`, `main.go`) to
  `<data dir>/webview` only when `XDG_DATA_HOME` is set. Without it the
  profile stays Wails' default `%APPDATA%\spectra.exe`, which the personal
  install and every `spectra.exe` share, so a dev build started outside make
  shares that profile.

**Convention: every agent-launched instance that is started without make
(GUI smoke, a dev binary run by hand) exports per-worktree
dirs first** (`$REPO` = worktree root; `make run` and `make dev` already do
this, so only direct binary launches need it):

```sh
export XDG_CONFIG_HOME=$REPO/.xdg/config
export XDG_DATA_HOME=$REPO/.xdg/data
export XDG_CACHE_HOME=$REPO/.xdg/cache
```

`.xdg/` is gitignored. This is what keeps parallel agents from clobbering
each other's prefs (kvstore prefs are last-writer-wins across processes)
and library db.

- **Seed assets once per worktree** so the required CS2 data screen
  stays closed:
  `mkdir -p .xdg/data/spectra && ln -s "$HOME/.local/share/spectra"/{maps,icons,sounds,render} .xdg/data/spectra/`
  — an isolated instance must **NOT** run extraction (writes go through
  the symlink into the real assets); `cp -r` the three dirs instead when
  extraction is what's being tested.
- **Never open another instance's live db** — `store.Open`'s restart
  repair marks every queued/running job failed, killing the other
  instance's in-flight jobs (`TestOpenMarksStaleJobsInterrupted` pins
  this as deliberate).
- **Coexisting instances:** kill by recorded PID (e.g.
  `xdotool getwindowpid $WID`) — bare `pkill -x spectra` kills every
  instance. `make dev` in a parallel worktree needs `WAILS_VITE_PORT`
  (Vite `strictPort: 9245`).
- **`make deep-clean` composes with this:** it resolves the same dirs, so
  `XDG_*=… make deep-clean CONFIRM=1` wipes exactly one instance. Plain
  `make deep-clean` (no `CONFIRM=1`) is NOT a harmless dry run: the target
  depends on `clean`, so it first deletes `bin/`, `dist/` and `bindings/`,
  then prints the dev instance's deletion listing and exits 1 without
  `CONFIRM=1`. `make deep-clean run` cleans the same way and reaches `run`
  only when `CONFIRM=1` is given (otherwise it stops at the listing).

## Layout

The table below lists both repo-root entries (`AGENTS.md`, `CLAUDE.md`,
`README.md`, `PRODUCT.md`, `CS2.md`, `CS2-CONSTANTS.md`, `LICENSE`, `golden/`, `roadmap/`,
`scripts/`, `.github/`, `.opencode/`, `.claude/` and the root forwarder
`Makefile`) and `src/`-relative project
paths (everything else) — resolve project paths against `src/`.

| Path | Role |
|---|---|
| `main.go` | composition root: app + services + window + updater wiring; takes the data-folder lock (`internal/datalock`) first; calls the command-line hooks (`parseCommandLine`, `refuseHeldCommand`, `runCommandModes`) |
| `cli_flags.go`, `cli_extract.go`, `cli_import.go`, `cli_extract_progress.go` | the command-line modes (`-import`, `-extract`, `-render`, `-export-data`, `-import-data`, `-skip-first-run-prompt`). Build tag `!production`: dev builds and `go test` only. `cli_release.go` (tag `production`) is the stub: a release binary takes no flags, ignores its arguments and always opens the window |
| `appservice.go` | `AppService` — frontend-callable methods (`GetVersion`, `SaveWindowSize`) and the update-check flow |
| `libraryservice.go` / `matchservice.go` | `LibraryService` / `MatchService` — the M1 frontend API surface (import/list/jobs/inspectors; match/scoreboard/rounds/events/chat) over `internal/store` |
| `metricservice.go` | `MetricsService` — metric definitions, the save gate forwarder, metric runs and the metric state reads (`metriccompute.go` owns `GetMetricComputeState` / `GetMetricStatesBatch` / the run registry; nothing computes ahead of a read) |
| `componentservice.go` | `ComponentService` — user components, placements (`layout_placements`) and builtin overrides (`builtin_overrides`) |
| `internal/metrics` | the metric gate (`GateSQL`, `CheckRawSave`), the raw-SQL run path (`RunRaw`) and the read gate (`ReadGate`, installed by `main.go`: a value read computes exactly the units it is missing or behind); `eagertest` keeps the sweep-era eager full compute for tests only |
| `internal/models` | normalized domain types + read DTOs — the contract between extract, store, and the bindings |
| `internal/store` | SQLite (modernc, single-writer, WAL) + embedded baseline schema (`schema.sql`, applied on every Open) + batch writers/queries; scrubs NUL bytes on every write. Every write is an op on the ordered writer and every read takes the read fence first — see "Write-back (every write is an op)" under Conventions |
| `internal/writeback` | the ordered writer itself: the FIFO op queue, batching and the fail-stop rules, the read fence (`Fence`/`FenceOps`), the record-kind registry and the journal (`spectra.wbj` + `wbj/`); the store depends on it, never the other way round |
| `internal/extract` | demoinfocs v6 engine: handlers → `models.ExtractedMatch`; `Parse(ctx, r, progress)`; unit-tested accumulator |
| `internal/library` | import pipeline: hash/dedupe, zstd sniff, bounded worker pool (FIFO claims; the admission bound reads the shared budget's LIVE size — the `parallel_work` pref via `budget.Size`, so a resize applies to jobs already queued, and `Importer.Wake` pokes parked workers on a grow; every claimed job also takes ONE machine-wide work token from `internal/budget` for its whole body), cancellation, `spectra:*` events |
| `internal/floors` | the floor map: standable heights on the 16u lattice from the collision meshes/hulls (`Build`), the zstd `<map>.floors` file (`Encode`/`Decode`/`WriteFile`, bounds-checked reader). Written beside `.render`/`.doors` in the map's geometry job |
| `internal/floorlearn` | confirms floors from match position samples (`Confirm`, `Resolve`), the background scan (`Service`: one match at a time, a work token, yields to imports, rescans only when a map's floor hash changes) and the `/api/elevation/<map>` document (`elevation.go` is the route) |
| `internal/data` | XDG data-dir paths (db, per-match sidecars, tmp) |
| `internal/integration` | golden-demo acceptance test (repo-root `golden/de_cache.dem.zst`, skip-if-absent/pointer, `-update` fixture regen) |
| `internal/mappack/mapselect.go` + `mapselection.go` | the map list: `ProbeMaps` (the competitive template's groups, read from the install; no map list in the code), `SelectMaps` = (pool ∪ on-disk ∪ on) − off, `ProbeMaps` offers only the competitive template's groups (defuse maps only: `mappack.IsMapName`, the `^de_[a-z0-9_]+$` rule), and the user's deltas in prefs (`mappack_maps_on` / `mappack_maps_off`). `MapChoices.svelte` is the one UI for it (first-run prompt and Settings). |
| `internal/mappack` | CS2 map extraction: Steam install detection → VPK v2 reader → overview and zones → map packs and render tiles in the data dir. The tiles of a read are the game's own radar images, read from `pak01_dir.vpk` and upscaled with Lanczos-3 (`tileradar.go`); the high-res renders (`redraw.go`, the CS2 data dialog's Render) draw the map from its geometry into their own root, `map-renders/`. No picture file is shipped (never ships Valve IP — PRODUCT.md; see `mappackservice.go` + `frontend/public/maps/README.md`) |
| `cmd/cs2find` + `internal/mappack/devtool.go` | the in-repo dev tool `cs2find` — READ-ONLY search/decode of the local CS2 install and dump of the canonical tables; engine sits beside the mappack internals (no export churn, never a second decoder) |
| `prefs.go` | preference keys + window-size helpers (backed by the v3 `kvstore` service) |
| `version.go` | **stamp-only**: `var version = "dev"` — CI overwrites the whole file on release builds; never put logic here |
| `frontend/` | Svelte 5 + Vite app; built into `frontend/dist` (embedded, gitignored) and `frontend/bindings` (generated per build, gitignored) |
| `Taskfile.yml` + `build/` | stock Wails v3 build system (per-OS tasks, packaging, icons, platform metadata). `build/config.yml` holds product name/ID/version; run `make build-assets` after editing it |
| `build/appicon.png` | the app icon source (512×512 PNG); `wails3 task common:generate:icons` (run automatically by every build) derives `.ico` |
| `Makefile` (in `src/`) | the single source of build/package commands, shared with CI; the repo-root `Makefile` is a thin forwarder (`make -C src <target>`) |
| `README.md` | repo-root front page: player-facing product copy (features, download); the full rule lives in `PRODUCT.md` |
| `CS2.md` | domain-knowledge cache for CS2 facts (formats, mechanics, rules, events); see "CS2 domain knowledge" |
| `CS2-CONSTANTS.md` | the CS2 numbers Spectra hardcodes that neither the demo nor the game files give: copies, sources and how to re-check each after a CS2 update |
| `golden/` | the demo pool, all tracked via **Git LFS** (`.gitattributes`): `de_cache.dem.zst` is the golden acceptance demo (formerly `donk.dem.zst`), the other `de_*.dem.zst` files are archived map demos not yet onboarded to tests; acceptance tests parse the golden one and skip if absent; regenerate golden fixtures deliberately when extraction changes |

After cloning, run `git lfs pull` if the golden demo is needed.

## Release pipeline

- CI (`.github/workflows/ci.yml`) builds only on `workflow_dispatch` (release)
  and `pull_request`. Pushes never build. The dispatch input `version`
  (`X.Y.Z`) is stamped over `version.go` before compiling. Build, test, and
  packaging steps call the Makefile (`make vet`, `make test`,
  `make artifact`) so CI and local flows are the same commands; the uploaded
  artifact name comes from `make artifact-name`.
- Release assets (named for the updater's GitHub provider matcher, which
  picks by GOOS+GOARCH substrings): `spectra-linux-amd64` (raw
  binary), `spectra-windows-amd64.exe` (raw). The release
  skill adds a `SHA256SUMS` sidecar that the updater verifies downloads
  against. These layouts are a contract between `make artifact`,
  `build/config.yml`, and `initUpdater` in `main.go` — change them together.
- Tags are plain semver `X.Y.Z` (no `v`), created only after the dispatch
  build is green. The `release` skill (`.opencode/skills/release/SKILL.md`)
  is the canonical cut-a-release procedure.
- The updater queries `https://api.github.com/repos/<updateRepo>/releases/latest`
  (`updateRepo` const in `main.go`). `version = "dev"` never update-checks:
  the launch check is gated on it, and so is Check for Updates, which reports
  the development build instead (a dev build compares older than every
  release, so the framework would offer the latest one).

## Conventions

- **Trash and X (owner, 2026-12-31).** A trash codicon (`codicon-trash`) marks data loss: a control that destroys stored or user-authored content that one click cannot bring back (a draft's voice clip or picture, a discarded recording, a saved query, a history entry, a metric, a component, a report template, a zone or zone set, a plugin, a library match or demo file, another annotator's notes, a demo's managed copy). It is red at rest through the one `.codicon-trash` rule in `src/frontend/public/style.css`; no component colours a trash icon itself, and a disabled one stays red. An X (`codicon-close`) marks dismissal (close a dialog, popover, banner or toast, cancel) or a non-destructive removal (a filter, a chip, a pick from a selection, a mark that undo restores, a directory dropped from a list); it is never red. Pinned by `src/frontend/src/lib/trashicons.test.js`.

- **Radar speed-ups must not raise peak memory** (owner, 2026-12-30). The goal is several maps at once, not faster single maps.
- **Memory reports are measured, never estimated** (owner, 2026-12-30): a job's peak, or a claim that it has done growing, rests on memory actually taken or on measured buffer sizes, never on a derived growth factor.

- **Formatting/lint:** golangci-lint (`.golangci.yml`) + `go vet`; no other
  style tooling. Keep `make lint` green. `build/` is excluded from lint —
  it is stock/regenerated Wails scaffolding, not application code.
- **Dead-code scan (`make deadscan`, report-only):** run it before closing
  any cleanup or refactor, and whenever a removed feature may have left
  helpers behind. It covers Go (`cmd/deadscan`), frontend JS and Svelte
  (imports, reachability, unused declarations) and CSS selectors
  (`frontend/scripts/deadscan.mjs`). The Go side also reads the shipped
  catalog: a builtin metric no shipped surface reads (binned by its evidence,
  with a prefix family a template construction that feeds a metric read hides
  reported as a note — a display-string construction and the strings catalog
  root nothing), two seeds whose expanded statements are identical, and a
  builtin report template no shipped surface mounts; the JS side adds a
  builtin component nothing reaches and the registry's parity with the
  components seed. It never edits,
  but it exits 1 on
  findings (`cmd/deadscan/main.go`) and `make test-full` runs both scanners,
  so a finding fails the suite — and every line it flags is still a candidate
  to verify by hand. Before deleting a flagged
  symbol, check the roadmap, the owning file's last commit, the Wails
  bindings (a service method can be called only from JS), and any in-flight
  agent worktrees under `.claude/worktrees/`. Oracles and test seams marked
  as such in comments are intentional and stay.
- **Tests:** `-short` must skip anything network-bound (`testing.Short()`).
- **No session leakage** (owner, 2026-11-17): committed file and test
  names describe the DOMAIN they cover, never the ad-hoc wave/session/
  branch that produced them nor a plan-item number (wave/session/plan
  tokens: `w27_…` / `me0_…` / `r13_…` / `m5_…` style is a
  no-no — the name must still mean something in a week). Durable docs
  (this file, agent configs, PRODUCT/README) cite incidents by date and
  description, never by wave/session token — the pattern examples in
  this rule and the worktree-naming convention are shapes, not
  citations. Dated wave references inside code comments (the ledger
  style, e.g. the `driverchecks.mjs` dated floor-ledger comments) are history
  and stay. Pinned mechanically by `TestNoSessionLeakageInFileNames`.
- **`deep-clean` stays opt-in:** never make it a prerequisite of build/test
  targets; it deletes the selected instance's library DB (`spectra.db`) by
  design, gated behind `CONFIRM=1`, and by default selects only the dev
  instance (see "Instance isolation (XDG)").
- **Services are plain Go:** v3 services take dependencies by hand (see
  `AppService`); never thread a context through them. Frontend calls go
  through generated bindings (regenerated by every build — never edit
  `frontend/bindings` by hand). The updater runs headless
  (`updater.WindowNone`): `updatecheck.go` owns the update state and the
  in-app dialog (`UpdateDialog.svelte`, `updatestate.js`) renders it. Do not
  open a framework update window.
- **Prefs:** keys live in `prefs.go`; the kvstore is created with
  `AutoSave: true` so every write is durable immediately (a crash must not
  lose state). The kvstore (`prefs.go`) is the durable record of every
  preference. Five pre-paint caches (theme, font-size, colorblind,
  animations, css-overrides) keep a synchronous localStorage copy read
  before boot so the first paint is right; the kvstore value is
  reconciled after boot. Never view or navigation state.
  DATA-BOUNDARY-EXCEPTION-9.
- **Annotations are not child data.** `annotation_documents` and `annotation_records` hold the
  owner's notes. A document is keyed by the match's content hash and the install's annotator UUID
  (the `annotator_uuid` pref, created by `annotatorUUID` in `annotator.go`). They have NO foreign key
  to `matches` and are NOT in `childTables`, so a reprocess of the match leaves them as they
  were. Deleting a match deletes its notes too (owner, 2026-12-31: delete means delete;
  `DeleteMatchDataAndNotes`). The content hash, `match_content_identity`, IS per-match derived data (a child table,
  written by `applySaveExtracted` in the save's transaction): SHA-256 of the decompressed demo
  stream, taken in the import's hash stage (`internal/library/contenthash.go`, one read of the file).
  An import whose content is already in the library, or is still being parsed by another import
  (the in-memory `Importer.claims`, held from the duplicate check to the job's end), is refused as
  "already imported (match N)" before any copy, sidecar or parse. Both the raw and the content sha
  are held under the per-hash gate, in sorted order. A reprocess whose demo content
  changed is refused before anything is touched. Annotation tables are denied to metrics
  (`tableClasses`, like `utility_pins`) and listed in the SQL console with their notes.
- **Annotation records** (`src/internal/store/annotation_store.go`, `src/annotationservice.go`). A record is one moment: a tick, commentary (plain text, trimmed, line feeds only; no length limit) and a marks array (`src/internal/annotation`, stored in its canonical form). A document is one annotator's records on one content hash; a save names the match and the store resolves its `match_content_identity`, so a `.dem` and a `.dem.zst` share the notes. Writer kinds: `annotation-save-record` (creates the document if absent and refreshes its nickname, label and `updated_at`; upserts the record, keeping `created_at` on a replace), `annotation-delete-record` (touches the document's `updated_at`), `annotation-delete-document`. Every write is one admission whose validation reads the identity and the last tick (`matches.duration_ticks`, written with the extract) on the fenced surface; reads fence on the same tables, so a save is visible to the read that follows it. Refusals are `*annotation.Refusal`: the text is the stable code (`nickname_required`, `match_unidentified`, `tick_out_of_range`, `record_not_found`, `invalid_mark <rule> <index>`, `commentary_invalid`, `empty_record`), which the binding passes through as the error message; `src/frontend/src/lib/annotations/records.js` matches it and `src/frontend/src/lib/strings/annotations.js` holds the player-facing text. The service (`AnnotationService`: `GetMatchAnnotations`, `SaveAnnotationRecord`, `DeleteAnnotationRecord`, `DeleteAnnotationDocument`) reads the nickname and the UUID from the prefs; a save without a nickname is refused before anything else. Each save or delete emits `spectra:annotations-changed` with `{matchIds}`, every copy of the demo. Frontend: `lib/annotations/api.js` (the calls and the event) and `lib/annotations/records.js` (pure: the sorted insert, remove, `restingRecord`, and `recordsCrossed`, the forward range a move from one tick to another passes, so no record is missed on a jump). A match without an identity row cannot hold notes; its notes stay in the database but cannot be reached until the match is imported again.
- **Note pictures** (`annotation_media`, `annotation_media_refs`; `src/internal/annotation/image.go`, `src/internal/store/annotation_media.go`, `src/annotationmedia.go`). Each picture is a file under `data.AnnotationMediaDir()` (never under `matches/`), named by the SHA-256 of its normalised bytes; SQLite keeps one row per file and a ref per note slot, cascading with the record. Ingest is `POST /api/annotation-media/` (the raw bytes; the refusal code is the 422 text), serving is `GET /api/annotation-media/<sha256>` (64 lowercase hex only, `nosniff`, immutable). The pipeline accepts PNG, JPEG and WebP by magic bytes, refuses animated WebP, decodes only under 25 megapixels, scales to 2560 px and re-encodes without metadata (EXIF orientation is applied first). The save binding takes the note's hashes in order, any number of them, each with a row; the same picture may appear more than once. Writer kinds: `annotation-media-put` (refreshes an existing row's age) and `annotation-media-drop` (the sweep; the apply re-checks that the row is unreferenced and older than the cutoff). The sweep runs once at startup, removes unreferenced rows older than 24 hours, then their files, under one mutex shared with ingest.
- **The replay's notes panel** (`lib/components/AnnotationSidebar.svelte`, beside Replay's main column; its toggle is in the top bar's right wing; the open flag is the replay pref `replay.notes_open`, closed on first use; the panel is not part of a video export). The UI word is "note". Another annotator's notes (their document on the same content, from a bundle imported from another install; `GetMatchAnnotations` returns them as `others`, `{ document, records }` per annotator) show in the same list and on the same frames, merged by `lib/annotations/notesstore.svelte.js` (`records` = all, `own` = this install's, `foreignSets` = one per annotator UUID, so two sets with one nickname stay two). A foreign record carries `foreign: true` and `annotator`; the panel labels its row with the nickname, shows no edit, delete, draw or add on it, and heads each set with a delete (`DeleteOtherAnnotationDocument`, which refuses the local UUID, so the store deletes only another's document). The store's record writes are keyed by the local UUID, so an edit of a foreign record is `record_not_found`. Their marks, pause-at-notes stops and scrubber markers are the same as ours; the export dialog's length estimate and the video's callouts take `own` only, and Notes export writes only the local document. Pure, in `lib/annotations/notes.js`: `noteFrame` (the frame a tick lands on, the engine's `frameForTick` rule), `restingRecords` (the notes on the paused playhead's frame; none while playing; two notes on one frame both rest), `notePercent` (the scrubber place), `activeMarks`, `normaliseCommentary` (CRLF to LF and a tab to a space, before a save), `previewText`, `momentOf` / `momentText` (warmup, freeze time, after the round, the round clock through `roundAtTick` and `fmtMatchClock`). Resting is FRAME-based, never a tick comparison: a note between two frames rests on the first frame at or after it. `lib/annotations/notesstore.svelte.js` (`createNotes(matchId)`: the records sorted by `compareRecords`, status `loading` / `ready` / `error`, `unidentified` for `match_unidentified`; it reloads on `spectra:annotations-changed` for its match and is destroyed with the view). `lib/annotations/drafts.js` keeps the editor's draft per match for the session (module state; a save, cancel or delete clears it). Replay draws the resting notes' marks (`renderer.setAnnotations`) and clears them on play (telestration below adds the open draft); a scrubber marker per note is a diamond on the top edge and selects its note. The nickname is asked inline on the first save that is refused `nickname_required`, shown in the panel as "Signed as", and changed there. `lib/annotations/api.js` wraps `GetAnnotatorIdentity` and `SetAnnotatorNickname` too. Telestration (the drawing tools, Part 7 §2 and Part 9): `lib/annotations/marks.js` is the codec (kinds: line with an `arrow` flag (two points), circle, cross, square, triangle, label; world coordinates, layer, colour key `c1`..`c6` from `palette.js`; Go's `src/internal/annotation` is the authority, the same fixture runs both sides). `lib/annotations/telestration.js` (pure: `buildMark` from a drag, `nextLabel`, `createHistory`, the draw-mode key rules; `telestration.test.js`). `lib/annotations/drawsession.svelte.js` (`createDrawSession`, one per mounted replay: draw mode on or off, the tool and colour, the drag in progress and its `preview`, and the edits to the note draft's `marks`, with a session undo and redo; it pauses on enter, and `check()` leaves draw mode when the replay plays or moves off the draft's frame). The marks belong to the draft (`drafts.js` keeps `marks` beside the text and images); Save writes them in `saveRecord`, Cancel and a save clear them. Replay renders the resting notes' marks plus the open draft's marks on its own frame (the draft's own saved note is drawn from the draft, never twice) and the in-progress drag through `renderer.setAnnotationDraft`. `input.js` takes a `draw` adapter: while draw mode is on a left press is a gesture, Shift or not (no pan, no follow release), a middle press pans (Shift+drag does not pan while drawing; outside draw mode a Shift+drag still pans), Space, speed, loop, follow and the round keys are refused, Escape and Ctrl+Z / Ctrl+Shift+Z / Ctrl+Y go to draw mode. The toolbar is in `AnnotationSidebar.svelte`'s editor (`session` prop). The editor stacks, in order: the text, the drawing section (one full-width start/stop button; the tools show below it only while drawing), the add image and voice note buttons, the attachments, then the footer with Cancel and Save (both with codicons). The two button rows are one shared grid (`.notes-pair`, two equal columns, so Cancel and Save sit under Add image and Voice note). A note row (`.note-item`) is a grid of the text column (`.note-main`: the select button with the moment, the text and the counts on a line under it; then the pictures; then the voice clips) and the actions column (`.note-actions`: Edit and Delete note side by side, Delete red), so a selected row never moves its buttons. An unselected row shows only the first line of the text (`previewText`), cut by CSS with an ellipsis (`.note-preview`). Its body scrolls inside the panel and the footer stays in view. Tests: `telestration.test.js`, the draw-routing cases of `input.test.js`, the draw checks of `test/annotation-sidebar.dom.mjs` (Q, Q2) and the XD section of `test/replay.dom.mjs`. Video export's **Notes** setting (`settings.notes`, remembered) holds the replay on each of this install's notes (the `own` list only; another annotator's notes are not in a video): `exportPlan.js` replaces the frame at a note's moment with `noteFrames` frames on that tick (`holdOf` marks them), `exportDriver.js` renders the hold's first frame with `prepareCallout` and the marks, re-encodes that canvas, and writes silent audio across the hold, and `exportCallout.js` (`layoutCallout`, pure) paints the text and pictures onto an overlay that the renderer's post paint composites. Its length estimate (`exportLengthEstimate`) is the same plan.
Seams for later work: the playback item reuses `restingRecords` and `noteFrame`. Tests: `lib/annotations/notes.test.js` (node), `test/annotation-sidebar.dom.mjs` (the panel over the real store and a stubbed record service), and the XN section of `test/replay.dom.mjs` (the toggle, the markers, the resting marks, play clearing them). The user guide's **Notes** section describes it. Pause at notes (the control-group toggle, the replay pref `replay.pause_at_notes`, on unless set off) makes forward playback stop on each note's frame: the view pushes the notes' ticks with `engine.setStopTicks` (empty when the toggle is off or the replay is docked), the engine pauses on the first note a forward advance crosses (`onStop` tells the view), and a closed panel opens for that stop without writing `notes_open`. That auto-opened panel hides again when playback resumes from that note stop (`noteStopPause` and `hideAfterNoteResume` in Replay.svelte; a manual toggle cancels it, an open editor or draw mode keeps the panel open with no auto-hide, and a play-pause by hand or a resume from any other pause leaves it alone).
- **Voice notes** (`src/voicenoteservice.go`, `src/internal/capture`, `src/internal/annotation/audio.go`, `frontend/src/lib/annotations/voice.js`). A note holds any number of voice notes beside its pictures; both are `annotation_media` rows, the voice note with kind `audio` (a 16 kHz mono signed 16-bit WAV, the canonical 44-byte header only, named by the SHA-256 of its bytes, mime `audio/wav`), and `annotation_media_refs` carries a `kind` so each slot is an image or an audio. Ingest: `POST /api/annotation-media/audio` streams the body to a temporary file in the media directory (no length limit), checks the header and the sizes (`annotation.CheckWAV`) and keeps it. Recording: `internal/capture` is the one place a capture device is opened: a `Source` interface (`Devices`, `Start`), with the system source in `capture_linux.go` on the PulseAudio protocol in pure Go (`github.com/jfreymuth/pulse`, MIT, in the generated third-party notices through `frontend/scripts/licenses.mjs`); other platforms report `recording is not available`. `Recorder` writes the WAV while it records (no memory cost) and completes its header on stop. `VoiceNoteService` (`voicenoteservice.go`) is the one service the frontend calls: it starts a voice note or the settings test from the stored input device (pref `audio_input_device`, "" is the default; a device that is not connected falls back to the default and the start says so), stops a note into the media rows, or returns a test's bytes and deletes them (the test is never stored), and discards. One recording runs at a time; quit releases the device through the gate's producers. Playback is `createNotePlayer` (WebAudio: fetch the bytes by hash, decode, play; `positionOf(sha)` is each clip's progress), manual only. Every voice note is shown by one component, `lib/components/VoiceClips.svelte` (the panel's rows and the editor): a play or pause button, the progress and length as `00:01 / 00:07` (`clockText`, ticking while a clip of that list plays), the annotator's nickname, and in the editor the remove control. The length is known before the first play: `annotation.AudioSeconds(size)` (the data after the 44-byte header at 16 kHz, 16-bit mono) fills `seconds` on each record's audio entry (`models.AnnotationImage`) and on the ingest's `mediaInfo`; the replay's resume calls `stopReplayAudioNotes`, which ends a recording and any note playing, and the panel's teardown does the same. A voice note is user content, never part of the replay voice index, analysis voice or `comm_segments`, and never part of a video export. Bundles carry voice notes in each record's `audio` list (media entries with mime `audio/wav`); import dispatches on the entry's mime, so the picture pipeline never sees audio, and a record that names a file of the other kind is refused. The notes panel's tests are `voice.test.js`, `internal/capture/capture_test.go` (a fake source, never a microphone), `internal/annotation/audio_test.go`, `internal/store/annotation_voice_test.go` and `voicenote_media_test.go`.
- **Bundle export** (`AnnotationService.ExportBundle`, `internal/annotation/bundle.go`; the panel's Export button is the only entry point, the native dialog comes first through `DialogService.SaveFile`). One zip: `manifest.json` (format, format_version, producer_version, exported_at, match_hash, annotator, document times, `entries` with name, sha256, size and mime), `document.json` (records: id, tick, commentary, marks as the stored canonical JSON, images by hash, timestamps) and `media/<sha256>`, each distinct picture once, streamed and checked against its name while written. The manifest is the last entry. The archive is written to a temp file beside the chosen path and renamed when complete; a missing or damaged picture fails with no file left. No demo content, match ids or local paths are in it. No caps on notes, marks, images or text.
- **Bundle import** (`AnnotationService.PreviewBundleImport` / `CommitBundleImport` / `CancelBundleImport` in `src/annotationimport.go`; the validator `internal/annotation/bundle_read.go` `StageBundle`; the rows `internal/store/annotation_import.go`). The replay's notes panel (`lib/components/AnnotationSidebar.svelte`, its **Import** button beside Add note) picks the file, shows the preview for the match loaded there, and commits to that match (`lib/annotations/bundleimport.js`). The bundle must belong to that match: its match hash must equal the match's content identity, enforced in Go (`PreviewBundleImport(matchID, path)`, `CommitBundleImport(matchID)`), otherwise the file is refused as `bundle_other_match` with nothing kept. Staging: a temp directory (`data.TempDir()`); only the layout's names are accepted (manifest, document, `media/<sha256>`), every name must be listed and every listed entry must exist; each entry is read to its declared size and its SHA-256 checked while copying; a picture is re-normalised by the picture pipeline (its stored name becomes the new hash, and the records follow it); records go through `CleanCommentary`, `annotation.Decode`/`Encode` and `CheckRecordContent`; a picture no record holds is refused. Nothing is written before the commit. Recency: the bundle's `exported_at` against the local document's `updated_at` (the preview decision: new, replace, older, equal); the store re-checks it inside the commit's admission and refuses `import_not_newer`. The commit writes missing picture files under the media lock, then one writer op (`annotation-import-document`) replaces the document, records and refs and upserts the picture rows; its `updated_at` is the import time. The bundle's annotator UUID keys the document, so a bundle from another install is stored under that annotator and shows in the replay read only, beside this install's notes (see the replay's notes panel above). **Match delete and notes**: only the user's delete of a match cascades to its notes: `LibraryService.DeleteMatch` calls `Store.DeleteMatchDataAndNotes` (writer kind `delete-match-and-notes`), which in the same transaction removes every annotator's document, record and picture reference on the match's content hash, unless another match row still has that content (`match_content_identity`; a .dem and its .dem.zst share the notes, and they go with the last copy). The other paths that remove a match row call `DeleteMatchData` (kind `delete-match-data`), which keeps the notes: a cancelled import's discard (`Importer.discardImportRow`) and a reparse (SaveExtracted replaces the rows, not the match). No other code deletes a `matches` row. `MatchNotesOnDelete` reports the note count and whether another copy keeps them, for the Library's delete confirm. A match whose content is still being read has no identity row yet, so it does not keep the notes of a copy deleted before it is identified (a known gap). Pictures of a removed note follow the normal sweep: a picture row with no reference goes after the 24-hour grace. The replay's notes panel deletes another annotator's set with `DeleteOtherAnnotationDocument`. Tests: `internal/store/annotation_match_delete_test.go` (the cascade, the shared copy, the last copy), `internal/store/notes_cascade_callers_test.go` (only the user's delete calls the cascade), `internal/library/notes_reimport_test.go` (a re-enqueued file and a reprocess keep the note and its picture) and `annotationtrash_test.go` (the replay's set delete).
- **version.go stays stamp-only.** The CI stamp step replaces the file
  wholesale.
- **`build/config.yml` is the identity file.** After changing `info:`, run
  `make build-assets` and commit the
  regenerated assets. The release skill bumps its `version` in lockstep with
  the dispatch input (two sources, one release).
- **The SQL console is read-only by construction:** `QueryService` /
  `internal/query` validate the statement and run it on a separate
  `mode=ro` + `query_only` connection — unbounded (no row cap, no
  timeout), with runs interruptible through the single-slot registry's
  `CancelQuery` binding; the write handle is never reachable from the
  console. Keep that layering when touching either side.
- **Metric pipeline (landed 2026-11-21):** metrics are raw SQL, and
  components are Svelte source stored in the database. Where the code still
  differs from a rule in this file, the rule says so. Do not extend the retired
  grammar, and do not add pref keys for layout or ordering.
- **Save gate (one gate):** `internal/metrics` `CheckRawSave` (over
  `GateSQL`, reached from `metricservice.go`) validates a metric's SQL on
  every path: the Builder's live check (`ValidateExpr`), save and preview. It
  accepts exactly one statement whose leading keyword is `SELECT` or
  `WITH`, with no write verb anywhere (so no `CREATE VIEW`). Every table
  it reads, including tables inside subqueries and CTE bodies, must be on
  the metric-readable allowlist (`tableClasses` in
  `internal/store/table_classes.go` classifies every schema table and is
  pinned by `TestMetricReadableClassifiesEverySchemaTable`;
  `internal/store/metric_gate.go` hosts the resolver that consults it),
  or be a CTE
  name, a `metric('…')` reference or a pure table-valued function. The
  gate refuses any bind other than the reserved ones, and any reserved
  bind the run does not supply. Saves go through `SaveMetricWithDeps`,
  which re-derives the dependency rows from the current SQL.
- **Scope is the reserved binds.** `:match_id` (match grain), `:steam_id`
  (career grain) and `:round` (round grain, always with `:match_id`) say
  which units a metric's stored rows are keyed by (`internal/store/metric_scope.go`).
  A metric with no binds is library-wide. Scope is derived from the expr's
  binds (`ScopeOfExpr`); there are no legacy `scope`, `subject` or
  `partition` columns (ruling 51), and `ValidateExpr` takes the statement
  alone — the binds are the rule.
- **Touched tables.** The save derives the physical tables the statement
  reads and stores them on the metric row (`metrics.touched`, comma-joined).
  The set is derived from the SQL and never versioned. A builtin's touched
  set is stored at save like any other metric's.
- **Execution and metric runs.** Metric SQL runs on the read-only
  connection, the read gate's computes included, so a slow metric never
  holds the single writer. There is no timeout and no row cap. Each
  running statement is a metric run (`metric_runs`; `ListRunningMetrics`),
  and `CancelMetric` cancels one from the UI.
- **Freshness.** A stored value is behind when a table it touches changes
  for the unit it is keyed by (`markMatchWritesBehind`), or when a metric
  it references through `metric('…')` (`metric_deps`) is behind. The
  change walks the dependency graph with its scope (`invalidateDependents`).
  An analysis-rule value edit reaches only the analysis tables the rule
  owns: the changed derivation's tables name them for the edit
  (`tablesProducedBy` over the published fingerprints), and
  `bumpRuleAffectedMetrics` bumps every metric whose `touched` holds one
  of them, plus their `metric_deps` dependents (`store/analytics.go`
  `SetConfig` — "ruling 26, no stub metrics"; there are no stub metrics).
  A rule-input change also arrives through an extraction: a changed
  equipment-price set publishes the new analysis fingerprints inside the
  apply transaction (`store.ApplyExtraction` → `publishFingerprintsTx`,
  committed beside the price rows so a crash can never separate them),
  the run reports `rulesChanged` (`ExtractAllOutcome` — "the published
  fingerprints moved"), and `extractAll`
  (`frontend/src/lib/services.js`) kicks exactly one background recompute
  AFTER the run ends and the caches have flushed — the same
  `RecomputeAll` batch — when the run reports `rulesChanged` OR
  `geometryChanged` (a re-exported map's published geometry hash moved, so
  that map's matches read behind too and the same kick reaches them). A
  weapons-only change marks only weapons-touching metrics behind and
  never sets `rulesChanged`, but it is not fingerprint-free: the analysis
  pass reads the weapon speeds (AimFacts declares `InWeaponSpeeds`), so
  the run's carried fingerprints publish in the apply transaction too and
  a speed change sends matches behind on AimFacts — no recompute kick
  follows from the extraction alone (`rulesChanged` stays false).
  A CODE change to analysis moves the derivation's fingerprint
  (`analytics.Derivations` declares each derivation's inputs; the
  coverage pin `TestEveryRuleValueChangeMovesAFingerprint` fails a rule
  value that moves nothing), so every match stamped under the old
  fingerprint goes
  behind (`MatchListFilter.Behind` → `RecomputeAll`) and every metric
  whose `touched` holds one of that derivation's tables goes behind for
  its next read (`publishFingerprintsTx` → `bumpRuleAffectedMetrics`).
- **Nothing computes ahead (the read gate).** For METRIC VALUES there is
  no sweep and no scheduler (`metriccompute.go`: "The sweep and its
  scheduler are gone"). A value is computed when a read asks for it: the read
  gate (`internal/metrics/read_gate.go`, installed by `main.go`) computes
  exactly the units that read is missing or behind, single-flighted per
  unit, upstream `metric('…')` units first, stores them through `RunRaw`
  and then serves the fresh rows. While it computes, the gate reports unit
  progress through its `ProgressSink` (units settled over units planned per
  metric; no fraction within a unit), and `metricprogress.go` emits it as
  `spectra:metric-progress` (throttled to 100 ms per metric; stage changes and
  the closing report are never held). Each read that reported closes with
  `spectra:metric-done {metricIds}`: the frontend flushes its read cache and
  clears only those metrics' entries. A read that finds everything fresh
  reports nothing and emits no done. A write only marks values behind —
  import analyze (`SaveExtracted` → `markMatchWritesBehind`), a rules
  save (`SetConfig` → `bumpRuleAffectedMetrics`) and a plugin operation
  (`ReplacePluginMetrics` / `DeletePluginMetrics`) mark and stop there;
  no METRIC VALUE computes at startup — the boot path starts no metric
  compute (`main.go`'s metric-service note, `platformservice.go`'s
  plugin-op notes) — while ANALYSIS may re-run at boot (below). States
  are reads:
  `GetMetricComputeState` (every metric) and `GetMetricStatesBatch` (per
  unit: one match's or one player's states) from `store.MetricCoverage` /
  `LoadUnitCoverage` — the same behind predicate — and another unit being
  behind never marks this one. `metrics.SweepUnits` / `eagertest.All` is
  the sweep-era eager full compute, kept as the tests' reference.
  `AnalyticsService.RecomputeAll` is the ANALYSIS bulk re-run (the
  matches behind the current rules), never a metric sweep: it resolves
  the behind set server-side, submits it under ONE config read (every
  member runs against the same published fingerprints), and arms the ONE bounded
  follow-up coordinator (`followUpLoop`, `recomputeFollowUpCap`) — once
  the batch drains it re-resolves the behind set under a freshly read
  config and submits again, so a rules save landing mid-batch reaches
  the next batch without another button press, and the cap stops a
  pathological chain with a log line. `main.go` kicks the same batch
  once at boot (`AnalyticsService.reconcileBehindAtStartup`, off the
  critical path: one count query inside a goroutine, submitted only
  when the set is non-empty) for matches the previous process left
  behind the current rules — that boot re-run is ANALYSIS, never a
  metric value; a metric marked behind by it computes on its next read.
- **Career and profile metrics** are built from stored per-match
  components through `metric('…')` and combine them as ratios of sums
  (career ADR is total damage over total rounds, never a mean of per-match
  ADRs). Per-match metrics store additive components.
- **Round grain, capped damage, post-match and clutches.** Round-grain
  metrics are keyed by `:round`. Damage metrics read the capped damage
  credit per hit (`damage_credit.capped_dmg`, the DamageCredit derivation). Events stamped `post_match` are excluded
  from event-derived folds. The clutch family is seeded builtins over the
  CTE `clutch` that `clutchBody` builds inside each statement
  (`internal/store/clutch_sql.go`), scoped `:match_id`; career clutches
  fold the stored per-match rows through
  `{{RATIO_STORED:match_clutch_wins:match_clutches}}`.
- **User metrics (power surface, PRODUCT.md **Power surfaces**):** user
  SQL has no bot filter, no sample-size guarantee, no timeout, and no row
  cap. Nothing is injected into it — but the mechanisms are available to
  it: `CheckStatement` expands macros before gating on **every** path
  (save, Builder live check, plugin bundle, install/enable), so a user
  statement may write `{{HUMAN:ps.steam_id}}` — the same humans-only
  macro the builtins use — or `is_bot = 0` directly (`players` is on the
  allowlist). Builtins already do both; what is absent is anything that
  *applies* the filter for the author. Pooled user SQL is not ready-filtered
  either (accepted footgun): the ready-pool sweep is builtin-only and
  deliberately skips `origin != "builtin"`, so a user's pooled statement
  counts matches that left the ready pool until their own predicate says
  otherwise. **Plugin-authored metrics are the same case** — the sweep's
  origin filter skips `plugin` too, and unlike user SQL they ship to other
  users, so a plugin's pooled statement carries the identical footgun with
  no author present to add the predicate. Users may read the metric-readable
  tables on the allowlist, which include `players` (the roster, bots
  included) and `match_voice` (the per-match voice presence fact: `status`
  present/absent/unknown, with the raw message and chunk counts; a match with
  no row has no voice provenance),
  and `comm_segments` (the derived talk segments: one row per continuous stretch
  of one player's voice inside one round, written by the `CommSegments`
  derivation; `chunk_count * 10 ms` is talk time, `end_tick - start_tick` is the
  span including short pauses, so metrics choose knowingly; `pos_status`, `anchor_x/y/z` and `anchor_zone` are the
  positional anchor at the start tick, NULL unless sampled (zone NULL when none); its table comment in
  `schema.sql` says the same). Every other table is
  denied, including `metric_values`, `metric_runs`, `metric_deps`,
  `metrics`, `components`, `layout_placements`, `builtin_overrides`,
  `jobs`, `query_history`, `saved_queries`,
  `report_templates`, `plugins`, `analysis_config`, `warnings`, and
  `sqlite_*`. Voice facts stay in the sidecars (the analysis sidecar's voice
  section; the audio in the replay sidecar) — there is no `voice_presence`
  table. Metrics reach other metrics
  only through `metric('…')`.
- **Builtin conventions (rigid; enforced by the builtin test suite, not
  by a compiler):**
  1. Each builtin's canonical expression is its SQL, seeded in
     `internal/store/schema.sql`.
  2. Every roster, aggregate, or selection read excludes bots: the SQL
     form of `store.HumanOnly` / `HumanOnlyBySteamID` is the one fragment
     a builtin uses. Event-shaped reads keep bot names (PRODUCT.md
     **Event surfaces record what happened**).
  3. No fabricated values. An absent row, an empty pool, or an unresolved
     identity shows a dash. Zero appears only when the query produced a
     zero.
  4. Round-grain statistics are metrics keyed by round. Round records are
     shown as records.
  5. A builtin value that differs from its pinned output is a bug, not
     an accepted change. What pins builtins today: the golden-output pin
     for derivations' outputs (`TestDerivationOutputsPinned`),
     `TestEveryBuiltinPassesTheGate`,
     `TestBuiltinsDeriveTouchedAtOpen`, and the conventions suite.
     (The pre-migration snapshot verification retired 2026-12-04.)
  6. A builtin's touched tables are stored at save like any metric's,
     and Open backfills the seeded ones whose set is empty
     (`backfillTouched`, pinned by `TestBuiltinsDeriveTouchedAtOpen`) —
     that set is the only way an analysis-rule edit reaches a builtin
     (`publishFingerprintsTx` → `tablesProducedBy` →
     `bumpRuleAffectedMetrics`; there are no stub metrics to declare).
- **Components (power surface).** A component is Svelte 5 source. User
  components are rows in the `components` table. Builtin components ship
  as source, with ids under the `builtin-` prefix (registry:
  `frontend/src/lib/componentbuiltins.js`). Both use the same language and
  runtime. They are written and previewed in the **Component Builder** tab
  (`#/componentbuilder`, beside the Metric and Reports builders). Save is
  gated by `componentruntime/savegate.js`, debounced; while a compile is
  running the Builder shows a background-work indicator with **Cancel**
  beside Save (`cancelCompiles`).
- **Component runtime.** Compilation runs in a Web Worker
  (`componentruntime/compile.worker.js`), lazily on first use.
  `svelte/compiler` is loaded by dynamic import inside that worker, never
  on the main thread or at launch. Compiled modules are cached in memory
  by source hash, and their runtime imports are rewritten to the app's own
  Svelte runtime. The WebKitGTK runtime check was verified (owner, 2026-12-04).
  Each mounted component receives one read API as the `spectra` prop
  (`componentruntime/readapi.js`): `metric(name, binds)` (stored values
  with their state word), `query(sql, binds)` (a live read-only read with no
  freshness; a component's query() refuses cross-scope reads — owner-ruled), `navigate`, `guard(fn)` for event and async work, `report(error)`
  for a failed load's frame banner, and `loadForMatch(getMatchId, load, apply, failed?)` (the
  effect body of a match load, failures to the frame banner; the convention is in `lib/current.js`),
  `isHuman` and `listedPlayers`, `liveMetrics()` (a panel's metric progress and
  reload wiring, `lib/metricslive.svelte.js`), the shared helpers `readMetrics(names)`
  (bound to the frame's read API and error text), `metricPresentation`, `fmtMetric`, `fmtDate`,
  `fmtDuration`, `openMatch(id)`, `openPlayer(steamId)`, `activateOnKey` and `whileCurrent` (the same
  modules the builtins import), `dash` (the one missing-value dash) and `ui` (the shared
  display components: `ui.ErrorBanner` (with `onretry`), `ui.EmptyNote`, `ui.EmptyTableRow`,
  `ui.LoadBox`, `ui.MetricCell`, `ui.MetricTd`, `ui.PendingDot`, `ui.RetryButton`, `ui.Slot`,
  `ui.SortTh`, `ui.WinnerCell`, `ui.StatCard`,
  `ui.StatusChip`), and `<spectra.Child>` to mount a named
  component inside another. The mount surface's read-only `context`
  (match, steam id and round) is NOT a `spectra` member: `ComponentFrame`
  passes it as a separate frozen `context` prop beside `spectra`, and the
  read API's binds default from it. These lists are indicative, not
  exhaustive — `BUILTIN_HELPERS` (`componentruntime/compile.js`) is the
  authority for the helper names a component may take, and the frame's own
  `spectra` object is the authority for the member list. A failed
  `metric()` or `query()` is reported
  into the component's frame and also rejects. Each component renders
  inside its own error boundary. There is no sandbox: components run in the
  webview with the app's bindings.
- **Helper surface (one rule for built-ins and user components).** A component
  imports from exactly one module, `spectra/helpers` (`frontend/src/lib/builtinhelpers.js`,
  aliased in Vite and in the compile-time import check). That barrel re-exports the
  app helpers, the shared display components (`ErrorBanner`, `EmptyNote`, …) and the
  built-ins' own helper modules; the definitions it re-exports live in `helperdefs.js`,
  which builtin modules import directly to avoid a cycle. The Svelte runtime
  (`RUNTIME_MODULES` in `componentruntime/compile.js`) is the only other allowed
  import. Every relative path and every other app module is refused at save, for
  built-ins and user components alike. `BUILTIN_HELPERS` (same file) lists each name a
  component may take, with a line on what it is for; an unlisted name is refused.
  The surface has no writes. Stored data changes only through the `spectra` prop
  (`ReadApi`: `saveText`, `saveCanvasPNG`), which a component cannot import.
  Built-ins get no other privilege: the untracked-reference check applies to both, and a
  built-in helper module takes from helperdefs.js only the names BUILTIN_HELPERS lists
  (builtinedits.test.js pins it).
- **Builtin registry and generator.** Builtin panels are `.svelte` files
  under `frontend/src/lib/builtins/`, declared in `builtins/panels.js`.
  `frontend/scripts/gen-builtin-sources.mjs` (run by `npm run build` and
  `npm run dev`) writes `builtins/generated/sources.js`, which holds each
  builtin's source text and id list. That file is gitignored, so never
  hand-maintain a builtin id list. `componentbuiltins.js` lists the compiled
  registry. A builtin (component or metric) is a seeded row with origin
  `builtin`, and its name is permanent: the unique constraint refuses a user
  item of the same name, and every rename or delete of a builtin is refused with
  the same wording. A user component's references are parsed from its Svelte AST
  by the save gate (`componentRefs`, compilecore.js) and stored in `component_refs`;
  a reference whose name is not a string literal cannot be tracked, so the save is
  refused. A rename or delete that would leave a reference dangling is refused,
  naming the referring components. Builtins are curated code, so their metric
  names may come from data (the save gate does not apply to them).
- **Every mounted component is a panel (contract).** The frame mounts each
  component into its own panel (`ComponentFrame` renders a `section.panel`
  around it), for builtins and user components alike. A component does not
  draw its own outer card: its root is its content, and the frame's panel is
  the card. Inner cards (several panels in one component) are still panels.
  A component that mounts nested frames (a composer) gets a transparent frame
  panel (`.frame-composer`): its children are the cards.
- **The frame keeps the body visible (rule).** A read never holds a mounted
  component: `spectra.metric`, `spectra.query` and `spectra.metricsByMatch`
  are plain reads whose slots fill in as they settle (`lib/progressive.js`,
  each slot drawing its own pending marker), and `spectra.track(promise)` is
  a pass-through that holds nothing, so `spectra.busy` is always false
  (`ComponentFrame`). The frame's `LoadBox` is busy only while the component
  COMPILES — the placeholder holds the component's remembered height with the
  spinner over it — and once the content is up a swap of the same content
  identity keeps the old data in place until the new arrives. Every box
  holds its last rendered height by name (`componentruntime/sizememory.js`,
  persisted as the `layout_sizes` preference and loaded at startup), so a
  re-mount reserves the space its last render had. Every component renders
  at all times and keeps its last data while the next load runs (no clearing
  at the start of a load); a failure lands in the frame's error banner.
- **A builtin's UI is written in its `.svelte` file (rule).** Markup,
  classes, styles and layout fixes for a builtin go in its `.svelte`
  source, never in a JS module that holds Svelte as a template string.
  Fix the component, not a wrapper or a parent: a builtin that needs a
  change in JS to render correctly is in the wrong form and gets moved to
  `.svelte` first. Every builtin is a `.svelte` file: the Match panels
  (`builtins/match/Match*.svelte`), the Economy and Utility views
  (`builtins/econ/`, `builtins/util/`). Shared
  helpers are real modules: a built-in takes everything from `spectra/helpers`
  (see Helper surface), including the Match panels' and the profile's own helpers.
  The names it may take are registered in `BUILTIN_HELPERS` (`componentruntime/compile.js`).
- **Builtin edits are in place, with restore.** A builtin component,
  metric or report is edited in place. Save stores one row per edited
  builtin in `builtin_overrides` (keys `kind:id`, see the next bullet),
  and the Builder shows an Edited chip. **Restore to
  default** removes the row and returns the shipped source
  (`DeleteBuiltinOverride`, `RestoreBuiltinMetric`, `RestoreBuiltinReport`).
  Duplicate-to-edit is cancelled for builtins (owner ruling 43). The
  Component Builder's leftover builtin Duplicate action was removed;
  `component-builder.dom.mjs` pins that a built-in offers no copy action
  (2026-12-04).
- **Override keys are `kind:id` (the UGC lifecycle contract).**
  `builtin_overrides` keys are namespaced by kind — `component:<id>`,
  `metric:<name>`, `report:<id>` and `analysis:<name>` (accepted from
  WP-1.3 on: the Analytic Definitions kind exists, the composed catalog
  owns what that row means); zone-set edits keep
  their own `zone_set_overrides` table. Build, split and filter keys only
  through `OverrideKey` / `ParseOverrideKey` / `OverridesOfKind`
  (`internal/store/builtin_override_store.go`, whose header carries the
  contract statement); the store's entry points refuse anything else,
  pinned by `builtin_override_keys_test.go`. There is deliberately no
  migration: a key written before the contract is a bare key, readers
  skip it as inert and nothing rewrites it (see **Breaking changes**).
- **Placements and "use as my view".** A surface renders its stored
  placements (`layout_placements`, read through `ComponentService.ListPlacements`
  and mounted by `components/SurfaceView.svelte`). Two surfaces exist:
  `match-view`, the Match view's area below the header (the tab bar and
  everything under it), and `profile-view`, an individual player's Profile
  view. "Use as my..." (beside Save) places one component on a surface, from its popover (Match View, Profile View). A surface
  with no rows renders its builtin composition. A hidden row is kept in
  storage but not rendered. **Reset to default** (`ResetPlacements`) removes
  the replacement. The Match header, warnings, round strip and the profiles
  list stay hardcoded.
- **Formatting belongs to components (target).** A metric carries no
  display format. Percent, millisecond, and money formatting live in the
  component that shows the value. The `metrics.format` tag and the Builder's
  Format select stay in code (`lib/metricformats.js`) — retirement axed
  (owner, 2026-12-04).
- **View computation (owner, 2026-11-28):** the rule is in PRODUCT.md
  ("Where a number may be computed"). A summarising value — or a value
  another surface or a user would quote — is a metric. A
  view may order, group, page, format and label fetched rows; shape a
  fetched series for display; and take one pairwise difference or ratio
  of two displayed metric values, with the formula in its tooltip, ONLY
  for a combinatorial comparison (storing every pair would explode the
  database) that no other metric depends on (PRODUCT.md "Where a number
  may be computed", rule 2). Minimum and maximum are ordering. A view never
  runs SQL, never fetches again, and does not aggregate rows. Reconciled
  with the component read API (owner, 2026-12-14): a component may read
  RECORDS through `spectra.query` (a live read-only read with no
  freshness), and a view never runs SQL for a STATISTIC — a count, sum or
  rate is a metric (the per-round credited kill count is a round-grain
  metric, 2026-12-14). The replay's playhead-bounded live values are exempt
  (PRODUCT.md "Replay exemption"), provided no other surface shows them.
- **Metrics are raw SQL, and stored values stay fresh:** a metric is a
  SQL expression, builtin or user-authored. Its stored expression is its
  formula and is shown wherever the metric is shown. PRODUCT.md
  **Freshness** is the statement; the pipeline is in the **Metric
  pipeline** bullets above. Do not reintroduce a sample-size (N) field, a
  sugar grammar, or a second expression language.
- **Shared statistics are metrics (owner, 2026-11-14, restated
  2026-11-20):** a statistic that more than one surface shows is a
  metric — stored, freshness-tracked, and shown through the metrics
  system's state vocabulary and Builder — never a copy in a
  service, store query, or view. Raw event reads stay in
  `internal/extract`, and analysis-rule stored outputs stay in
  `internal/analytics` (`ComputeContextProgress`, canonical rows below). Views may compute
  for presentation (see **View computation** below).
- **`PRD §X.Y` citations in comments are historical:** the product spec
  is retrievable from git history only (it left the tree with the
  reference docs); leave the comments as-is — when a citation encodes a
  durable rule, write the rule here instead of chasing the section.
- **The user guide's mechanics:** PRODUCT.md **The manual stays in
  lockstep** is THE statement — never restate it here. The manual lives
  in `frontend/src/lib/docs/manuals/` (manuals register one doc per
  guide tab — Overview plus one per top-level view — through
  `lib/docs/registry.js`; `findDocBySection` resolves a section id to
  its tab, and the help popup renders the tab strip, per-tab sections
  outline and cross-tab search); a wave that changes user-visible behavior, surfaces or
  wording updates the guide's sections in the SAME wave (with PRODUCT's
  exceptions to the lockstep — see the statement there); a new
  user-visible surface gets a guide section (or an explicit placeholder)
  before merge; guide prose is count-free (names, never hard-coded
  counts) and code-cited — verify each claim against its cited source
  before wording it. Surface→section coverage is pinned by
  `frontend/src/lib/docslockstep.test.js` (run from `frontend/`).

### Write-back (every write is an op)

**The rule.** Every write to SQLite is an op on ONE ordered writer
(`internal/writeback`: a FIFO queue applied by a single goroutine in
batches; the store's admission points are `s.enqueue` and `s.admit`).
**There is no synchronous write API** — nothing writes the database on
the caller's goroutine. Every `s.db` use is pinned by the guard tests in
`internal/store/writer_guard_test.go`
(`TestNoWriteHandleEscapeOutsideWriterAndReadPool` over its explicit
exception list, `TestNoReadPoolAccessOutsideFencedHelpers`,
`TestNoSQLOpenOutsideOpenAndOpenRO`) plus `TestNoSQLOpenOutsideStore` in
package main: the sanctioned sites are `writer.go` and `readpool.go`,
`Open`'s pre-writer reads, `openRO`'s pragma read, `Close` and the four
listed pre-fence read leftovers (kept on the list as reported debt, so a
NEW use fails). Reads take the read fence FIRST — `s.query`, `s.queryRow`
and `s.queryCtx` in `internal/store/fenced.go` — so no read ever observes
a table that has a pending op writing to it; a read's table set comes
from the statement text itself (`sqlTables`, memoized per statement,
`AllTables` for a statement it cannot resolve, which fails closed by
waiting on everything). An op's apply must never reach those helpers: it
reads through its own transaction only, because a fence inside the writer
goroutine would wait on itself (`AssertNotInApply` panics on the attempt;
in test builds it also recognizes the writer's own apply goroutine). No
production code waits on its own op's commit (plan §7 step 8.1:
`Ticket.Wait` lives in `internal/writeback/export_test.go`, tests only) —
`runOp` returns at the enqueue and `admit` at the acknowledgement, and a
caller that must observe its write takes a fence on the op's write
tables (`s.Fence`/`FenceOps`, with `Ticket.State` for the settled
outcome) while a caller that reads a row back goes through the fenced
helpers — never reintroduce a direct write or a ticket wait to get a
synchronous one.

**The two classes.** Every op is one of two classes (`writeback.Class`),
chosen at the call site (`writeback.Derived` / `writeback.Durable`), and
the class is a promise about what a PENDING op survives:

- **Derived — safe to lose.** The value recomputes from data the
  database keeps, so a pending Derived op is never journaled, is
  DISCARDED at shutdown (`Store.Drain`, reached through the quit gate),
  and a crash with ops pending loses nothing the DB recorded as fresh —
  the value recomputes on its next read. Choose Derived for a stored
  value, an analysis derivation, a progress update or a publish: anything
  whose loss costs only a recompute. A dropped Derived op leaves its
  tables exactly as they were before the attempt, so ordinary reads may
  serve them.
- **Durable — cannot be recomputed.** Losing it loses user data or a
  fact: an edit, a create, a lifecycle transition. Its journal record is
  fsynced BEFORE the caller is acknowledged, and shutdown FLUSHES pending
  Durable ops with no deadline (`Store.Seal` / `TrySeal` / `Drain`,
  `src/quitgate.go`'s one hook over every quit path, behind the modal
  **Saving** popup). Choose Durable only when a recompute cannot produce
  the write again — a Durable op that fails after its acknowledgement
  halts the writer fail-stop, so it is a commitment, not a safety net.

**How to add a tenant.** A Derived tenant only builds an op with an
honest `Writes` set and a named apply. A DURABLE tenant, **as it is
converted**, follows this five-part pattern; the parts all exist in the
tree today, but the conversion of the remaining write sites to the
pattern is not finished, so do not assume an existing site already
follows it:

1. **Register the record kind** — `writeback.RegisterKind` from
   `internal/store/kinds.go`'s `init`, through `registerKind` (or
   `registerSlotKind` for a payload carrying output slots): kind name,
   record version, the `Writes` set, and a decoder that rebuilds the op
   from the JSON payload. Enqueue refuses a Durable op whose kind is not
   registered (it could not be replayed), and `Open` refuses a journal
   record with an unknown kind or another version — never skipped: the
   refusal stops `Open` with the journal intact.
2. **Validate inside `admit`** — `s.admit(lockTables, build)`
   (`internal/store/admit.go`) runs the validation and the enqueue as ONE
   critical section: the per-table admission mutexes in sorted order, the
   store-wide admission gate (its write side is `Seal`/`TrySeal`, so a
   seal waits for a validation in flight), then a fence on `lockTables`
   (every op admitted earlier on those tables has APPLIED, so the
   validation sees its effects), then `build` — the validation on the
   fenced read surface, whose error is the user-facing refusal and comes
   back unchanged — then the enqueue. Everything that can reject the
   write happens here, before the caller is acknowledged; after that the
   apply can fail only on I/O or a bug. `admitLocks(writes, reads...)`
   composes the lock set, and every table a validation reads is declared
   in `validationReadTables`. A Durable write with no validation of its
   own goes through `admitOp`. A conditional write (`CancelJob`'s
   `WHERE status IN (…)`) is not a validation: it decides what the apply
   writes and stays inside it.
3. **Rebuild the apply from the record only** — the decoder starts from
   the zero value (or the kind's out-slot allocator) and the JSON fills
   every exported input; the apply takes `*sql.Tx` and that payload, and
   reads nothing else mutable. `Apply` must be a NAMED function: the
   `applycheck` analyzer (`cmd/applycheck`, wired into `make lint`)
   rejects a func literal or a method value passed to
   `writeback.Derived`/`writeback.Durable`, so nothing is captured
   implicitly.
4. **Ids from the allocator** — a create that returns an integer id takes
   it from `idAlloc` (`internal/store/ids.go`) at enqueue, and the apply
   inserts that explicit id, so replay inserts the same row instead of
   asking SQLite for a new one. The counters seed from `MAX(id)` at
   `Open`, after journal replay and before the restart repair. A create
   on an `idTables` table never falls back to AUTOINCREMENT: the two
   hand out the same ids and would collide.
5. **Tests** — the validation's coverage test
   (`TestValidatorsVsDerivedWrites` pins each validator's declared read
   tables against every Derived tenant's declared writes and fails on an
   overlap with no written justification), a two-caller race test
   (barrier-released callers: exactly one admitted, the loser carries
   the refusal the single-threaded flow has always produced, the writer
   still accepting afterwards — `TestConcurrentCreatesRefuseTheSameName`,
   `TestConcurrentMetricSavesCannotCloseACycle`), and a crash-replay case
   for the record (`internal/store/open_replay_seq_test.go`: an
   unapplied record replays once, a committed one is skipped, a torn tail
   is truncated), beside the round trip every registered kind must pass
   (`TestDurablePayloadsRoundTripThroughTheJournal`).

Three rules go with every op, both classes:

- **Declare `Writes` honestly** — every table the apply writes, side
  effects included: a metric store declares all four of
  `metricValueOpWrites` (`metric_values`, `metric_runs`, `metrics`,
  `metric_mark_seq`), not just its rows. In test builds the writer
  records what each apply ACTUALLY changed through SQLite's pre-update
  hook (`internal/writeback/audit.go`) and fails the run naming the op
  (tenant, key, seq) on an under-declaration, so a wrong declaration
  cannot survive a green run. A fence decides from `Writes` whether a
  read may pass: a table left out is a read that runs too early.
- **No func literals in `Apply`** — same analyzer; everything the apply
  reads arrives through the payload, which is owned by the op from
  enqueue on (test builds deep-copy it at enqueue and fail the test if it
  changes before the apply runs — `TestPayloadMutationDetected`).
- **Payloads must be JSON-round-trippable** — a Durable payload is
  encoded into the record at enqueue and decoded at replay, so only
  exported inputs may matter; outputs stay unexported and are recomputed
  by the apply (`registerSlotKind` allocates the out-slots at decode).

**The fence and its guarantee.** `Fence(ctx, tables, skip)` returns only
when every op that meets all three conditions has RESOLVED: it was
acknowledged BEFORE the call, its declared `Writes` overlap `tables`, and
`skip` does not exclude it — plus every op queued before the newest of
those, which must apply first anyway. "Resolved" means one of the four
terminal states — `applied`, `superseded`, `dropped`, `rejected` — or
superseded with its REPLACEMENT resolved. It returns `nil` when
everything resolved, `ErrHalted` when anything it waits on is halted, and
the context's error on cancel. Ops acknowledged after the call may or may
not be visible (either order is a valid serialization) and are never
added to the wait set, so a stream of new work cannot starve a fence.
`FenceOps(tenant, keys)` makes the same guarantee for one tenant's keys
and additionally returns `ErrDropped` when one of ITS ops was dropped.
`halted` is the one non-terminal state: a Durable op that failed its
retry and every op behind it — it never applies in this process, a fence
waiting on it returns `ErrHalted` instead of hanging, and reads of its
tables fail visibly while other reads keep working. `skip` is how the
metric read fence gives a just-computed unit its early return
(`metric_overlay.go`) without weakening anyone else's wait.

**Superseding** is Derived-only: a newer op with the same `(Tenant, Key)`
replaces a pending one, which never applies; the replacement takes a NEW
seq at the TAIL of the queue, so it is never moved ahead of ops queued in
between, and an op that has already STARTED is never superseded. The old
entry's `done` channel closes only when its replacement's does
(`supersedeLocked` / `closeChainLocked`), so a fence already waiting on
the old op follows the chain however many times the key is replaced.

**Chaining producers** — a producer that writes and then reads back what
it wrote cannot trust the plain table fence: a dropped op leaves its
tables exactly as they were before the attempt, so the read would return
the OLD rows and the producer would build on them and stamp the result
fresh. Such a producer fences its own ops with `FenceOps` and STOPS on
`ErrDropped`, exactly as it stops on the write's own failure today; the
store keeps the ticket of every chaining tenant's op at enqueue so a drop
that resolved BEFORE the fence call is still reported, and the report
stays until a newer write under the key replaces it
(`internal/store/chainfence.go`: `FenceDerivations`, `FenceFloorScans`,
`FenceMapGeometryHash`, `FenceCareerRollup`).

**The journal files.** `<data dir>/spectra.wbj` and its spill directory
`<data dir>/wbj/` sit beside `spectra.db` (`journalPath` in
`internal/store/journal.go`; the format is `writeback.OpenJournal`). A
Durable op's record — kind, version, tenant, key, payload, sequence
number, crc32c — is appended and fsynced BEFORE the caller is
acknowledged, with concurrent acknowledgements sharing one group commit.
A payload over
`SpillThreshold` (256 KiB, in practice the import payloads) goes to
`wbj/<seq>.bin` (zstd), written and made durable before the record that
names it, which carries the file's length and CRC. Replay at `Open` is
EXACTLY-ONCE through `writeback_applied`: `durable_seq` (written inside
each batch's own transaction, to the highest Durable seq that batch
applied) covers what the database holds, `batch_seq` the highest seq of
the batch. Records at or below `durable_seq` are skipped, the rest apply
in `seq` order BEFORE the restart repair and the backfill, both markers
are re-checked, the applied prefix and its spill files are trimmed, and
the sequence counter seeds above both markers. What refuses instead of
guessing — each with an error and BOTH files left intact — is an unknown
kind or record version, a payload that will not decode, a record that
decodes to a non-Durable op, a record with `durable_seq < seq ≤
batch_seq`, a missing or unreadable marker row, a spill file whose
length/CRC does not match, and a record that fails during replay. A TORN
tail — an append that never completed, so it was never acknowledged — is
the one case that is not a refusal: `Open` truncates it back to the last
valid record and deletes its spill file before any append can follow the
garbage, which is why its seq may be reused. An in-memory library has no
file and runs no journal.

### Where does a value live?

Each value lives in exactly one of three layers, and the flow runs one way:

- **Import stores facts only.** `internal/extract` and `store.SaveExtracted` write what the demo and the extracted game data say: events, generic events, chat and sound events (each row keeps the round that was open when it was dispatched: `observed_round`, with `round` seeded to the same value; the attributed `round` is analysis's, see `RoundAttribution` below), positions, inventory samples, equipment prices. The analysis sidecar holds counted positions at full precision, never speed (the speed is derived in analysis, `encounter.TickSpeed`). The raw door facts (the pose runs, entity deletions, model handles, round bounds: `asidecar` `AddDoorFacts`) and the raw smoke facts (every generation with its journal bytes, and every SmokeStart and SmokeExpired event: `AddSmokeFacts`) are facts too; the door state rule (`doorrule.Derive`) and the smoke pairing and reconstruction (`smokerule.Pair`, `smokerule.MaterializeSmokeVoxels`) are applied in analysis, on read. Throw snapshots are stored unpaired: the holder's last snapshot whatever its age or grenade type, with `snapType` and `throwType`, and `analytics.ThrowFacts` (`pairSnapshot`, window `THROW_SNAP_MAX_TICKS`) decides whether it describes the throw. Import records what the parser observed, normalized only for (i) parser-defect repair — engine event ordering, double dispatches, demoinfocs mislabels; (ii) scope decisions — which rounds and rows exist: knife/warmup/pregame discard, discarded-round boundary drops, pre-first-round gates, round-1 renumbering, the post_match eligibility stamp; (iii) naming/precision normalization of observed values — one canonical position among several observed, counter reads (first-tick money, spend-reset baseline, MVP diff), weapon/utility/armour label vocabularies, display-grade quantization written with the stream; (iv) metadata written with the row — unit conversions, row counts, status badges formed by combining stored facts (chat-locked, key-found). None of these touches game meaning: credit, attribution, winners, pairings and thresholds are analysis's. The exceptions are listed below.
- **Analysis derivations hold every interpretation.** `internal/analytics/derivations.go` is THE registry (`Derivations`, in registry order — the canonical listing and progress order; upstreams are declared, not sorted, so an entry may declare an upstream listed later). The registry holds GAME-BEHAVIOUR interpretations: map-geometry derivations (floor learning's `floor_spots`/`floor_scans`/`floor_elevations`) sit outside it with their own key-based invalidation (`floorlearn.ScanKey`), so they are not a registry deviation — the rule's scope ends at game behaviour. `analytics.ComputeContextProgress` runs the registry's derivations (EncounterBuild instead runs as its own step under the compute slot, before the pass) and stamps each per-match derivation's output (`store.WriteDerivation`, `match_derivation_stamps`) in the same transaction as its rows. (The cross-match career rollup left the registry with M-career: the career statistics are career metrics over the `career_inputs` Analytic's per-match rows.) A derivation's fingerprint (`analytics.Fingerprints`) is a sha256 over its name, its manual `Version`, the canonical value of each declared input, each declared threshold entry, and its upstream fingerprints. A change moves only the matches stamped under the old fingerprint.
- **Metrics only aggregate.** Metric SQL reads stored rows — facts and derivation rows alike. It never reads a rule value or a setting, and it never thresholds a rule output at read time (see the ownership table row "Analysis-rule derived values" in the Conventions section).

The registry, in registry order, with the tables each one writes:

- `RoundAttribution`: `round` of `events`, `generic_events`, `chat` and `sound_events` (analysis-owned; `observed_round` is the import's fact). `analytics.AttributedRound` is the ONE boundary rule: a row on the start tick of the next stored round moves to that round, except kill and damage rows, which keep the round they were counted in. It runs FIRST in `ComputeContextProgress` (and the encounter build runs it before it reads the rows), so every reader of a round column sees the attributed round; each derivation that reads the events declares it upstream. Rows with `observed_round` 0 (written outside the importer, such as test seeds) are not import facts and keep their round. Input `round_attribution_rule` (the rule text).
- `TeamSides`: `rounds.winner_team`, `matches.winner_team`, `player_stats.team` and `won`, `round_economy.team`, `round_player_sides.team` (the side-switch rule's ONE application, `analytics/teamsides.go` `TeamSides`; `rules.TeamKeyAt` and `rules.FlipIndexes` are called only there). Its in-memory switch indexes place Classify's pistol rounds and its side teams fill `round_side_classes.team`. The import writes the per-side facts only and leaves these columns to the DEFAULT until analysis runs.
- `LossBonus`: `round_loss_bonus`
- `FreePistols`: `round_free_pistols`
- `KillCredit`: `kill_credit`
- `EntryStreaks`: `round_entries`, `player_streaks` (the first kill per round, and each player's entry kills, entry deaths and best kill streak; upstream `KillCredit`)
- `DamageCredit`: `damage_credit` (the which-damage-counts rule and the HP-capped credit `capped_dmg`, replayed from the stored `victim_health`)
- `Clutches`: `clutches`
- `AliveCounts`: `round_alive_counts`
- `TradeOpps`: no tables of its own since the M-trades cutover (plan WP-6.1) — the rule runs as the `trade_opps` Analytic Definition, whose typed relations (`lua_trade_opps_counts`, `lua_trade_opps_tags`, `lua_trade_opps_forced`) hold the rows; the entry is the rule's fingerprint identity, which `PlayerRounds` and `KillTags` chain, and the answered-death set reaches them through the hand-off (`compute.go` `loadAnswered`, which fences the definition's publication — so the TradeOpps slot runs BEFORE both consumers)
- `PlayerRounds`: `player_round_stats` (upstream `KillCredit`, `TradeOpps`; `kill_tier` is the round's stored 2K..5K tier, `analytics.KillTierOf`, and `match_two_k`..`match_five_k` sum it)
- `KillTags`: `kill_tags` (upstream `TradeOpps`)
- `DeathUtility`: `death_utility`
- `DeathDrops`: `death_drops` (the inferred death-drop rule, `analytics/deathdrops_rule.go` `InferDeathDrops`; `analytics/deathdrops.go` builds the rows)
- `Classify`: `round_classifications`, `round_side_classes` (reads `TeamSides` for the switch indexes and each side's team; `round_side_classes.buy_group` is `saving` for an eco or force side, `analytics.buyGroupOf`, and the eco-and-force metrics read it, never the class list)
- `FlashPairs`: none (in memory; the flash-to-blind pairing that `Utility` and `FlashBlinds` consume)
- `Utility`: `utility_events`
- `FlashBlinds`: `utility_flash_blinds`
- `AimFacts`: `aim_shots`, `aim_hits`, `aim_encounters`, `aim_encounter_shots`, `aim_kills` (knob-free analysis outputs; utility weapons are excluded from every fired, damage and first-damage/first-fire tick, as aim_encounter_shots and aimRuleHit do)
- `AimRules`: `aim_shot_rules`, `aim_encounter_rules`, `aim_kill_rules` (the interpretation under the five aim settings)
- `GrenadeLinks`: `grenade_links`
- `ThrowFacts`: `throw_facts`
- `ZoneLinks`: `lua_event_zones` (no fingerprint input for the zone set: `zoneSetChanged` deletes the map's stamps instead; reads never re-link)
- `EncounterBuild`: `encounter_windows`, `encounters`, `encounter_window_samples` (written by `encbuild.EncounterBuildStep` under the compute slot, rows and stamp in one transaction; see the exception below)
- `CommSegments`: `comm_segments` (written by `commseg.Step` from the analysis sidecar's voice section, from both `library.analyzePass` and `analyseMatchBatch`, rows and stamp in one transaction; the stamp is the fingerprint under `VOICE_SILENCE_TICKS`; a present match with no player talk and an absent or unknown match both write zero rows and a stamp). Each segment carries a positional anchor at its start tick (`commseg.Anchor`, input `comm_anchor_rule`): `pos_status` sampled / dead / no_sample from the analysis sidecar's counted tick sample at the 1 s grid point (the match tick rate's multiple) at or before the start, never interpolated and never the replay sidecar; `anchor_zone` resolves through `zones.Resolver` over the map's zone set and pack floor layers. A zone-set effective change or a map-pack write deletes the map's CommSegments stamps (`markCommAnchorsBehind`), as ZoneLinks does.

The user-settable inputs, each a declared derivation Input (`inputValue` in `derivations.go`):

- Trade window and trade opportunity distance: `analysis_config.trade_window_s` and `trade_opp_distance` (`schema.sql`, `analysis_config`). Inputs `trade_window` and `trade_distance`, read by `TradeOpps` only (`PlayerRounds` and `KillTags` read its answered set).
- Buy loadouts: the `buy_loadouts` table (`store/buyloadouts.go`), valued against `equipment_prices`. Input `buy`, read by `Classify`.
- Flash blind floor: `analysis_settings` key `blind_floor_ms`. Input `blind_floor`, read by `FlashBlinds`.
- Aim knobs: `analysis_settings` keys `aim_engage_window_ms`, `aim_shot_cone_deg`, `aim_ttk_grace_ms`, `burst_gap_ms` and `burst_min_shots` (defaults in `analysisSettingDefaults`, `store/analytics.go`). Inputs of the same names, read by `AimRules`.

To add one, follow [Adding a user-settable analysis value (analysis_settings)](#adding-a-user-settable-analysis-value-analysis_settings).

Import normalization notes (sanctioned by the rule above; this list is closed for sanctionable deviations):

- **Parser-defect repair** (i):
  - **The parser's double dispatches are deduped at import.** FlashExplode and most grenade-bounce SOS messages dispatch twice from demoinfocs, so the first dispatch wins (`extract.agg.blastSeen`, `extract.agg.bounceSeen`): one detonation or bounce is one stored row, carrying the first message's position. The fire-cue wave dedupes per (source entity, tick, soundevent name) (`extract.agg.fireCue`), first message wins the key.
  - **Half-time score race fix is a parser repair.** `GameHalfEnded` fires before the winning round's score increments, so the half scores are resolved at the next freeze end and the CT/T sides are swapped back when side switches have already happened. Code: `extract/agg.go` `freezeEnd`, the `halfPending` branch that sets `halfCT`/`halfT`.
  - **Inferno fire type overrides the startburn label.** The `inferno_startburn` event always carries `EqIncendiary` from demoinfocs, so the fire type is read from the inferno entity's `m_nInfernoType` (0 = Molotov, 1 = Incendiary; unknown or absent keeps the event's own label). Verified pure against the thrower's rows on all 88 golden startburns (`TestGoldenInfernoTypeMatchesThrownWeapon`). Code: `extract/handlers.go` (the startburn handler, around lines 354-370, and `infernoTypeWeapon` around line 759).
- **Scope decisions** (ii):
  - **Round end columns (`rounds`).** `win_tick` is the tick the point was scored (the win event, never the end of the round). `round_end_tick` is the round's real last tick: the next round's `start_tick` - 1, or the match's final tick (`matches.duration_ticks`) for the last round. The import stamps it (`models.StampRoundEnds`, written by `SaveExtracted`); every consumer that needs where a round stops reads it (`roundRowSelect` durations, `map_avg_round_seconds`, clutch stop tick, encounter round ranges, `roundPlayRange`, and the replay's round cuts: `roundcut.js` `roundCutTick` (rounds carry `roundEndTick`), `analytics.DropWindows`, `analytics.DefuseKits` and `analytics.ActionIntervals`, which take the stored round spans). Never derive the end from the next round's start at read time.
  - **Round boundary attribution is analysis, not import.** The import keeps the round that was open at dispatch (`observed_round` on `events`, `generic_events`, `chat` and `sound_events`) and drops only the rows that sit on a DISCARDED round's start tick (`extract.agg.claimBoundary`: the same parse-scope discard as knife, warmup and pregame, so a discarded round takes its boundary rows with it; kill and damage rows are never dropped). Moving a boundary row to the next stored round, for all four round tables, is `RoundAttribution`.
  - **Knife, warmup and pregame round discard is at import.** The extractor drops those rounds in `extract.agg.roundStart` — one gate, `pregame` in `extract/handlers.go`, which covers both pre-match and post-match rounds. It is a parse-scope decision and is deliberately not user-settable (owner ruling, 2026-12-13). See the counted-rounds text in the domain-rules list near the end of the Conventions section.
  - **Rows dispatched before the first counted round carry round 1.** No round was open for them, so `extract.agg.evRound` stamps them round 1 (inside the match's round range) and the import's dense renumbering (`extract.build.renumber`) moves them onto the first stored round with every other row — they are kept, never dropped.
  - **`post_match` is stamped at import.** An event dispatched outside the real play window (`extract.helpers.realPeriod`: the match has started, warmup is over, the game phase is past Pregame) is stored with `post_match` set instead of being dropped — an eligibility gate on event-derived folds, a sibling of the knife/pregame discard.
  - **Pre-first-round gates.** Positions and state are sampled only after the first counted round opens (the local `gateOpen` in `extract/extract.go` `Parse`), and voice chunks wait behind `voiceGate` (`extract/voice.go`). Owner ruling, 2026-11-12.
- **Naming and precision normalization of observed values** (iii):
  - **Bomb drop and pickup position sourcing.** A `bomb_drop` takes its position from the carrier (`detail_json` `source: "carrier"`, with the bomb entity position in `bombPos` when known). A `bomb_pickup` takes the bomb entity position, or the picker's position as a fallback, and records which in `detail_json` `source`. Code: `extract/agg.go` `bombDropped` and `bombPickedUp`.
  - **Round start money source pick.** The first tick sample of a player's round wins over `m_iStartAccount`, because it is the more accurate reading of one fact. Code: `extract/agg.go` `applyFirstTickMoney`.
  - **Spend delta with counter-reset handling.** A cumulative spend counter that went DOWN (a match restart resets it) reads from 0, so the current total is the spend since the reset. Code: `extract/agg.go` `freezeEnd` (the `lastSpent` baseline).
  - **MVP counter diff.** Counting a round MVP is a diff of the scoreboard MVP counter at RoundEnd, owner-accepted. Code: `extract/agg.go` `mvpScan`.
  - **Weapon and utility category labels, and armour-flag folding, are naming, not judgement.** The `weapon_pickup` `cat` ("gun"|"util"|"kit"|"other") is stored — every item_pickup row is kept, `other` the label for a knife/C4/armour/unknown acquisition — and `extract/drops.go` `dropCat` is the ONE classifier that stamps it, so consumers never re-derive it; `deathinv.go` classifies a held item's `kind` (primary, secondary, util, knife_or_other), and `freezeGearOf` folds the armour flags into the freeze loadout. Code: `extract/agg.go` `weaponPickedUp` (the handler that stores the row with its cat), `extract/drops.go` `dropCat`, `extract/deathinv.go`, `extract/helpers.go` `freezeGearOf`.
  - **Replay-only quantization and change compression are display precision.** Grenade paths emit a sample only after the projectile moves `pathEpsilon` (0.1 u), fire cells are quantized to `cellGrid` (0.1 u), and the sidecar rounds tracks to 0.01 u (`quantTrack`) and fires (`quantFire`). They are presentation precision, not facts. Code: `extract/grenadepath.go` `pathEpsilon`, `extract/firecells.go` `cellGrid`, `sidecar/tracks.go` `quantTrack`, `sidecar/fires.go` `quantFire`.
- **Metadata written with the row** (iv):
  - **Two-fact status flags are stamped at import** (owner, 2026-12-14). A derived display STATUS FLAG (a boolean badge for the UI — metadata, not a statistic and not a game-behavior interpretation) may be stamped with the import's own facts: the chat-locked badge (`ChatLocked`: no net key came with the demo AND encrypted messages were seen) and the key-found badge (`KeyFound`, the demo's `.info` companion supplied the key), both written into the sidecar's voice header (`internal/library/library.go`, `facts.Voice`) and served to the match header by `voiceservice.go`.
  - **Import metadata is unit conversion and row counts, never a gameplay statistic** (owner, 2026-12-14). Four fields written WITH the match row are METADATA: unit conversions of stored facts (ticks → seconds, e.g. the match's `playbackTimeS`) and counts of stored rows (`RealRounds`, `SideSwitches`, `WarningsCount`). Gameplay statistics are never derived at import. Code: `extract/build.go` `build`.

Architectural exceptions (declared in PRODUCT.md):

- **Encounter windows are built in analysis, from the analysis sidecar.** The import writes only the analysis sidecar (`<match dir>/analysis/analysis.bin`: full-precision frames, counted tick samples, raw door facts, raw smoke facts). The `EncounterBuild` derivation (`internal/encbuild`: `EncounterBuildStep` runs it when the stamp is stale, `BuildEncounters` loads the stored facts, `Build` is the pure rule) reads that sidecar plus the match's rounds, events and map, and leases the render geometry (`encbuild.EncounterGeometry`). The smoke cell rule (journal pairing `smokerule.Pair`, decode, growth and the HE carve `smokerule.MaterializeSmokeVoxels`, `smokerule.HEBlasts`) lives in `internal/smokerule` and is pure: encbuild calls it and does not import `internal/extract`. The replay's smoke cells are the same reconstruction, run by the analysis producer (`encbuild.ReplayRuleFacts`), so the import writes no cells. Its fingerprint is the `encounter_build` Analytic's composed fingerprint (plan WP-6.3, PD-11: that definition's script and config ARE the rule — its config inputs carry the sampling method id, the grid density and the timeline thresholds, bounds-checked against the registered `VIS_*` entries; `encbuild.LiveRuleSpec` reads the rule from the same catalog entry and `analytics.EncounterRuleFingerprint` composes the root), plus the `SMOKE_RADIUS` fallback, the tick-speed rule (`encounter.SpeedRuleCanonical`, input `tick_speed_rule`) and `encounter.BuildVersion` — `encounter.RuleCanonical` stays the build's round-trip self-description only. The Analysis Primitives visibility section still edits those five values; `AnalyticsService.SetAnalysisConfig` writes them into the Analytic's config through the ordinary definition transition (`saveEncounterRuleConfig`) before it publishes, so an edit stale-marks the built windows through the same stamp path. The stamp is the fingerprint plus the content hash of THIS match's map's render and door geometry (`analytics.EncounterBuildStamp`, written as `<fingerprint>:<geometry hash>`; `encounter.GeometryCache.ContentHash`). `encbuild.Stale` compares it with the match's own map's current hash, so a re-exported map's matches go stale; the SQL freshness check (`stampCurrentSQL`) compares the full stamp with the published fingerprint and the match's map's hash in `map_geometry_hashes` (published by `encbuild`'s map-hash read during analysis, `store.PublishMapGeometryHash`, and by the export-time republish after promote — `cs2extract.go` `publishGeometryHashes`, which sets the run's `geometryChanged`), so a re-exported map's matches also read stale for metrics. A map with no published hash fails closed. The speed reads the match's own tick rate (a match fact, not a setting). A missing analysis sidecar or a map with no geometry FAILS that match's analysis; windows are never skipped silently. A stale stamp recomputes (no Reprocess). Rows and stamp commit in one transaction (`store.WriteDerivation`, `store.ReplaceEncounterWindowsTx`). The step runs under the compute slot before `ComputeContextProgress`, so `AimFacts` reads current rows. Analysis takes no machine work token, only the compute slot — EXCEPT visibility analysis: a run whose `EncounterBuild` stamp is stale (it leases render geometry) takes ONE budget token before the slot (owner, 2026-12-14; `recomputeRunner` `runJob.visibility`, token-before-slot is the lock order), while a current match takes none. A recompute batch with stale builds runs them under that slot like any other member, and shows one steady `spectra:encounter-build` state per batch. **Bump `encounter.BuildVersion` whenever the build rule's code changes — POST-RELEASE; until the first release the value is frozen (see the versioning freeze).**

Bespoke deviation (declared in PRODUCT.md):

- **Bot takeover identity remap stays at import** (DATA-BOUNDARY-EXCEPTION-11). Each event's participant reads are remapped from the bot to the human identity. Moving it to analysis would need the raw bot identity stored on every event (owner ruling, Nov 2026). Code: `extract/takeover.go` `pairIdentity`, applied per event by `remap.pair`.

Design notes (bend nothing):

- **The team label pick stays in `synthCaptains` (`store/team_captains.go`).** It writes the canonical team names once, so the frontend cannot drift (owner ruling). `lib/teams.js` `pickPlayer` is the frontend twin.
- **Zone label language stays as it is.** Localization will be handled at the extraction layer later (owner ruling).
- **Profile window size is a registered metric constant.** `PROFILE_WINDOW_MATCHES` (`thresholds.ProfileWindowMatches`, read by `career_profile_window_mean_20` through `{{CONST:…}}`) is the career window mean's 20 matches. No frontend copy exists to read it, so it is not generated to JS.
- **Knife is one stored weapon name.** The parser writes `Knife` for every knife model; `models.KnifeWeapon` is that name and the metric seeds spell it through `{{KNIFE_WEAPON:col}}` (replacing the name LIKE patterns the match weapon totals used).
- **Zone values carry the credit gates.** A zone-value binding reads the same population as its zone count metric: the zone statements join `kill_credit.counts_as_kill` (kills), `counts_as_death` (deaths) or `damage_credit.counts` (damage), the same gates `zoneCountKinds` (`internal/store/zone_sql.go`) names for the stored `match_zone_*` rows, so the built-in zone figures and the stored rows agree. Declared in PRODUCT.md as DATA-BOUNDARY-EXCEPTION-5.
- **Raw event counts stay raw by name.** The `raw_` seeds read event rows before the credit rules (`raw_round_kills_total` is the round-score cross-check), and their docs say so. Aim accuracy (`aimRuleHit`, the aim hit rule) and the utility damage (`utility_events.damage`, the stored paired definition) count their own rule, not `damage_credit`.
- **Counter-strafe fraction is a game fact, not a setting.** It is the registered threshold `COUNTER_STRAFE_FRACTION` (`thresholds.CounterStrafeFraction`), read by `AimFacts`, and it is not an `analysis_settings` row (owner ruling).
- **Grenade carry caps are game facts in the registry.** `UTIL_CARRY_MAX` and `UTIL_FLASH_CARRY_MAX` (`thresholds.UtilCarryMax`, `UtilFlashCarryMax`, cited to CS2.md "Grenade purchase / carry limits") are read by `lib/loadoutdefs.js` (generated) and by `validateCarryCaps` in `SetAnalysisConfig`, so the editor and the save agree.
- **Floor learning constants are registered, and the scan key carries them.** `FLOOR_FRAME_RATE`, `FLOOR_SAMPLES_PER_SECOND`, `FLOOR_REACH` and `FLOOR_STEP_HEIGHT` feed `floorlearn`; `floorlearn.ScanKey` folds `FloorLearnVersion`, those values and the floor file hash into the `floor_scans` record, and the replay analysis stream fingerprint carries the same key (`streamInputs.FloorScan`). A change rescans the matches and republishes their streams.
- **Utility prices come from the extracted game data** (`equipment_prices`), never from code. A held utility kind with no price is NULL in `death_utility` (`DeathUtility` leaves `Value` and `Total` nil), never $0.
- **Free spawn pistol.** A default sidearm counts as free gear ($200) when its original owner (`m_OriginalOwnerXuid`) is unrecorded, is the holder (self-owned), or played on the holder's side that round; it is EXCLUDED ($0) only when the owner is known and was on the other side that round, or is absent from the round's roster. The full rule, including the $200 and $0 cases, is in CS2.md under "Original owner decides it" (around line 853); code: `analytics/lossbonus.go` `FreePistols`' owner predicate.

Display transforms (display behaviour, not game facts; owner rulings 2026-12-13, 2026-12-14):

A surface may transform a stored or raw value for display only if the transform never changes the stored number, is never stored itself, and is never shared with another surface; Replay's cadence effects (decoy schedule, C4 beep curve, cue timing — freeze drops and match-point jump re-fires included) additionally claim no game event.

Exceptions that are not display transforms:

- **Heatmap raster bucketing runs in the service** (owner, 2026-12-14; DATA-BOUNDARY-EXCEPTION-6). The presence/heatmap raster buckets raw import facts (positions/frames) into cells server-side for display — rule 2's bucketing executed in the service, because the cells are bounded by the data's own extents, not by a fetched row set (a view can neither fetch the analysis sidecar's frames nor know the bounds first: `heatmap.go` `heatmapRaster`, `analyticservice.go` `GetHeatmap` / `presenceRaster`). Its grid is never stored, never freshness-tracked and never shared with another surface (the report dumps exclude the heatmap tabs, `internal/report/*_dump.go`; the frontend's heatmap reads are uncached, `lib/services.js` `getHeatmap`).
- **Presence excludes freeze time — a rule of the presence heatmap** (owner, 2026-12-14). Presence (dwell) skips every frame inside a round's freeze window; that is part of the definition of presence, not a display choice. The canonical rule is `frontend/src/lib/rounds.js` `inFreezeTime` / `freezeWindowAt`, and `analyticservice.go` `inFreezeTime` is its Go twin (the raster runs server-side, so the service needs its own copy). Each side has its own pinning test with the same cases (`heatmap_kinds_test.go` `TestInFreezeTimeWindowRule` and `lib/rounds.test.js` `inFreezeTime`); no single test runs both implementations against one shared fixture. The frontend twin's Replay consumers are the sound/decoy/bullet display timings (`replay/sfx.js`, `replay/decoy.js`, `replay/bullets.js`), and **any future Replay dwell/presence surface must apply the freeze rule** (owner, 2026-12-14).

### Built-in heatmap kinds are sideloaded statements (owner, 2026-12-30)

The built-in kills, deaths, damage, K/D and the ten grenade kinds draw their rasters from the statements in `src/heatsql/<kind>.sql`: one file per kind, embedded by Go (`src/heatsql.go`, `builtinHeatSQL`) and generated for the frontend as `HEAT_BUILTIN_SQL` (`frontend/scripts/gen-builtin-sources.mjs` writes `src/lib/builtins/generated/heatsql.js`; `frontend/src/lib/heatkinds.js` imports it). One text per kind feeds the raster and the event list. They are read by the sideloaded read (`UserKindService.GetUserHeatmap`, `metrics.RunPositions`) in the match, career and map views. Each statement is the positions shape a sideloaded kind returns; K/D is the kills statement (positive) minus the deaths one (negative), through the same signed combine. A statement's rows are the same rows the Go rule plotted, and `TestBuiltinHeatSQLGoldenGrids` (`src/heatbuiltin_golden_test.go`, reading the same `src/heatsql` files) pins every kind, filter by filter, to the golden hashes of `TestHeatmapGoldenGrids` and checks the map and career reads against the built-in Go reads. Change a statement only with that test green.

- The grenade statements set `requiresCurrent: 'grenade'`: `scopeSet` drops every match whose `GrenadeLinks` or `Utility` derivation is stale (`heatGrenadeCurrent`). The gate removes matches; it grants no table access and is available to user kinds.
- The zone values (the match, map and career zone reads of presence, kills, deaths, damage, K/D and the ten grenade kinds) have their statements in `HEAT_BUILTIN_ZONE_SQL` (same file). Each is the zones statement a user kind takes, over `event_zones` joined to its event and match, the credit joins of the stored zone counts (`kill_credit`, `damage_credit`), and the view's filter binds. The Go zone-value reads (`GetZoneValues`, `GetMapZoneValues`, `GetCareerZoneValues` and their tally) are retired: the statements are the only zone figures. `TestBuiltinZoneValuesPinned` (`src/zonebuiltin_pinned_test.go`) pins each statement's figures to a digest over every filter the zone views send, in the match, map and career scopes, including `includeUnknownZ` (the `:include_unknown_z` bind, 1 when the view counts a sample with no usable Z inside a band); a digest moves when a statement, the filters or the fixture change. Its team-kill test (`TestBuiltinZoneTeamKill`) pins the deaths credit gate (a team kill is a death, never a kill). The zone views' value reads (`getZoneValues`, `getMapZoneValues`, `getCareerZoneValues` in `services.js`) run these statements through the sideloaded read.
- The built-in event lists (`heatEventList`: the region drill of `getMatchHeatmapEvents` / `getMapHeatmapEvents` / `getCareerHeatmapEvents`) take their rows from the same statements, for kills, deaths, damage, K/D and the ten grenade kinds. The statement selects which rows exist and their event columns (event id, tick, seq, names, flags, positions, `detail_json` absent: the payload is read per row); Go admits each row with the raster's rule (`heatPoint.admit`, the box or the zone of `box.Zone`), then assembles the rich row with the shared enrichment (match order, rosters, grenade pairing, zones). The Go events walk is retired. `TestHeatKillListPinned` and `TestHeatGrenadeListPinned` (`src/heatevents_test.go`, `src/heatgrenadelist_test.go`) pin the rows, order, totals, pairing fields and a page.
- The zone click's membership is still the Go resolver (`zones.Resolver` at read time), not `event_zones`: the documented rule is the point's zone under the active set, and a stored linkage can lag a zone-set edit. Moving it to SQL needs that rule decided first.
- Not converted: presence and comms heatmaps (sidecar files). The Go raster reads (`getHeatmap`, `getHeatmapKD`, `getMapHeatmap`, `getCareerHeatmap`) remain as the user components' API for every kind, and the Go raster rule (`eventHeatPoint`) still backs them; the frontend's built-in kinds take the sideloaded read.
- A sideloaded list row (`UserEventRow`) that names its event (a match and a seq the events table holds as a kill, damage or grenade row, `heatKindOfEventRow`) carries `event`: the same `HeatmapEventRow` the built-in list shows. `attachUserEvents` builds it with the shared `richHeatRow` and `finishHeatRows` (the built-in list uses both too). A grenade row counts only in a match whose grenade derivations are current. A row that names no such event keeps its plain fields. `TestUserEventsRichRows` (`src/userevents_test.go`) pins a user kill row to the built-in kills row.

### Replay and the replay sidecar are one-to-one (owner, 2026-12-13)

**Nothing but Replay reads the replay sidecar** (`internal/sidecar`, served by `main.go` `handleSidecar` and `voiceservice.go`). **Replay reads no DATA but the replay sidecar.** Static game assets, Replay-owned UI state (prefs, saved filters) and app glue (event subscriptions, dialogs, error formatting) are not data reads and fall outside the rule by definition; the import ratchet lists them so any new read fails closed. One-to-one governs which subsystem parses the data, not which view may trigger a sanctioned loading-ladder warm — Match's tier-1 preload may fetch sidecar documents (`Match.svelte` `preloadReplay`). The reason: Replay's performance needs may change, and no other subsystem may couple to its storage format or sampling. Analysis-side readers (heatmaps, floor learning, encounter building) use the separate **analysis sidecar** (`internal/asidecar`). The two contracts evolve independently; the small amount of duplicated data is accepted. Import and analysis own facts, the sidecar owns availability, Replay owns presentation. There are no DB fallbacks: missing data is an honest "unavailable" state.

Not data reads (owner rulings, 2026-12-13). These are the ONLY non-sidecar sources Replay may read:
- **Static game assets**, read-only presentation assets: map-pack tiles and the loading slide and logo (`/api/mappack/`, `/maps/`), the map-pack notice (`/api/mappack/<map>/notice.json`, availability on this machine, evaluated per request with no DB), door geometry (`/api/doorgeom/`), and icon and sound manifests and banks (`/api/icons/`, `/api/sounds/`).
- **Replay-owned UI state**: Replay's prefs (layers, volumes, mutes, skip-freeze) live in Replay's own prefs store, which is neither SQLite nor the sidecar. Volumes shared with Settings stay shared prefs.
- **App glue that is not data**: event subscriptions, file-save dialogs and error formatting (the `allowed` rows in the ratchet).

Not exceptions. These go INTO the replay sidecar:
- match facts written at import;
- floors (learned floors and confirmed floor spots);
- the attributed rounds of the four round-carrying feed documents (`rows`/`events`/`sounds`/`generic`): the import writes `observed_round`, analysis owns `round`, rewritten after every analysis commit (`library.RewriteReplayRounds` from `PublishAnalysis`, owner ruling 2026-12-14); Replay refreshes these documents in place when `spectra:analysis-done` names the open match from EITHER announcer — a recompute (`analyticservice.go`) or an import/reprocess publish (`internal/library/library.go`, after `PublishAnalysis`) — the live-refresh wave.
- analysis results Replay shows (encounter windows, kill credit, death drops, the smoke cells, the door destroyed and damaged spans). The producer rewrites a small replay-owned analysis stream atomically after each analysis DB commit, and `meta.json` carries `analysis: pending|current`.
- canonical rules (the K/D/A/ADR fold, kit matching, DropWindows the drop ground-visibility window), which are computed by the producer — the fold and kit matching re-applied in the frontend only by Replay's playhead-bounded live values (PRODUCT.md **Replay exemption** — bounded by the playhead, never stored), DropWindows stored on the stream's `drops` block (`internal/analytics/dropwindows.go`); no other surface folds them again.

The replay analysis stream fingerprint (`internal/library/replayanalysis.go`, `streamInputs.fingerprint`) covers: the live fingerprints of `KillCredit`, `DamageCredit`, `DeathDrops`, `EncounterBuild`, `TeamSides` and `AliveCounts` (the derivations whose rows the stream reads **directly or through a declared upstream chain** — the producer also reads `events.round`, RoundAttribution's output, in `buildKitStream`/`attachDropWindows`/`buildBombActions`, and RoundAttribution needs no entry because its fingerprint already chains into KillCredit's; `analysisFingerprintDerivations`); the match's tick rate; the kit thresholds `KIT_LAMBDA` and `KIT_MATCH_MAX` (`analysisStreamThresholds`); the map's floor file hash and `FloorScan` (`floorlearn.ScanKey` over that hash — the learning version and parameters); `sidecar.AnalysisStreamVersion` (the stream format and producer rule version); `floorlearn.ElevationBuildVersion` (the floor builder); and `smokerule.RuleVersion` and `doorrule.RuleVersion` (the smoke cell and door state rules, applied on the raw facts). Bump the version constants when a block's producer code or shape changes, and the rule version when its rule changes — POST-RELEASE; until the first release these values are frozen (see the versioning freeze). A new direct store read of a derivation's rows in `buildAnalysisDoc` needs its derivation added to the list; a derivation already reached through an upstream chain does not.

The stream's contents (`internal/sidecar/analysis.go`, `analysis.json`): `kills`, `drops`, `windows`, `stats`, `kits`, `floors`, `smokes` (one row per smoke generation: round, entity, detonation and expiry ticks, position, and the resolved cell delta stream the replay draws) and `doors` (one row per door with destroyed or damaged spans, keyed by classname and origin) and `teams` (one row per counted round, the TeamSides output: `[round, teamOnCT, teamOnT, winnerTeam, scoreBefore|null, matchPointCT, matchPointT]`, team keys `'ct' | 't'` (the team's final side). `teamOnCT`/`teamOnT` are the team on each side that round (`round_player_sides.team`), `winnerTeam` is `rounds.winner_team`, `scoreBefore` the team scoreline before the round (null once a round has no settled verdict), and the clinch flags are `rules.MatchPoint` over that scoreline, the one copy of the regulation and overtime rule) and `bomb` (the plant/defuse attempt pairing, `analytics.ActionIntervals`: `[action, startTick, endTick, closedBy, steamId, round]` — begin → completion | abort | round end, actor-gated, next-begin capped; the producer pairs, Replay reads pairs) and `alive` (the `AliveCounts` derivation's stored rows verbatim: `[round, tick, seq, side, alive]`, the HUD's per-side alive flank). Replay reads the round's side and team from `teams` (and the player's side from `meta.roundSides`, round_player_sides) and derives nothing: the side-switch rule lives only in the TeamSides derivation. The replay's pose timeline stays in `doors.json` (the raw pose runs, `sidecar/doors.go`): the replay's door state is the analysis's, and its pose is the demo's. The import's replay stream no longer carries smoke cells (`smokevoxels.json` is gone) nor derived door spans. Replay shows no smoke cell and no door state while the analysis is pending (the cloud falls back to the fixed circle, and doors draw at their pose with no state). While it is pending the teams rows are absent: no match-point stinger, no team filter, no team side, no HUD score; the player's side in a round still comes from `meta.roundSides`.

Enforced by:
- `internal/sidecar/boundary_test.go`, covering importers and Replay-serving code with no store access;
- `sidecar_route_test.go`, which serves every stream with an empty DB;
- `frontend/src/lib/replay-sidecar-boundary.test.js`, a ratchet over Replay's import closure. It fails on new reads and on stale entries. Its remaining rows carry their SIDECAR wave and shrink to the non-data reads above.

### Adding a threshold (one source of truth)

Every analysis or metric threshold VALUE is written once, in `internal/thresholds`
(`All`, plus the typed consts it declares). Go consts, the SQL `{{CONST:NAME}}` macro
(`store.metricConstants` derives from it), the AnalysisConfig defaults and the frontend
copies all derive from that registry. To add or change a threshold:

- Add the entry to `thresholds.All` (and its typed const), with a `Source` (a `game`
  entry must name an existing CS2.md bold topic in `Ref`), the `Axis`, and the `Consumers`.
- Import the typed const in Go; set `Consumers.SQL` to expose it to metric SQL and
  write `{{CONST:NAME}}` in the SQL; set `Consumers.JS` to expose it to the frontend.
- Run `go generate` in `internal/thresholds` to rewrite
  `frontend/src/lib/thresholds.generated.js`. `TestGeneratedJSIsCurrent` fails while it is stale.
- Name every new SQL constant in the metric-language manual's constant list
  (`frontend/src/lib/docs/manuals/metric-language.js`); `TestManualListsEveryConstMacro` pins it.
- A value change reaches an existing database's metric SQL only through a wipe:
  `fillRunExprs` fills `run_expr` only where it is empty.

Replay's display estimates are not thresholds: single-copy presentation
constants over stored rows (smoke/fire fallback durations) live beside
their renderer and are never registered — stamping them would invent a
fact. DATA-BOUNDARY-EXCEPTION-10.

### Adding a user-settable analysis value (analysis_settings)

A value the owner sets in the Analysis Primitives rules panel (the flash blind floor
today, and the aim engagement window, shot cone, kill grace, burst gap and burst minimum, which the AimRules derivation reads)
is a row of `analysis_settings(key, value)`, not an `analysis_config` column: a new
column would not reach an existing database (no ALTER path), a new table does (the
buy_loadouts precedent). The mechanism, end to end:

- Its default is a `thresholds.All` entry (`Axis: AxisAnalysisRule`, `Consumers.Go` and
  `Consumers.JS` for the UI). Add the key const and a row in `analysisSettingDefaults`
  (`store/analytics.go`), and a field on `models.AnalysisConfig` filled by `settingsOf` /
  `applySettings` there. `GetConfig` seeds missing rows (ON CONFLICT DO NOTHING).
- It is a DECLARED derivation Input: an `In*` const and an `inputValue` case in
  `analytics/derivations.go`, listed in the Inputs of every derivation whose rows read it,
  and mapped in `configInputs` (`derivations_test.go`). A save then re-fingerprints only
  those derivations (`SetConfig` publishes the fingerprints in the same transaction).
- Validation lives at the persistence boundary: `AnalyticsService.SetAnalysisConfig`
  rejects values outside the same bounds the UI input carries (the UI check is a
  convenience, the service is the gate). The UI field is a `CFG_FIELDS` entry in
  `views/AnalysisPrimitives.svelte` with a `CFG_RANGE` bound and a `saveCfg` payload key.
- Metrics never read the setting: a rule outcome is stored by the derivation at analyze
  time (for the blind floor: `utility_flash_blinds.counts`), and the metric aggregates it.
- A value that is a game fact (the CS2 fixed simulation rate, UTIL_DEFAULT_TICK_RATE) is a plain threshold, not a setting.

### New builtins share from the start (owner, 2026-12-08)

- **Metrics:** write a new builtin metric with the existing macros wherever one
  fits. If the new metrics repeat a shape that no macro covers, add the macro in
  the same change. Never ship raw SQL to convert to macros in a later pass.
- **Components:** the same. Build a new builtin component from the shared
  components and helpers, and add the shared piece in the same change when the
  new work justifies one.
- **One composition per surface (rule, owner 2026-12-31).** Every built-in
  heatmap and zones view is the same composition: the view declares its SCOPE
  and nothing else. `HeatmapScope` (`components/HeatmapScope.svelte`) takes
  `{kind:'match',matchId,map}`, `{kind:'map',map}` or `{kind:'career',steamId,map}`
  and supplies the viewstate key, the read, the list scope, the busy marker and
  the filter set. `ZonesScope` (`components/ZonesScope.svelte`) is the zones
  twin. A host panel loads what the scope needs (the match's scoreboard, rounds
  and players, bots included) and passes it in; it holds no read of its own.
  A pooled scope (map, career) shows no team, player or round controls and
  reserves its radar while no map is picked. The map control is `HeatMapPicker`,
  passed as `extraControls`. A user component uses the same two components
  from `spectra/helpers`, which is the model a user copies. A heatmap or zones
  scope is a content group: it holds no tab group and no sub-tab group. The Match, Map and Profile heatmaps and zones panels are the only
  users, and a new heatmap or zones built-in declares its scope rather than
  writing its own generate, key or map pick.

- **Tab groups, subtab groups and content groups** (owner, 2026-12-31): each built-in
  component is exactly one of three kinds, and a component never mixes two.
  A **tab group** (`components/TabGroup.svelte`, the one primitive, `level="top"`)
  owns its strip, its panes and the warm walk for its items; an item may hold a
  **subtab group** (the same primitive, `level="sub"`, rendered inside the item's
  pane) and nothing else. A **content group** draws panels or rows and holds no tab
  and no subtab state. The caller keeps each pick where it is stored today (the URL
  or a view-registry record); the primitive holds none. Panes mount on first show,
  then stay mounted and warm-hidden (never `display: none`). Warming is one walk
  (`staggerWarm` through `tabgroup.js`'s `tabWarmQueue`): every tab and subtab pane
  not shown, the overview included when another tab is deep-linked. A one-item subtab
  is never drawn. A content component that branches on a `sub` prop is split into one
  content component per subtab (the wrapper passes no `sub`).
  App.svelte's view walk (WARM_VIEWS) runs on the same `staggerWarm`, and its kept
  match, player and map panes are hidden with `warm-hidden` (never `display: none`).

### Adopting principles (meta)

- **Adoption means migration:** adopting a principle includes converting the
  existing code that violates it — the sweep over current call sites is part
  of the work, not a follow-up someone remembers: it ships in the same change,
  or in an explicitly queued follow-up (recorded with its fence and trigger,
  launched at the first opportunity). **Inconsistent application of a
  principle is worse than no principle at all** — a half-migrated codebase
  shows both patterns, readers can't tell which is canonical, and the stale
  one reproduces by copy-paste. A new rule that doesn't state its migration
  path is incomplete.
- **Differentiate by criterion, not by exception:** when entities that shared
  a common flow must be handled differently, first establish the exact
  general criterion that partitions the category — the property that decides
  which handling any member, present or future, receives — adopt it as the
  principle, and apply it to every member; the entities that triggered the
  fork are just its first instances (precedent: the bot-exclusion split is
  stated as "event-shaped reads keep names / roster reads filter", not as a
  table whitelist; the color-vs-pattern rule partitions by what the medium
  carries). The duty fires on **any** split of a category's handling —
  including a single sanctioned exception — and **inversely**: finding two
  similar entities that appear to have been split with no stated
  justification is itself a trigger to reconstruct the distinction,
  formalize it, and adopt it as a principle. Pin the criterion with a test
  where it's mechanical.

### The CLI shares code paths with the app (owner, 2026-12-28)

Wherever possible, a command-line action and the matching action in the app
run the same function. That function owns everything the work depends on: the
garbage collector setting, budget, options, input checks, paths and stored
settings. Each caller keeps only what is its own: the app its run lock, import
hold, events and progress; the CLI its flags, printed text and exit codes. Do
not copy a setup step into the second caller; move it into the shared
function. `runCS2Extraction` (`cs2extract.go`) is the pattern. Why: `-render`
once lacked the app's garbage collector setting, so memory measured with it
was up to 2.8 GiB too high.

**One Spectra per data folder** (`internal/datalock`). The app and every command
that opens the library or writes the data folder take an operating-system file
lock on `spectra.lock` in the data folder before anything there is touched, and
keep it until the process ends (flock on Unix, LockFileEx on Windows; a crashed
process releases it, and the file is never deleted). A second start stops at once:
a command prints "Spectra is already running. Close it, then try again." on stderr
and exits 1; the app shows the same sentence in a dialog and closes, and the first
window is untouched. A file system that cannot lock starts anyway and logs it.
Scratch XDG folders are independent. The lock is taken in `main`, not in
`store.Open`, so store tests that open temp folders are unaffected.

The command-line modes exist in non-production builds only (`//go:build !production`);
a release build (`-tags production`) has none of them, and the Settings data
export and import are the way users move data. The text below describes the dev modes.

`-import` (`cli_import.go`) uses `newImporter` (`importsetup.go`), the constructor
the app builds its importer with, and `headlessBudget` (`budgetsetup.go`) for
`-extract`, `-render` and `-import`: the saved parallel-work, memory headroom and
first-job reserve settings. The after-import work (profile pictures, one floor
scan) runs before the command exits; its failure is logged, not an import failure.
`-import` has no time limit; Ctrl-C or SIGTERM cancels the job (it ends cancelled)
and a second Ctrl-C ends at once. `-extract` and `-render` take the same signals
(`cliCancelContext`, `cli_extract.go`): the first cancels the run's context and the
second ends the process at once. The context reaches the map pool (a job waiting for
its work token gives the wait up, and no new map starts), the icon, sound and weapon
steps, and the radar tile sections. A read cancelled before its commit promotes
nothing, writes no database row, removes its staging root and exits 1 with
"Cancelled. Nothing was changed."; a cancel once `commitStagedRun` has begun is not
honoured (the commit runs to its end). A cancelled render keeps the maps finished
before the cancel, leaves no partial folder, and exits 1. The app passes a context that
is never cancelled, so its behaviour does not change. `-import` reads the CS2 data
first when it is missing, through `runExtract`, so the same cancel applies there.
`SPECTRA_TEST_DROP_OPS` is read only in dev builds (`store.SetDropFaultsAllowed`).

### CS2 data archive (export and import)

`exportCS2Data` and `importCS2Data` (`cs2data_transfer.go`) are the one path for moving extracted data
between machines (`MapPackService.ExportCS2Data` / `ImportCS2Data`, and in dev builds the CLI `-export-data` /
`-import-data`). The archive format lives in `internal/cs2data`: `manifest.json` first (format, archive
version, extractor version, app version, maps, per-file size and SHA-256), then the data files and
`database.json` (the rows a read writes: map packs with the game's extracted zones, weapons, prices,
sides). `cs2data.ArchiveVersion` is 1 and is raised only when an old archive would be read wrongly;
import refuses any other archive version or extractor version, naming both. Only allowlisted names
(`cs2data.ValidEntry`) are written or accepted. Never in an archive: matches, demos, avatars, settings,
the CS2 path, absolute paths, Steam ids, the user's own zone sets or zone edits.

Import checks the whole archive before anything live changes (`Open`, `Check`, `DecodeDatabase`), unpacks
into a staging run, and then calls `commitStagedRun`, the same tail a read uses (promote with
`carryOver`, so maps the archive does not list stay; the archive's high-res renders swap in per map;
geometry hashes republish; the database payload applies). Both are runs like a read (refused while a read,
render or video export runs; imports held). The export refuses when no complete data exists and writes
through a temp file beside the destination.

Every file a read writes is carried: `maps/<map>/` (pack and tiles), `render/<map>.render`,
`<map>.render.mats`, `<map>.floors` (the floor map a read always writes, which the floor scan and
elevation read) and `<map>.doors` (only maps that have doors), plus icons and sounds. Complete high-res
renders (`map-renders/`) are carried only when `mappack.RenderUpp` judges them complete. An export fails,
naming the file, on any data file the archive does not allow; leftovers (`.tmp`, `.new`, `.old`) are
skipped. Import refuses an archive unless every listed map has a pack row, `.render`, `.floors` and
complete radar tiles (`mappack.TilesComplete`, which accepts `tiles.unavailable`), checked before promote.
A duplicate map in the manifest is refused.

### One canonical way (consolidation conventions)

Adopted by the application-wide consolidation pass. Before adding any
helper, rule, class, or query fragment, check whether a canonical one
already exists — extend it instead of forking it.

Canonical homes (extend these, don't fork them):

| Concern | Canonical home |
|---|---|
| Negative-round filter semantics | `frontend/src/lib/rounds.js` `isCounted` — the `number >= 1` guard (the ONE negative/legacy-round rule); round scoping for statistics is the round-grain `:round` metric bind (`internal/store/metric_scope.go`); event reads are match-wide (`models.EventFilter` carries no round fields) and a round's rows are selected in Go by the reader (`round_detail_test.go` `roundDetailOf` fetches match-wide and filters, pinning the exact-round match) |
| KAST / K-D expressions | fully retired from production — every KAST% and K/D number (per match and career) is a stored metric row read through the series read (`GetPlayerMetricSeries`); no Go oracle and no SQL const survives (`kastPerMatchSQL`/`kdPerMatchSQL`/`kastCareerSQL`/`kdCareerSQL` are gone with the career dual-write removal) |
| Player-name joins | `store.playersJoin` — builds the join fragments; LEFT joins carry the empty-steam guard, INNER deliberately do not |
| Column lists | one `<table>Cols` const per table in `internal/store`, pinned to the DDL by `TestColumnListConstsMatchSchema` |
| Delete-then-insert writers | `store.replaceMatchRowsTx` — voice/plugin/`SaveExtracted` keep bespoke tx (atomicity/upsert reasons in code) |
| Single-match lookups | `store.GetMatchSummary` / `GetTeamNames` / `GetPlayerRefs` — never fetch the whole library for one row |
| EventRow → Event | `models.EventFromRow` (payload-free by design); blind-event payloads reach analytics via `store.GetBlindFlashDetails` |
| Read-side cache | `lib/services.js` `cachedRead` — keyed `(method, args)`, flushed on every `spectra:*` event and on mutating wrappers |
| View-local state (non-nav) | `frontend/src/lib/viewstate.svelte.js` `seed`/`remember` — THE process-scoped registry (process-lifetime only; never web storage, never URL state); match-scoped keys `matchKey`, navigation arbitration `arbitrate` (pure, `(prev, route) → next`), test hook `resetViewState()` |
| Generic-payload labels | `lib/replay/eventlabels.js` — THE one labeler, Replay-side (display text is Replay's; import stores the raw payload only) |
| User-facing chrome copy | `frontend/src/lib/strings/` — THE catalog (free chrome copy; `index.js` is the only import path, `fill()` the only composer) + mechanical pin `frontend/src/lib/strings-audit.test.js` |
| Dialogs / popovers | `lib/components/Dialog.svelte`, `lib/components/Popover.svelte` — Escape/outside-click/focus-return; busy-gating stays with the consumer |
| Search suggestions | `lib/components/SuggestInput.svelte` — the ONE suggestion dropdown; sources `store.ListMapNames` + `ProfileService.ListPlayers` |
| Sort headers / stat cells | `lib/components/SortTh.svelte`, `lib/components/StatCard.svelte` — markup only; each view keeps its own sort state and backend |
| Match pickers | `lib/components/MatchPicker.svelte` — Explorer, Reports, Builder all use it |
| Radar coordinate transform | `lib/components/mapxform.js` `makeTransform` — THE pack→transform reader; camera/no-pack bounds fallback stay renderer-only |
| AudioContext resume retry | `frontend/src/lib/replay/audioresume.js` — THE gesture-retry home: the document pointerdown/keydown capture listeners, `tryResume`'s `RESUME_MS` race, the bounded gesture-free backoff and the early `primeAudioContext()` (load()-entry construction inside the opening click's activation window); consumed by BOTH engines — `replay/audio.js` (voice) and `replay/sfx.js` (sound effects) — which keep only their outcomes (`onRunning`/`onClosed`/`onFailure`) and guards |
| Round-boundary terminators | `lib/replay/roundcut.js` `roundCutTick` — no module scans `roundEnds`/`roundStarts` itself; every transient entity's round-scoped visibility ends at that composition MIN'd with its own terminators (P2 buckets keep the ratified `nextRoundStartTick`-only rule in `ROUND_POLICY`) — test-only oracles for producer rules are exempt and must stay unreferenced by production |
| CS2 asset extraction (families, step order, outcome wording) | `frontend/src/lib/assets.js` `extractAllAssets` — the CS2 data dialog (MapPackPrompt) runs it; Settings opens that dialog and runs nothing itself. The overall value and the rows come from the Go run state (`onAssetRun`), never from a frontend weight |
| CS2 read run state and progress list | Go `src/assetrun.go` (`assetRun`: rows for maps, icons, sounds, weapons, install; one overall fraction weighted by the part weights in `internal/mappack`; `spectra:asset-run` throttled, state changes never; `MapPackService.AssetRun` for a view opened mid-run, nil when no read runs). Map jobs report `mappack.WithMapEvents` (queued, step, finished; a render's planning and drawing stages, the read's radar tiles one stage). Frontend: `components/AssetRunList.svelte` (one list, both surfaces: here the dialog only), `assetrunrows.js` (pure text and estimate), `onAssetRun` in `services.js` |
| CS2 extracted-data change | `frontend/src/lib/services.js` `onAssetsChanged(cb)` (returns its unsubscribe) — fired by `extractAll` when a run ends, success or failure, after the icon/sound memos and the read cache reset. A view holding a value read from extracted CS2 data subscribes and re-reads on the signal. The run's OTHER signals are `rulesChanged` and `geometryChanged` (`ExtractAllOutcome`): `extractAll` kicks exactly one background recompute after the run when either is set — **Freshness**. The icon manifest holder is `frontend/src/lib/iconmanifest.svelte.js` `liveIconManifest()` (read `.value`; builtins reach it as `spectra/helpers`). Never add a one-time load of the manifest or the analysis prices |
| Job progress | `models.Job` — job-wide 0..1 (0 = indeterminate, never "0%") with the stage→range table beside the stage constants in `internal/models`; the emitter is `internal/library`'s progressReporter; render only through `StatusChip` (no second bar) |
| Cross-subsystem concurrency | `internal/budget` — THE resizable work-token pool (counting: one mutex + FIFO waiter hand-off; `SetSize` clamped `[1, MachineTokens()]` — the backend of the ONE machine-level "parallel work" setting) + `MachineTokens()` = THE thread ladder (GOMAXPROCS(0), floor 1; the three former `runtime.NumCPU` copies consolidated there); every run that leases external resources (import jobs, asset map jobs, visibility analysis — any run that loads render geometry or extracts assets — and a definition run whose `budget_participates` says or derives ON) takes ONE work token BEFORE the compute lock; an analysis run that leases nothing takes the compute slot only; token-before-slot is the lock order either way; nil budget = unbudgeted no-op (the test seam). Every budgeted job takes a kind and, for a render, the map's name: `budget.Acquire(done, kind, name)` returns a `*Job` whose `Release` is idempotent and nil safe (`internal/budget/job.go`; the kinds are `KindMapDrawing` renders, `KindMapRead` radar reads, `KindDemoImport`, `KindVisibility`, and the shared jobs' own names). Memory is admitted on the machine's allowance, not one job at a time: `allowance = available - outstanding`, `outstanding = max(0, idle + the placeholders of the running jobs - actual)`, where actual is Spectra's memory now (`processMemory`) and idle its memory with nothing running. A job starts when the allowance is above `headroom + its placeholder` and a token is free; nothing running always starts; FIFO, no overtaking. A placeholder is the kind's measured peak (renders start at the `first_job_reserve` setting, default `FirstJobReserve` = 4 GiB, `SetFirstReserve`; imports `ImportReserve` 2.2 GiB; visibility `VisibilityReserve` 1.6 GiB; other kinds none until measured), added under the lock with the grant and removed at Release, never earlier. Peaks are measured, never estimated: Spectra's memory is sampled every 100 ms while a job runs; a job that ran alone records its growth over idle; when all running jobs are one kind, that kind's peak is raised to the growth over idle divided by their count; mixed kinds record nothing. Idle is sampled when the last job ends (after returning freed memory to the OS). The running named set is published on each change (`SetHeavyNotify`; only named jobs, the renders, are listed), and `src/heavymarker.go` keeps `heavy-running.json` in the data folder: written atomically while renders run (with the writer's pid and the names), removed when the last ends and at a normal quit. At the next start it is read and deleted at once; a dead or unknown writer is a crash, shown once as `AppService.CrashNotice` (closed with `DismissCrashNotice`, `CrashNotice.svelte`, inside the CS2 data dialog when that is up). A marker of a live Spectra process is another instance and is left alone. The headless modes never write, delete or show it |
| Shared metric SQL fragments | `internal/store/{clutch,kill,damage,player,rollup}_sql.go` + the `schemaFragments` table in `schema.go` — THE one copy of each shared piece of builtin SQL (the clutch CTE, the counted-kill CTE, the counted-damage pair, the player_stats column preamble, the per-match rollup open and close; the counted-kill fold's EK (counted kill), EKR (per-round kill count), AK (counted assist) and ROUND (round-grain kill) CTEs; the round-grain counted-damage pair). A seed expr holds the `{{…}}` placeholder; applySchema splices the text in, so the stored expr is the complete formula. Never re-type a copy in schema.sql |
| Stored-value cell presentation | `frontend/src/lib/metricstate.js` `metricPresentation` (value, dash or state) — THE one mapping from a read to what a cell shows, used by the profile `cell` and the match `matchPres`; drawn by `components/MetricCell.svelte` as the stored number or a dot (blue pending, yellow no-data, red failed — the `chip` kind it returns is the red one only; a metric's state word is worn by the Builder's `StatusChip`, quantified with `metricProgressFrac`/`metricProgressStage`) |
| Load that must not apply late | `frontend/src/lib/current.js` `whileCurrent` — the effect body for a load that depends on its inputs; `isCurrent()` gates the result. Never re-add a `let live = true` flag inline |
| Source editor | `frontend/src/lib/components/SourceEditor.svelte` (the one source box: Monaco, or a textarea fallback when it cannot load) over `frontend/src/lib/editor/monaco.js` (the lazy loader, the Go-template language, the completion adapter). Completion lists are pure: `editor/sqlCompletions.js`, `editor/templateCompletions.js`, `editor/helperCatalog.js` (the component helpers, checked against the frame by `componentHelperCatalog.test.js`), with their data in `editor/completionSources.js`. |
| Builtin helper names | `frontend/src/lib/helperdefs.js` holds the helper definitions (the canonical function of each name, re-using fmt.js, rounds.js, teams.js, econ.js, nav.js); `builtinhelpers.js` is the surface (`spectra/helpers`) that re-exports them with the shared components. A built-in or a user component imports the names it needs from `spectra/helpers` and nothing else |
| Listbox keyboard navigation | `frontend/src/lib/listnav.js` — THE arrow, wrap-around and Enter handling of an option list (`stepActive`, `onListKey`) and its scroll-into-view (`scrollActive`). Pickers and suggestion lists use it; never re-write the arrow handling inline |
| Metric progress and reload wiring | `frontend/src/lib/metricslive.svelte.js` `liveMetrics()` — THE one place a panel subscribes to the metric-progress feed and the metric-done event (the listeners are registered in `lib/services.js`; the Go emitter is `metricprogress.go`, fed by the read gate — see **Nothing computes ahead**); components reach it through the `spectra` prop or the BUILTIN_HELPERS entry. Never re-add the subscribe pair inline |
| Progress presentation | `PRODUCT.md` `### Defaults` — THE statement (Progress presentation); never restate it in this file |
| Loading / pre-fetch preference ladder | `PRODUCT.md` `### Defaults` — THE statement; route loading/prefetch preference questions there, never restate the ladder in this file |
| Library-wide index coverage | `internal/store/schema.sql` — the one baseline index block; new library-wide (`steam_id`/`kind`-leading, pending-job) indexes go in the Tier-1 block with their rationale comment, never beside their table alone |
| Bot exclusion (Go) | `store.HumanOnly` / `store.HumanOnlyBySteamID` (`internal/store/queries.go`, beside `playersJoin`) — THE roster/aggregate/selection filter; `playersJoin` itself is NOT a bot filter. Builtin metric SQL uses the same predicate as its one SQL fragment (Builtin conventions, rule 2); user metric SQL is not filtered |
| Bot exclusion (frontend twin) | `frontend/src/lib/players.js` — `isHuman` / `listedPlayers` (+ `isBotId` backstop for flagless rows: synthetic 0xFF ids are 20 digits, real SteamID64s 17) |
| Replay bot presence | `lib/replay/playercard.js` `presentAt` — the ONE card-presence rule; the sole place a bot may list (while covering a disconnected same-side human) |
| Bot identity | `extract.isBotKey` + `players.is_bot` — never the "Bot " name prefix |
| Analysis-rule derived values | every rules-derived value is STORED at analyze time by `internal/analytics` ComputeContextProgress — trade kills and trade opportunities (the `trade_opps` definition's `lua_trade_opps_counts` / `lua_trade_opps_tags` / `lua_trade_opps_forced` outputs), kill tags, round and side eco classes (`round_classifications` + `round_side_classes`), `player_round_stats`, `utility_events`, `utility_flash_blinds` (the one flash → blind pairing, `analytics.FlashPairs`), `grenade_links`, `event_zones` (written by the ZoneLinks derivation in ComputeContextProgress, stamped in `match_derivation_stamps`; a zone-set write deletes the map's ZoneLinks stamps so the recompute batch re-links them, and no read writes a linkage) — read-time thresholding of rule outputs is forbidden (owner, 2026-11-12). Editing a rule value moves the published analysis fingerprints and bumps only the metrics whose `touched` holds one of the changed derivation's tables, plus their `metric_deps` dependents (`publishFingerprintsTx` → `tablesProducedBy` → `bumpRuleAffectedMetrics`); a CODE change to a derivation's inputs moves its fingerprint the same way (its `Version` bump is what the golden output pin reads), which sends the matches behind it to `RecomputeAll` and leaves the analysis-touching metrics behind for their next read |
| Stored metric values | value reads `store.GetMetricValuesForMatch`/`GetMetricValuesForPlayer`/`GetMetricValuesForRound` (the three bound grains: match, career player, round) — THE reads (fresh rows only: a saved, unmodified definition reads stored; a dirty or unsaved draft has no rows — Preview refuses it until it is saved, `metricservice.go` `PreviewMetric`) + behind predicate `store.MetricCoverage` — ONE spelling (the fresh-row read and `GetMetricComputeState` run `metricValueFreshCond` verbatim; the read gate's `UnitFresh` and `LoadUnitCoverage`'s per-unit probes spell the same two axes — metric version and the match's derivation stamps against the published fingerprints) + state vocabulary `frontend/src/lib/metricstate.js` `metricPresentation` + `GetMetricComputeState` — the five Go words (failed, fresh, no-data, behind, disabled), with `processing` supplied by the progress feed, never by Go; stamps internal-only, no version ever reaches a render + save graph `store.SaveMetricWithDeps` — deps re-derived wholesale from the current expr, cycle rejection, rename splice, delete-blocked-while-referenced, cascade version bump. Definitions live in the `metrics` table (one baseline in `schema.sql`; `expr` is the macro form the editor shows and `run_expr` the expanded raw SQL that runs (`store.ExpandMetricMacros`, written by the save gate); result storage is by bound scope (`internal/store/metric_scope.go`); touched tables are derived at save — see **Metric pipeline** in the conventions) |
| Metric sequence (every metric list) | `frontend/src/lib/metricorder.js` — THE default sequence: `resolveOrder` over the scope's fixed entries (`@Name`, `@Team`, `@Score`) and the catalog's metric names, by `DEFAULT_RANKS` and `FIXED_RANKS`. `inSequence` (metric-only) and `composedSequence` (merged) are its views, `DEFAULT_CARDS.profile` is the shipped career card set, and `rawItems`/`isRawId` derive the recorded-value offers. There is no user-chosen order, pinning, hiding or economy placement (ruling 33): every list composes through this module, and a view shows what its component shows |
| Metric save gate | `internal/metrics` `CheckRawSave` (over `GateSQL`; `metricservice.go` forwards to it) — THE one validation (one read-only statement, no `CREATE VIEW`, every table on the metric-readable allowlist, touched tables derived), shared by the Builder's live check (`ValidateExpr`), save and preview; no call site re-validates |
| Round-grain statistics | Round-grain statistics are metrics keyed by round (owner ruling 2026-11-18) — a round's statistic is read through the `:round` bind, never a bespoke fetch. Round records are displayed as records; a side with no player rows in a round shows a dash, never a guessed 0 |

- **Domain rules live in one place:** the defuse-map rule (`mappack.IsMapName`,
  `^de_[a-z0-9_]+$`) is the one gate on map names; side-parity arithmetic in
  `internal/rules` (the Go rule; pinned by `internal/rules/testdata/sideparity.json`; the `team_sides` Analytic Definition carries a Lua port of the same arithmetic, dual-run against the Go writer; Replay has no twin: it reads the stored `teams` rows); the trade window in the analytics pass
  (`analytics.ComputeContextProgress` fences the `trade_opps` definition's publication); the eco
  buy class in `analytics.buyClass` via `Classify` (stored per round in
  `round_classifications` and per side in `round_side_classes`; the
  retired read-time fill `EconomyRows` survives only as the oracle in
  `internal/analytics/eco_equivalence_test.go`);
  the combat damage conversions were the `match_dmg_no_kill` /
  `match_kill_conversion` builtin seeds (raw SQL after the SQL port; owner,
  2026-11-17; both retired 2026-12-14 as no longer surfaced on any
  live surface — the conversion rule itself stays in the
  `DamageCredit` derivation, whose rows other metrics still read);
  counted
  rounds — the ONLY rounds: the extractor discards knife/warmup/pregame
  rounds at ingest (`extract.agg.roundStart`, one `pregame` gate in
  `extract/handlers.go` that covers pre- and post-match rounds), so every stored
  round is counted and `analytics.CountedRounds` is a documented identity
  over that set (its cross-reference home; the SQL twin
  `warmup = 0 AND pregame = 0` died with the columns; the frontend twin
  `lib/rounds.js isCounted` survived Phase 3 the same way — an identity
  over stored rows that stays THE canonical `number >= 1` guard for a
  pre-reprocess match's legacy negative rows, never re-spelled at a call
  site);
  utility-weapon set in `models.IsUtilityWeapon`; win
  predicate `models.WinFor`; config building `analytics.ConfigFrom`.
  Never re-express a rule in a second layer — add a comment cross-referencing
  the canonical implementation instead.
- **Bot exclusion lives in one place:** `store.HumanOnly` /
  `store.HumanOnlyBySteamID` (Go) and `frontend/src/lib/players.js`
  (`isHuman`/`listedPlayers`, frontend twin) are THE filter for app
  reads; builtin metric SQL carries the same predicate as its one fragment.
  User metric SQL is not filtered (accepted footgun). Every
  roster/aggregate/selection read routes through it. Event-shaped reads
  (round MVP/first-blood rows, kill-feed attacker/victim cells, chat,
  kill tags) deliberately keep bot names — they record what happened
  (stance: PRODUCT.md **Event surfaces record what happened**).
  The ONE exception is the replay view: `lib/replay/playercard.js`
  `presentAt` lists a bot only while it is covering a disconnected
  same-side human (see the CS2.md bot-substitution entry).
- **The CS2 data dialog** (`MapPackPrompt.svelte`, one instance in App; opened from Settings' CS2 card through `openCS2Setup`, `cs2setup.svelte.js`). It is a required screen at launch (stance: PRODUCT.md
  `### Defaults`): `MapPackPrompt.maybePrompt` opens whenever any kind is
  missing — Map data (map packs AND `Shapes` from `MapPackStatus`: at least
  one map is complete, pack plus render geometry), `icons.extracted`,
  `sounds.extracted`, Weapon data (the CS2 weapon stats the analysis reads
  — `kinds.weapons`, `assetgate.go`'s `Weapons`) — OR an extracted map pack is stale
  (`MapPackStatus.stalePacks`, the pack state the content notices read;
  `stalePacks` in `packstate.go` keeps the packs a read refreshes) —
  OR the last extraction's database update was never applied
  (`assetgate.go`'s `Applied`, `store.MarkExtractionPending`; both fold
  into `MapPackStatus.complete`) —
  every launch, and it cannot be dismissed (no
  "Not now", no Escape, no backdrop). It stays open until reading ends
  with all kinds present, no pack stale, and the extraction applied.
  Opened from Settings it can be closed (close button, Escape, backdrop)
  and keeps its result on screen until closed. A read that runs locks it
  however it was opened (the lock follows the Go run state, so a reloaded
  window opens locked while a read runs); it unlocks when the read ends,
  success or failure;
  App's `setupActive` binding hides the work pill
  meanwhile. No suppression pref exists (`mappack_prompt_state` is
  retired, pinned gone by `TestRetiredPromptSuppressionPrefGone`). **Asset extractors serialize:** `internal/mappack.extractMu`
  is locked at the entry of every public extractor — `ExtractMapPacksAndGeometry`,
  `ExtractIcons`, `ExtractSounds` and `ExtractWeaponData`
  — never add an unlocked extractor (pinned by `TestConcurrentExtractions`).
- **CS2 read run rules (2026-12-27, owner's rule: nothing may race an extraction).** `MapPackService.extractAll` starts a run with `beginRun`, which checks and sets the run under `runMu`; a second read, or a read while a video export window is open (`exportWindowHost.Busy`), returns at once with `ExtractAllOutcome.Error` and touches neither the run, the hold nor the dialog. The run's defer is armed straight after the run is set. Inside: `SetHold` (the import queue holds), then `beginWait("imports")` while `WaitIdle` waits for imports already running (the snapshot's `waiting` names it, and `workStarted` is 0 until the wait ends, so the dialog's time left never counts the wait), then `endWait`. **Lock order for the swap:** `runCS2Extraction` takes the compute lock (`MapPackService.swap`, the same `computeLock` analysis shares) around promote, the geometry hash republish and `applyExtraction` only (`lockSwap`, released on every path). The extraction holds no work token there and nothing under the lock takes one, so the order is the documented one (token before compute lock) and no cycle exists with a queued import: imports are held out of the queue, and an import already running holds its token before the compute lock and releases it on its own, which the swap waits for. A geometry reader that stats `.render` and `.doors` separately does NOT take the compute lock, so a reader can still see the two files from different runs during the rename: the lock serializes analysis passes against the swap, not file readers. **Floor learning** (`floorlearn` `Busy`, wired in main.go) yields to imports and to a running read (`cs2ReadRunning`). A scan already running may still read its floor file: its one read happens after the yield check, so a run that starts in between is not waited for; this is described, not closed. **Video export** reads the map pack, icons and sounds through `/api/mappack`, `/api/icons` and `/api/sounds` in the export window, so an export cannot start while a read runs (`exportWindowHost.readBusy`) and a read is refused while an export window is open. Both starts announce first and check second: the read claims the run (`beginRun`) and then checks `exportBusy`; the export registers its window (`exportWindowHost.Open`) and then checks `readBusy`. Under mutexes at least one of two simultaneous starts sees the other and refuses (pinned by `TestReadAndExportNeverOverlapUnderSimultaneousStarts`). The stale probe of the recompute batch (`submitBehindBatch`, `encbuild.Stale`, which reads the map's render and door files through the geometry cache) takes `computeLock` per match, without a token. Floor learning keys each scan by the floor hash read at the start of its pass; the floor file is read later, so the stored content can be newer than its key, never older, and the next pass sees a different hash and rescans. While a read runs the dialog hides its map choice, folder, retry and extract controls so the list has the room (`MapPackPrompt`, `{#if !locked}`); the list is `AssetRunList`: one line per map with the step while it runs, the overall bar full width at the top, and a finished row shows no progress pill. The refusal texts are full sentences (`errRunBusy`, `errExportBusy`, `errExportReadRunning`) and reach the dialog's error line alone. Pinned by `TestSecondExtractionIsRefusedWhileARunGoes`, `TestImportWaitIsNamedAndNotCountedInTheClock`, `TestReadRefusedWhileAVideoExportRuns`, `TestExportWindowBusyWhileAWindowIsOpen`, `TestSwapLockIsTakenAndReleasedOnce`.
- **The radar tiles are the last part of a map job.** A map job (one token, `mappack.ExtractMapPacksAndGeometry`) makes the pack (the record, the loading slide and logo; no picture is written), the render geometry and floors, then the tiles (`extractMapTiles`, `tileinput.go`): every section of the map made at the chosen detail into the staged pack's `tiles/<section>/`, `index.json` written last per section. The default detail `radar` copies the game's radar image (`tileradar.go`, `radartiles.WriteRadarSet`): the texture is decoded from `pak01_dir.vpk`, upscaled by the smallest power of two that makes it fhd-fine over the 1024 px frame, block by block, and its index says `"source": "radar"`. A radar job takes a budget job of kind `KindMapRead` (no placeholder until measured), has no planning step and is not asked about memory. A section whose texture is missing gets an empty set (its reason is logged); the default section's texture missing is the map's `tiles.unavailable`. A drawn set's index has no `source`. A tile failure never fails the pack: the folder is removed, `tiles.unavailable` records the reason, and `TilesComplete` (the shared `library.MapComplete` predicate that the start-up and import gates use) reads that mark as complete. A cancel leaves no mark. The frontend's `invalidateTiles()` drops its cached tiles when an extraction ends. The job's part weights (`mapPart*` in `extract.go`) set the progress of the parts.
- **The map tiles: the radar always, the high-res render on request.** The CS2 read (`ExtractAll`, the CLI `-extract`) draws no picture: every map gets the game's radar image as tiles (`tileradar.go`, `radartiles.WriteRadarSet`, index `"source": "radar"`) under an ordinary work token, as the last part of its map job (`extractMapTiles`, `tileinput.go`). The read never touches the render root. A radar section whose texture is missing gets an empty set; a tile failure never fails the pack (`tiles.unavailable`). `TilesComplete` and `library.MapComplete` look at the radar tiles only.
- **The high-res render** (`mappack.RenderTiles`, `redraw.go`; `MapPackService.RenderMaps`, `maprender.go`) draws a map from its geometry at one resolution, `sd` (1.40*1920/720 = 3.73), `hd` (2.10), `fhd` (1.40), `qhd` (1.05) or `uhd4k` (0.70) game units per px (`tileDetails`, `tileinput.go`).
  A render is only offered where it is strictly finer than the map's game radar image: the radar set's `index.json` carries `sourceUpp` (the radar image's own detail, map scale * 1024 / its width, `radartiles.WriteRadarSet`), the map's detail is the finest section (`mappack.RadarSourceUpp`), and `mappack.RenderAllowed` is the one rule. `renderRefusal` (`maprender.go`) is the one check of `RenderMaps` and `spectra -render`; `ExtractedMaps` hands `sourceUpp` to the page, which refuses the same. A missing `sourceUpp` (a read from before the field) is allowed. It is a run like a read (`beginRunKind`, `holdImports`), and draws through `runMapRenders` (`maprender.go`, which sets `tuneExtractionGC`), the same function `spectra -render` runs, refused while a read or a video export runs, and the run's rows are the named maps only. Each map takes a budget job (`budget.Acquire`, kind `budget.KindMapDrawing`, named for the map), held through its planning and drawing; the allowance admits the next map beside it while free memory covers both placeholders (see the concurrency row). The render root is `data.MapRendersDir()` (`map-renders/`): one `<map>/` folder per map with `<section>/index.json` and `<section>/<level>/<x>_<y>.webp`, the same layout as a pack's `tiles/`. A render is drawn into `<map>.new` and swapped in whole (`swapRender`; the replaced one waits as `<map>.old`); a failure or a cancel keeps the old render, and `RecoverRenderRoot` finishes or undoes a crashed swap at start-up. Spectra never detects an outdated render: the user re-reads and re-renders.
- **Which picture the app shows** is one function, `serveMapTile` through `mapTileIsRender` (`main.go`, `maprender.go`): the setting `high_res_radar` (`MapPackService.HighResRadar`, `prefsHighResRadarKey`, unset is on) and a render folder present for the map give the render root; otherwise the map's pack. The request decides for the whole request, so one tile is never mixed from both. The URLs do not change. `RenderUpp` reads a render's resolution (`ExtractedMaps` lists it per map, `TileDetailNote` names a render finer than the export). The resolution of the next render is `map_tile_detail` (`prefsMapTileDetailKey`, `MapPackService.TileDetail`/`SetTileDetail`): sd, hd, fhd, qhd or uhd4k; unset, unknown and the old `radar` read as fhd. Changing either setting deletes nothing and starts no work.
- **The page's radar reader** (`frontend/src/lib/components/radartiles.js`, used by the replay, the heatmaps, the zones and the zone set editor through `radarsurface.js`). A floor's level is assembled once, off screen, from its 512 px tiles into one canvas cropped to the used tiles plus a 4 px transparent border; each view draws it with ONE `drawImage` at the exact fractional place of its camera, so nothing is rounded per tile (the map and the entities share one camera). A level shows only when complete; until then the best complete level is drawn, and an export frame draws only the level it waited for (`exactTilesReady`; a failed level makes it draw the next coarser one, reported). The level per view has a hysteresis band (`HYSTERESIS`, 0.08 log2, about 5.6 % zoom) so a wobble never flips it. Assembled canvases and direct tiles are an LRU capped by bytes (`DEFAULT_CACHE_BYTES`, 512 MB; pinned ones are never evicted, a freed canvas has width 0); the two coarsest levels are kept, the coarsest first, the finer neighbour of a drawn level in idle time. A tile load that does not answer in 20 s counts as failed; an invalidated set stops its assembly. **Direct levels:** a level that cannot be merged is drawn tile by tile instead: when its crop exceeds the cache cap by itself, when a canvas of its size does not read back an opaque pixel at its far corner (`canvasUsable`: probed once per size on a separate canvas, so the drawing canvas is never read back; the answer is kept for the page), or when making or drawing its canvas throws. The decision is per set and level, with one `console.warn`. A direct level keeps only its visible tiles (same queue, retries and invalidation), each an LRU record in the same byte cap, drawn at exact fractional places with 1 px strips of the right and bottom edge over the neighbour (no seams); the coarser merged level is drawn under them while they load; a tile that failed for good keeps the coarser level there; an export waits for the visible tiles and that coarser level. The dev flag `exp=tiledirect` (with `probe=1`) forces the finest levels direct, for a look at the direct path. Node tests: `src/lib/radartiles.test.js`.
- **Weights and memory.** A read's radar tiles weigh `radarTileWeight` (40 units of the map's part). A render's weight is its planning (`tilePlanWeight`, 45 s whatever the resolution) plus its drawing (`TileWeights`: 68 s at uhd4k, scaled by (0.70/upp)^2). `LowMemoryWarning` (`MemoryShort`) asks about a render only: a read never asks. It uses the same allowance as the start rule.
- **Developer render** (dev builds only, `!production`). `spectra -render de_dust2,de_nuke -detail fhd` (`runRender`, `cli_extract.go`) runs the same `runMapRenders(ctx, ...)` (so the same GC setting and render root) for maps the read has already made; Ctrl-C cancels it (`mappack.WithContext`), keeping the finished maps; with no `-cs2` it uses the folder saved in Settings, else auto-detect. It refuses an unknown map or resolution before anything is drawn. `-detail` without `-render` is refused (`parseCLIArgs`, `cli_flags.go`).
- **A read and a render set GC percent 20** (`tuneExtractionGC`, `src/extractgc.go`): the default heap grows to about twice what is alive. It restores the previous value on every path and keeps a lower user GOGC.
- **Library queue lifecycle:** `Enqueue` merges a path with a non-terminal
  job into that job (`store.FindPendingJobByPath`), `Reprocess`
  coalesces per match (`FindPendingJobByMatch`) and flips the match row
  to queued with its prior state remembered for the dequeue; a cancel
  never strands a row (queued reprocess → prior state, running →
  failed/openable); `store.Open` repairs matches stuck queued/parsing
  with no live job. Jobs stay on `spectra:job-progress` (100 ms
  throttle) — never a second job event or progress widget. `ListJobs`
  returns the **200 most recent** jobs (display cap only; the `jobs`
  table is never pruned — pruning is Tier 2).
- **Versioning: build the machinery, freeze every VALUE until release —
  no versioned migrations, no versioned contracts, no legacy-data
  fallbacks** (the engineering application of PRODUCT.md **Breaking
  changes** — at-will before the first release). Versioning MACHINERY is
  acceptable and even encouraged where it earns its keep (owner,
  2026-12-14): version constants, staleness detection and fingerprint
  stamps — `mappack.ExtractorVersion`, the sidecar stream versions,
  derivation fingerprints, `floorlearn.ScanKey`, the rule versions — all
  stay. What is frozen is every VALUE: until the first release no
  contract version is ever BUMPED — zero exceptions, and no agent bumps
  one on its own initiative (owner, 2026-12-14). The freeze covers
  format/contract version VALUES; a derivation's `Version` field is
  invalidation machinery, not a contract format — it moves when the
  derivation's output changes, as the golden output pin mandates (owner,
  2026-12-14). Every contract version sits at
  its baseline and stays there, because there is no installed base to
  protect: developer data is disposable, stale reads are cleared by wipe
  + re-import, never by a version move. After 1.0, bump versions as the
  changes warrant — that is when the machinery starts earning its keep.
  **What is forbidden before release is INCREMENTING a version, not having
  a version field** (owner, 2026-12-28).
  Every lasting format carries a version (owner, 2026-12-28): a file or
  database that outlives a run or leaves the machine has a version key at
  its baseline 1, and its reader checks it. A missing version reads as 1,
  so no local data is wiped for it; any other number is refused with a
  plain sentence, never misread and never deleted. The versioned formats:
  the library (`PRAGMA user_version`, `store.LibraryVersion`), the plugin
  manifest (`formatVersion`, `plugin.ManifestFormatVersion`), a component's
  `apiVersion` (`plugin.ComponentAPIVersion`, mirrored in
  `componentruntime/readapi.js`), the replay sidecar (`formatVersion` in
  meta.json, `sidecar.FormatVersion`) and the tile index (`version`,
  `radartiles.IndexVersion`). Until 1.0 there are no
  migrations, no "reprocess on version mismatch" branches and no
  version-history comments. Every contract (the
  DB schema, the sidecar streams, map-pack meta) is
  described ONCE as THE current layout: the schema is one baseline
  `internal/store/schema.sql` applied on every Open — there is no
  `schema_version` table (the version is SQLite's `user_version`) and no
  upgrade path, so stale local data (a dev DB, an old sidecar) is deleted
  and re-imported, never upgraded in place. Schema-reach problems — a new column (or table
  shape) that cannot reach an existing DB, since the baseline only
  CREATEs — are resolved pre-migration by wipe + re-import
  (`make deep-clean CONFIRM=1`): ALWAYS the answer pre-migration (owner,
  2026-11-12) — never add ensure-column/ALTER paths, and never contort
  the schema to dodge a re-import. Structural corruption guards (mask-legality,
  truncation, monotonicity, frame-count consistency) are NOT version
  machinery — they stay. Versioned migrations and format ladders remain
  a deliberate first-release decision. Data missing a
  required input (exact per-round sides, player final side, stored
  positions) yields unknown/skipped rows — never a guessed
  parity/recovery fallback. Do not reintroduce `RecoverSides`, a
  side-parity guess, or a backfill.
  Owner's reading (2026-12-14) on breaking changes after 1.0: a breaking
  contract change is allowed in any release insofar as that release is
  properly semver'd — a major release necessarily implies a breaking
  change (PRODUCT.md **Breaking changes**: at-will before the first
  release, major versions only after); the pre-release freeze above
  stands unchanged.
- **State placement — the forward test:** if it should survive a
  restart, is or should be a link, or is shareable ⇒ the route query
  (`lib/router.js` `buildHash`/`parseHash`); if it is view-local working
  state for the current process ⇒ the registry `lib/viewstate.svelte.js`
  (`seed`/`remember`); if it is transient (dialog/modal/popover/busy/
  error/loading/toast) ⇒ neither — it never restores. The URL always
  wins: the registry fills only what the route/query leaves at its
  default, never touches URL-owned state (Match's tab, Replay's entry
  tick) and adds no query param of its own. Match-scoped state goes
  through `matchKey(view, id)`. Scroll position per view is
  registry-owned: `captureScroll` records the outgoing view's `.content`
  scrollTop at navigation time (while that view is still rendered),
  `scrollTopFor` returns the incoming view's stored top (0 the first
  time), and `arbitrate` (pure `(prev, route) → next`, pinned in
  `viewstate.test.js`) decides keep (same view — never re-scrolls) vs
  restore (a different view's stored top).
- **Frontend helpers:** errors `errText` → `lib/services.js`; Steam
  profiles/nav actions → `lib/nav.js` (incl. `replayHash`, the one entry
  point into Replay from a link); formatting → `lib/fmt.js`
  (incl. `chatClock`, the one chat time formatter); CSV and
  downloads → `lib/csv.js` / `lib/download.js` (native save dialogs via
  `lib/save.js`); durable navigation state → the route query
  (`lib/router.js` `buildHash` + `parseHash`) — the one-shot
  sessionStorage hand-offs were retired with the landmark
  consolidation; view-local, NON-navigation state → the process-scoped
  registry `lib/viewstate.svelte.js` (`seed`/`remember`) — the ONE
  sanctioned exception to the module-scoped-view-state rule; WHERE that
  state goes (route query vs registry vs transient) is the **State
  placement** bullet above. Process
  lifetime only (never web storage, never restart durability —
  `webstorage.test.js` scans `src/` and fails on a new reference), and
  tests call the registry's `resetViewState()` hook (required in
  jsdom driver setup — the module instance persists across a suite's
  mounts); metric/definition tooltip
  strings → `lib/definitions.js` (the tooltip source for the
  Combat/Economy/EconCurve definition constants); event landmark categories/normalization →
  `lib/replay/landmarks.js` (the ONE categorization — the renderer's world
  layers consume its pre-bucketed rows); match-static WORLD dataset →
  `lib/replay/world.js` (the once-per-match draw fetch with its side
  channels, the world normalization and the renderer/sfx pushes); radar
  layer assignment → `lib/replay/layers.js` (the band convention);
  elevation marks → `lib/replay/elevation.js` (the above/below rule over
  the learned floors the analysis stream's `floors` block carries — the
  same bytes `GET /api/elevation/<map>` serves: levels split
  at 54u, 18u step height, 24u touch box, nearest column; no hand-drawn
  boxes, no per-map numbers; the renderer's `flightSplits` owns
  floor-crossing flight splits).
- **CSS:** one unique prefix per component (`mp-` MatchPicker, `pk-`
  MapPackPrompt, `pp-` PlayerPicker, …); concept classes have one spelling
  in `style.css` — `.chip.badge-inferred`, `.def`,
  `.field-label`, `.note-amber`, `.chip.ok/.bad/.busy/.idle`, `.toolbar`,
  `.view <name>-view`, `--fs-section`. Do not add a prefixed synonym for
  an existing concept.
- **Chips are lowercase** (owner, 2026-12-08; exceptions ratified 2026-12-09): the base `.chip` rule in `style.css` lowercases every chip's text. The ratified exceptions are: **T and CT stay capitalized** on chips (drawn only by `components/SideChip.svelte`, so the economy, rounds, profile and picker views match), and **player names and team names** on chips, which match their source. Every other chip is always lowercase, including kill-flag codes, W/L, round labels and SQL types. A chip keeps its case only through `keep-case` (or `keepCase` on `<Chip>`) for those exceptions, and each use is listed with its reason in `frontend/src/lib/chipcase.test.js`.
  Write chip-only catalog strings in lowercase; the test fails a capitalized one in a chip's text position.
- **Single-panel views have no panel header** (owner, 2026-12-13): subtabs are mutually exclusive views, so each subtab is its own view. A view (or a subtab's view) that shows ONE panel has no panel header — the tab or subtab label names it. Drop the panel's `<h2>`/`<h3>` and its now-dead strings; keep the view's own header (`view-header`) and the panel content. A subtab that holds several panels or tables gives each one a header: when a view has multiple tables/panels, each gets a header, even where a sibling is a card pile.
- **Parity across Match, Profile and Map** (owner, 2026-12-30): a measure shown on one of Match, Profile or Map gets its equivalent on the other two, with the same name, unit and definition and in the form that view uses (a per-player table on Match, a card pile on Profile and Map). It is a preference, not a rule: leave it out where no honest equivalent exists, as share of team talk has none on a map (no single player or team to take a share of). The Communication tabs (`match_comm_*`, `career_comm_*`, `map_comm_*`) are the worked case.
- **Design language — color vs pattern:** the side pair is "CT blue"
  (`--ct`) / T-orange (`--t`). In the Match view, player and team names
  ALWAYS take the team colour (`--team-a` / `--team-b`, fixed for the whole
  match, via `teams.playerTeamClass` / `teamClass`): never the side, even
  after a halftime swap. The side colour marks the side itself (side chips,
  side columns, bars, round-winner markers). COLOR = the side at that moment
  (`--ct` / `--t`, swaps at side switches; canvas via `renderer.js`
  `sideFromFlags`);
  PATTERN = team identity wherever the medium carries one (solid vs
  dashed series lines, solid vs striped bars/swatches, position like the
  round-strip arrow); no pattern possible → the team's own colour
  (`--team-a` / `--team-b`, A/B by the side it finished on, via `teams.teamClass` /
  `playerTeamClass`, R5); never pattern TEXT (no underline/strikethrough
  differentiation); never hard-code the side hexes: canvas side colour
  goes through `renderer.js` `teamColor()` → `sideTone()` → `stageTones()`
  over the `--stage-ct`/`--stage-t` chart tokens (with the `STAGE_FALLBACK`
  table), and a side the renderer cannot resolve takes `OTHER_COLOR` there;
  elsewhere an unresolvable side stays `''`/neutral, never a guessed color. A ROUND BUTTON (the replay/match
  ribbon, the Economy strip, the Utility ribbons) is cut corner to corner:
  the upper-left half is the winning TEAM, the lower-right half the SIDE it
  played (`teams.roundCutClasses`, the `.rcut` class in `style.css`); both
  halves are tints, and the colourblind stripe marks team-b on the upper-left
  half only. The dashed vocabulary is scoped:
  solid/dashed = team identity IN SERIES LINES; existing border dashes
  (provenance chips, halftime separator, unknown buy-class) keep their
  meanings.
- **Desktop app, not a web app** (owner, 2026-11-14): Spectra runs on web
  technology (Wails + WebKitGTK) but is a desktop application — user-facing
  copy never describes it with browser chrome (address bars, copied links,
  bookmarks) or as a website. External links (e.g. Steam profiles) open in
  the system browser and may be described as such.
- **User-facing text speaks the user's domain — never implementation
  language** (owner, 2026-11-14): **user-facing** = anything the UI or an
  export renders — labels, titles, tooltips, aria-labels, empty states,
  chips, placeholder/help copy, glossary/definitions prose, seed-doc
  tooltips (metric `doc`), exported report/template prose, and Go error
  strings surfaced through `errText`. **May name:** the user's domain
  (matches, players, rounds, stats, metrics, built-ins,
  processing/behind states) and product vocabulary. **Must NOT name:**
  implementation artifacts — programming languages (Go/golang), database
  tables/columns in prose (expressions exempt), code-level nouns (seeds,
  bindings, stubs, sweeps, commits, worktrees), developer shorthand.
  **Exempt power surfaces:** metric expression text / `Formula:` content,
  the expression editor, the SQL console, test names/comments,
  AGENTS/doc.go/code comments. Mechanical pin:
  `frontend/src/lib/strings-audit.test.js` (denylist + table terms +
  catalog hygiene), catalog home in the canonical table above. Adopted
  2026-11-14 together with its sweep — statement and migration ship as
  one change (see "Adopting principles (meta)" above), so the pre-existing
  copy was reworded in the same wave this rule landed.
- **User-facing text is tiered by length** (owner, 2026-11-15): **tier 1 —
  common locations** (labels, buttons, chips, titles, empty states, status
  copy) ≤ **70 characters**; **tier 2 — hints** (tooltips, footnotes,
  in-place explanatory notes) ≤ **200 characters**; **tier 3 — anything
  longer** must be a help affordance linking to the user guide. Classification
  is mechanical and default-tight: **unclassified copy is tier 1** — a catalog
  key becomes tier 2 only by being referenced from a `title=` attribute in the
  markup or by an explicit `HINT_KEYS` entry (the pin's declaration, each entry
  carrying its `why`); wholesale tier 2 by medium: glossary (`definitions.js`)
  values, seed `doc` tooltips (measured whole, `Formula:` segment included —
  what the user hovers is what counts) and Go error strings surfaced through
  `errText` (measured as their format string). Counts are of the static string:
  templates keep their `{arg}` placeholders. **Exempt:** guide prose in
  `lib/docs/` (the tier-3 destination — never length-capped), exported report
  templates (documents, not chrome), class-4 power surfaces, test files.
  Shortening never lies or misleads — drop redundancy, keep the truth; detail
  that no longer fits belongs in the guide, never dropped silently. Mechanical
  pin: the length test in `frontend/src/lib/strings-audit.test.js`. Adopted
  2026-11-15 together with its sweep — statement, sweep and pin ship as one
  change (see "Adopting principles (meta)" above).
- **Input hints are verb-like** (owner, 2026-11-15): scope = `placeholder=`
  attributes in markup — an input hint. An `aria-label`, a `title` tooltip and
  a select option are other media (labels, tooltips, choices), never checked
  here. The rule: the first whitespace-separated word of the resolved hint text
  must be a member of the pin's closed `VERB_ALLOWLIST` (Search / Filter / Type
  / Enter / Select / Describe / Name / Document — every entry declared with its
  own `why`), and it fails closed: a first word nobody declared is a violation,
  never an implicit pass. Exempt classes live in ONE `HINT_*` block in the pin
  with their criteria (never scattered whitelisting): **power surfaces** — the
  SQL console's placeholders (via `POWER_SURFACES`) and the expression editor's
  `EXAMPLE` (an explicit `HINT_EXEMPT` entry, Builder being outside
  `POWER_SURFACES`); **endpoint markers** — `from`, `to`, `min`, `max`,
  `start`, `stop` (`HINT_NONVERB`), criterion: the placeholder IS the field's
  only visible per-field label (a mini-label, not a hint) — the full name lives
  in the aria-label/sr-only label. `HINT_PASSTHROUGH` holds an unresolvable
  expression; `HINT_SOURCES` holds a hint const that renders as a hint without
  sitting on a placeholder attribute (the owner's own `Search players...`).
  Every `HINT_*`/`HINT_SOURCES` entry must still match a live site and carry a
  non-empty `why`. Length tiers apply independently — a verb-like hint is
  still measured. Mechanical pin: Check E in
  `frontend/src/lib/strings-audit.test.js`. Adopted 2026-11-15 together with
  its sweep — statement, sweep and pin ship as one change (see "Adopting
  principles (meta)" above).
- **View aggregates (owner, 2026-11-28):** a view does not fold rows into
  a statistic. The permitted view operations are listed in PRODUCT.md
  ("Where a number may be computed", rule 2). The shared-statistics rule
  above decides where any other statistic lives.
- **Probing the install goes through `cs2find`** (`cmd/cs2find` +
  `internal/mappack/devtool.go`, `make cs2find ARGS='…'`): the ONE
  read-only search/decode CLI over `pak01_dir.vpk` and the canonical
  tables (`where · find · get · sound · overview · icon · table · hash ·
  events`). No more `zz_*` scratch harnesses or throwaway VPK probers —
  if a probe is needed, extend `RunDevTool` (it lives beside the
  unexported internals, so there is no export churn and never a second
  decoder). `table` only prints `soundTable`/`iconTable` (they stay THE
  mappings); `events`/`hash --resolve` are exploratory over the local
  install. cs2find output rules (PRODUCT.md **Valve IP never ships**):
  `-o` defaults to `<tmp>/cs2find/`, a
  working-tree target warns, and tests write only to `t.TempDir()`.
- **Tests:** characterization tests before behavior changes; frontend unit
  tests are `node --test 'src/**/*.test.js' scripts/deadscan.test.mjs`
  (run from `frontend/` — the same command `npm test` runs, minus the
  builtin-source generation),
  DOM tests are the jsdom
  harnesses in `frontend/test/` (jsdom is a declared devDependency — a
  plain `npm ci`/`npm install` in `frontend/` provides it; never install
  test deps `--no-save`, which makes `npm ci` prune them and break every
  parallel agent's DOM runs). Golden
  fixtures may only be regenerated deliberately, with the diff explained —
  a fixture diff without justification is a rejected change.

## CS2 domain knowledge

Anything about Counter-Strike 2 itself — demo/event semantics, game
mechanics, official rules, cvars, third-party tools — must be **looked
up, not guessed**. Do not speculate about CS2 domain facts from memory or
infer them from context.

- First check `CS2.md` (the domain-knowledge cache). If the answer is
  there, use it.
- If it isn't, search the web (official Valve docs, demoinfocs docs,
  community wikis), then **record the finding in `CS2.md`** using the
  format described there — question, distilled answer, source URL(s) and
  retrieval date — so future agents can skip the search.
- If web search is unavailable (e.g. the daily search quota is
  exhausted), fall back to the **`agent-browser` CLI** (installed at
  `/usr/bin/agent-browser`): `agent-browser read <url>` fetches
  agent-readable page text; `agent-browser skills get core` loads its
  workflow guide first. Source requirements are unchanged either way —
  a URL and retrieval date still go in the `CS2.md` entry.
- Keep entries short and sourced; re-verify and update stale entries
  rather than piling on contradicting ones.
- A new hardcoded CS2 number first gets a check: does the demo (entities,
  events, server settings) or the installed game files carry it? If so,
  read it from there. If neither does, add it to `CS2-CONSTANTS.md` with
  its copies, source and re-check step.
