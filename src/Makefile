# Windows: give the recipes a POSIX shell to run under — scripts/make/shell.mk
# finds Git for Windows' sh.exe (plus the coreutils the recipes call) or an
# sh.exe already on PATH, and defines PATH_SEP for the PATH line below. On
# Linux it only defines PATH_SEP (":") — no behaviour changes there.
include ../scripts/make/shell.mk
# WINE=1: the same targets for the Windows app, under Wine (Linux only).
include ../scripts/make/wine.mk

# The commands the lint, deadscan, cs2find and demosearch recipes run. WINE=1
# (scripts/make/wine.mk) swaps them for host-built tools or Wine runs.
LINT_CMD ?= go tool golangci-lint
APPLYCHECK_CMD ?= go run ./cmd/applycheck
DEADSCAN_CMD ?= go run ./cmd/deadscan
GO_RUN_CMD ?= go run
PROBE_PATH_PREFIX ?=
# NOWARN: runs a step and fails it when its output holds a warning (scripts/no-warnings.mjs,
# exceptions in scripts/no-warnings.exceptions.json). Every warning-checked recipe goes through it.
NOWARN ?= node ../scripts/no-warnings.mjs

APP := spectra
GOPATH_BIN := $(shell go env GOPATH)/bin
# Pin the CLI to the same version the app imports: go.mod is the single
# source of truth (Dependabot bumps it like any other dependency).
WAILS_VERSION := $(shell go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)

# The stock Taskfiles shell out to `wails3`, so the CLI must be on PATH.
# PATH_SEP is ':' on Linux and ';' on Windows (shell.mk) — a ':' would turn
# the Windows PATH into one invalid entry.
export PATH := $(GOPATH_BIN)$(PATH_SEP)$(PATH)

.PHONY: build run probe-run probe-export probe-matches dev build-assets test test-golden lint fmt vet deadscan linux-deps deps package artifact artifact-name cs2find demosearch clean deep-clean test-select test-auto test-auto-fast bindings

# deps ensures the developer toolchain the build needs: the pinned wails3
# CLI (auto-installed into GOPATH/bin) and Node.js 22+ (checked — install
# from https://nodejs.org if missing). On Linux it also warns when the
# GTK4/WebKitGTK 6.0 build libraries are absent — install those with
# `make linux-deps` (or build with `-tags gtk3` on older distros).
deps:
	@command -v wails3 >/dev/null 2>&1 && \
	  [ "$$(wails3 version 2>&1 | head -1 | tr -d 'v' | grep -oE '^[0-9]+\.[0-9]+\.[0-9]+')" = "$(WAILS_VERSION:v%=%)" ] || \
	  go install github.com/wailsapp/wails/v3/cmd/wails3@$(WAILS_VERSION)
	@major=$$(node -p 'process.versions.node.split(".")[0]' 2>/dev/null || echo 0); \
	if [ "$$major" -lt 22 ]; then \
	  echo "error: Node.js 22+ is required (found $$(node -v 2>/dev/null || echo 'nothing on PATH'))." >&2; \
	  echo "Install it from https://nodejs.org (or your package manager) and re-run 'make deps'." >&2; \
	  exit 1; \
	fi
	@if [ "$$(go env GOOS)" = "linux" ] && command -v pkg-config >/dev/null 2>&1 && ! pkg-config --exists webkitgtk-6.0; then \
	  echo "warning: WebKitGTK 6.0 dev libraries not found; run 'make linux-deps'," >&2; \
	  echo "         or build with '-tags gtk3' on distributions that ship WebKit2GTK 4.1." >&2; \
	fi

build: deps
	$(NOWARN) build -- wails3 build $(WAILS_BUILD_ARGS)

# The built binary's name: bin/spectra on Linux, bin/spectra.exe on Windows.
ifeq ($(OS),Windows_NT)
EXE_EXT := .exe
endif
DEV_CMD ?= wails3 dev
RUN_APP ?= ./bin/$(APP)$(EXE_EXT)

run: build $(WINE_DEP) $(WINE_RUN_DEP)
	@echo "spectra: $(INSTANCE): data dir $(APP_DATA)"
	$(APP_ENV) $(RUN_APP)$(WINE_STOP)

# probe-run — a NON-INTERACTIVE frame-probe session: launches the dev instance
# (same recipe as `run`, so it builds first) straight onto a replay with
# ?probe=1, autoplays it, and quits by itself SECS seconds after play start
# (the sink's 'exit' report; a backstop quits at SECS+20 from replay open).
# The report lands in <dev data dir>/probe/latest.json (and a timestamped copy).
#   make probe-run MATCH=<match id> [SECS=20] [EXP=noshadow,nofire] [NAV=1] [FULLSCREEN=1] [CLOSE_REOPEN=8,15] [SWITCH=1]
#                                            (find ids: make probe-matches; EXP = dev
#                                            experiment switches, frontend expflags.js;
#                                            NAV=1 starts on #/?probe=1 and navigates to
#                                            the replay 2 s after boot, the in-app path;
#                                            FULLSCREEN=1 starts the window fullscreen;
#                                            CLOSE_REOPEN=C,R closes the replay C s after
#                                            play start and reopens it R s after, marking
#                                            AudioContext state and engine presence;
#                                            SWITCH=1 runs a match-only top-level switch
#                                            sequence instead of a replay: starts on the
#                                            library, opens #/match/<id>, switches to the
#                                            library and back, one frame window per switch,
#                                            one report at the end; overrides NAV)
# Two facts for INTERACTIVE probe sessions (clicks via xdotool while the
# session runs): GDK_BACKEND=x11 is exported below because the stock
# launch is Wayland-native and invisible to xdotool; and the probe
# timeline is capped (TIMELINE_CAP=4000 frames ≈ 66.7 s of 60 Hz
# playback) — finish scripted clicks before t≈60 s after play start or
# their frames are dropped from the report. When picking the window with
# xdotool, filter candidates by size (width/height > 500): the app also
# exposes a 1×1 helper window whose class matches first.
probe-run:
	@test -n "$(MATCH)" || { echo "usage: make probe-run MATCH=<match id> [SECS=20]" >&2; exit 2; }
	GDK_BACKEND=x11 SPECTRA_START_HASH='$(if $(or $(NAV),$(SWITCH)),#/?probe=1$(if $(EXP),&exp=$(EXP)),#/replay/$(MATCH)?probe=1$(if $(EXP),&exp=$(EXP)))' SPECTRA_PROBE_NAV='$(if $(and $(NAV),$(not $(SWITCH))),#/replay/$(MATCH))' SPECTRA_PROBE_SWITCH='$(if $(SWITCH),$(MATCH))' SPECTRA_WINDOW_FULLSCREEN='$(if $(FULLSCREEN),1)' SPECTRA_PROBE_EXIT_AFTER='$(or $(SECS),20)' SPECTRA_PROBE_CLOSE_REOPEN='$(CLOSE_REOPEN)' $(MAKE) run
	@echo "probe report: $(APP_DATA)/probe/latest.json"

# probe-export — an UNATTENDED dev export: launches the dev instance on the
# replay of MATCH with ?probe=1, which starts one export of that match at once
# (no save dialog) from the JSON input PROBE (a file, or inline JSON), writes
# the MP4 to its "dest", logs the outcome and quits the app.
# The input's shape is in frontend/src/lib/replay/exportprobe.js; the dest must
# be an absolute .mp4 path. Example:
#   make probe-export MATCH=<id> PROBE=/home/me/scratchpad/export-a.json
probe-export:
	@test -n "$(MATCH)" -a -n "$(PROBE)" || { echo "usage: make probe-export MATCH=<match id> PROBE=<json file or inline JSON>" >&2; exit 2; }
	GDK_BACKEND=x11 SPECTRA_START_HASH='#/replay/$(MATCH)?probe=1' SPECTRA_PROBE_EXPORT='$(if $(filter {%,$(PROBE)),$(PROBE),$(PROBE_PATH_PREFIX)$(abspath $(PROBE)))' $(MAKE) run

# probe-matches — the most recent matches in the dev library (id, map, server,
# playback length) via a READ-ONLY sqlite query; no store open, no writes.
probe-matches:
	@db="$(APP_DATA)/spectra.db"; \
	[ -f "$$db" ] || { echo "no library at $$db (import a demo first)" >&2; exit 1; }; \
	command -v sqlite3 >/dev/null 2>&1 || { echo "probe-matches needs the sqlite3 CLI" >&2; exit 1; }; \
	sqlite3 -readonly -header -column "$$db" "SELECT id, map, playback_time_s AS seconds, server_name, client_name FROM matches ORDER BY id DESC LIMIT 25"

# dev: wails3 compiles the Go code inside this environment, so the Go build
# cache and go env file are pinned to their normal locations first (the XDG
# dirs would otherwise move GOCACHE / the go env file).
dev: deps $(WINE_DEP) $(WINE_RUN_DEP)
	@echo "spectra: $(INSTANCE): data dir $(APP_DATA)"
	GOCACHE="$$(go env GOCACHE)" GOENV="$$(go env GOENV)" $(APP_ENV) $(DEV_CMD)$(WINE_STOP)

# Regenerates the platform build assets (Windows version resources,
# .desktop, nfpm metadata) from build/config.yml's info block —
# run after editing it. Wraps the task so wails3 is on PATH.
build-assets: deps
	wails3 task common:update:build-assets

# frontend/dist is embedded into the binary (//go:embed) but only exists
# after a frontend build. Stub it so plain `go vet` / `go test` compile on
# a fresh clone; the first `make build` replaces it with the real bundle.
frontend/dist:
	mkdir -p frontend/dist && touch frontend/dist/index.html

# 60m, not 30m: measured on the slowest supported dev disk (an old laptop
# with ~100-200ms fsyncs), the root package alone takes 41.7m - a 30m budget
# fails it while every assertion passes. CI's faster disk finishes well under.
# The budget is still a hang bound: a wedged test surfaces within an hour.
#
# WRITEBACK=manual runs the SAME suite with the write-back writer in Manual
# mode (plan 5.9): pending ops apply only when a read fences on them, so a
# test that passes only because a write happened to be persisted fails here.
# It is OPT-IN — plain `make test` is unchanged (one pass) — and CI's test
# job runs it as the second pass (`make test WRITEBACK=manual`).
# The golden tests that need the extracted CS2 render geometry record their
# skip in $skips (SPECTRA_GEOMETRY_SKIPS, internal/integration/geometry_gate_test.go);
# the list is printed after the run, pass or fail, so a machine without the
# geometry shows which golden checks it did not make. Not a failure: CI has no CS2 data.
# The go test line runs in a subshell: WINE_STOP ends with its own exit, and the
# status must still come back here to print the list and clean up the temp file.
test: | frontend/dist $(WINE_DEP)
	skips=$$(mktemp); st=0; \
	( $(if $(WRITEBACK),SPECTRA_TEST_WRITEBACK=$(WRITEBACK)) SPECTRA_GEOMETRY_SKIPS=$$skips $(GO_TEST_ENV) $(NOWARN) --sh test -- 'go test -short -timeout 60m $(GO_TEST_EXEC) ./...$(WINE_STOP)' ) || st=$$?; \
	if [ -s $$skips ]; then n=$$(wc -l < $$skips); echo "NOTE: $$n golden test(s) skipped for missing CS2 render geometry (their golden values were not checked):"; cut -f1 $$skips | sed 's/^/  /'; fi; \
	unlink $$skips; exit $$st

# test-golden — the long golden tests: every test that `make test` (go test -short)
# skips or runs only without -short, run without -short under a 90 min limit. The
# names are GOLDEN_NAMES: keep them equal to the testing.Short() tests of these
# packages. The golden checks need the CS2 render geometry; without it those tests
# skip and are listed as `make test` lists them. Not a CI gate (CI has no CS2 data).
GOLDEN_PKGS := ./internal/integration/ ./internal/extract/ ./internal/library/ ./internal/store/ ./internal/sidecar/ .
DOLLAR := $$
EMPTY :=
SPACE := $(EMPTY) $(EMPTY)
# the continued names above join with blanks; test names have none
GOLDEN_RE = $(subst $(SPACE),,$(GOLDEN_NAMES))
GOLDEN_NAMES := TestAnalysisDoorsWithoutOccluder|TestAnalysisSidecarGolden|TestContentionProbe|\
  TestCrashKillRecovery|TestCrashRecovery|TestCrashTenantReplay|TestDerivationOutputsPinned|\
  TestDerivedDropDifferential|TestDmgEntryEquivalenceCapture|TestGolden|TestGoldenAimEngagedCounts|\
  TestGoldenCombatProfileSurfaces|TestGoldenContentNotices|\
  TestGoldenEncounterBuildMatchesImportBuild|TestGoldenFireCellsAgreeWithPin|TestGoldenFireOutStamp|\
  TestGoldenHeadlineMatchesStoredMetrics|TestGoldenInfernoCellsNetworked|\
  TestGoldenInfernoTypeMatchesThrownWeapon|TestGoldenKillAttackerInAirMatchesRawPayload|\
  TestGoldenKitEvidenceReproducesOldRule|TestGoldenNukeDoorStateTransmitted|\
  TestGoldenNukeDoorTimeline|TestGoldenProfileWeaponsGate|\
  TestGoldenReplayAnalysisStreamEqualsDatabase|TestGoldenReplayDetailsEqualDatabase|\
  TestGoldenReplayEventsEqualDatabase|TestGoldenReplayFactsEqualDatabase|\
  TestGoldenReplayFeedFilterFixture|TestGoldenReplayFeedFilterTeamCases|\
  TestGoldenReplayRowsEqualDatabase|TestGoldenRoundScoreLastRoundIsFinalScore|\
  TestGoldenSmokeClearCueCensus|TestGoldenSmokeDoorOutputsPinned|TestGoldenSmokeVoxelCapture|\
  TestGoldenSmokeVoxelFormat|TestGoldenSmokeVoxelNetworked|TestGoldenSmokeVoxelReconstruction|\
  TestGoldenSpeedThrowDigest|TestGoldenStateStream|TestGoldenZoneMetricsCompute|\
  TestGrenadeRowsStableWithTracks|TestHeavyMarkerSurvivesSIGKILL|TestMapHeatmapPoolsAllReadyMatches|\
  TestPrefixKillRecovery|TestQuitRejectsNothing|TestRealDemoConcurrentImportSmoke|TestReplaySidecar|\
  TestRoundAttributionEquivalence|TestSidecarRouteServesWithEmptyStore|TestSnapshotMetricSameness|\
  TestStartburnRowWeaponDistribution|TestStreamRuleEquivalenceCapture|TestTeamSidesEquivalence|\
  TestTradeForcedOpportunitiesOnDemo|TestTradeKillsOpportunityRuleOnDemo
test-golden: | frontend/dist $(WINE_DEP)
	skips=$$(mktemp); st=0; \
	( $(if $(WRITEBACK),SPECTRA_TEST_WRITEBACK=$(WRITEBACK)) SPECTRA_GEOMETRY_SKIPS=$$skips $(GO_TEST_ENV) $(NOWARN) --sh test -- "go test -count=1 -timeout 90m $(GO_TEST_EXEC) -run '^($(GOLDEN_RE))$(DOLLAR)' $(GOLDEN_PKGS)$(WINE_STOP)" ) || st=$$?; \
	if [ -s $$skips ]; then n=$$(wc -l < $$skips); echo "NOTE: $$n golden test(s) skipped for missing CS2 render geometry (their golden values were not checked):"; cut -f1 $$skips | sed 's/^/  /'; fi; \
	unlink $$skips; exit $$st

lint: | frontend/dist $(WINE_HOST_DEPS)
	$(NOWARN) lint -- $(LINT_CMD) run --allow-parallel-runners ./...
	# the writeback payload rule (plan 4.4): a custom go/analysis
	# analyzer can't load into golangci-lint's fixed govet set, so it
	# runs through its own singlechecker driver over the same pattern.
	$(NOWARN) applycheck -- $(APPLYCHECK_CMD) ./...

# bindings — the Wails bindings the frontend imports (gitignored; regenerated
# by every build/dev run). `npm run build`, the last step of test-full, needs
# them, so a checkout that has never been built gets them HERE instead of
# failing after the whole suite has run. Always regenerated, not just created
# when missing: the 1.8 s is cheaper than shipping a bundle built from stale
# bindings after a Go service change.
bindings: deps
	$(NOWARN) bindings -- wails3 generate bindings

# test-full — THE canonical full suite (AGENTS.md "Canonical full suite"): Go vet, lint and tests,
# then the frontend's test:all (the node unit suite, every DOM harness, the production build).
# Reserved for the run before a push to main; commits and integrations use test-auto-fast.
test-full: | frontend/dist bindings $(WINE_HOST_DEPS)
	$(MAKE) vet lint test
	$(NOWARN) deadscan -- $(DEADSCAN_CMD) -js frontend/src,frontend/test
	$(NOWARN) deadscan-js -- sh -c "cd frontend && node scripts/deadscan.mjs"
	cd frontend && npm test && npm run test:dom && npm run build

# Automatic test selection — the three targets below select tests from the
# change set (vs the merge point with main) and never redefine test-full.
#   test-select      print the plan only: no gate, no test, ever.
#   test-auto-fast   prune on positive evidence (Go: the changed packages and
#                    every dependent, as whole packages; frontend: import,
#                    textual and stem edges). Exclusions are printed.
#   test-auto        the same edges plus everything a graph cannot see: tests
#                    that read the filesystem and tests with unresolvable or
#                    dynamic imports always run; Go runs ./... and lets the
#                    native test cache do the impact analysis.
# Both auto targets REQUIRE BASE=<ref> (the last integrated commit on the target
# branch): without it they refuse and run nothing, and there is no default
# merge point. An empty change set, or a BASE equal to HEAD, also refuses with
# a non-zero exit — a vacuous pass is never verification. Both run vet + lint
# first (fail-fast) and then the selected tests. FORCE=1 runs everything.
# test-select is print-only and keeps the merge-point default when BASE is
# unset (its output says so). JSON=1 on test-select emits the machine-readable plan.
test-select:
	node frontend/scripts/test-select.mjs --profile $(if $(PROFILE),$(PROFILE),fast) $(if $(JSON),--json) $(if $(FORCE),--force) $(if $(BASE),--base $(BASE)) $(if $(VERBOSE),--verbose)

# require-auto-base runs first (listed before frontend/dist, and make runs
# prerequisites in order), so a missing BASE refuses before any build or test.
.PHONY: require-auto-base
require-auto-base:
	@if [ -z "$(strip $(BASE))" ]; then \
	  echo "test-auto-fast/test-auto need an explicit base: pass BASE=<ref> (the last integrated commit on the target branch)" >&2; \
	  exit 1; \
	fi

test-auto-fast: require-auto-base | frontend/dist $(WINE_DEP)
	$(AUTO_TEST_ENV) $(NOWARN) --partial --sh test-auto-fast -- 'node frontend/scripts/test-select.mjs --profile fast --run $(if $(FORCE),--force) --base $(BASE)$(AUTO_TEST_STOP)'

test-auto: require-auto-base | frontend/dist $(WINE_DEP)
	$(AUTO_TEST_ENV) $(NOWARN) --partial --sh test-auto -- 'node frontend/scripts/test-select.mjs --profile normal --run $(if $(FORCE),--force) --base $(BASE)$(AUTO_TEST_STOP)'

# deadscan — dead-code scan over Go (cmd/deadscan), the frontend JS/Svelte and the
# CSS (frontend/scripts/deadscan.mjs). Never edits. Exits 1 on any finding in either
# scanner, and test-full runs both, so a finding fails the suite. Every finding is a
# candidate to verify by hand (see the script headers).
deadscan: $(WINE_HOST_DEPS)
	$(NOWARN) deadscan -- $(DEADSCAN_CMD) -js frontend/src,frontend/test
	$(NOWARN) deadscan-js -- sh -c "cd frontend && node scripts/deadscan.mjs"

fmt:
	gofmt -w .

vet: | frontend/dist
	$(GO_TARGET_ENV) $(NOWARN) vet -- go vet ./...

# linux-deps installs the Wails v3 cgo build dependencies (Linux only):
# GTK4 + WebKitGTK 6.0 — Ubuntu 24.04+/Debian 13+. Older distros that ship
# only WebKit2GTK 4.1 must build with `-tags gtk3` (supported through
# v3.0.x). One definition shared by ci.yml and lint.yml.
linux-deps:
	sudo apt-get update
	sudo apt-get install -y \
		build-essential \
		pkg-config \
		libgtk-4-dev \
		libwebkitgtk-6.0-dev

# package produces the platform's release payload: on linux and windows
# the built binary itself is the payload, so build is enough.
package: build

ifeq ($(WINE),1)
artifact-name:
	@echo "$(APP)-windows-amd64.exe"
else
artifact-name:
	@case "$$(go env GOOS)" in \
	linux) echo "$(APP)-linux-$$(go env GOARCH)" ;; \
	windows) echo "$(APP)-windows-$$(go env GOARCH).exe" ;; \
	*) echo "unsupported GOOS $$(go env GOOS)" >&2; exit 1 ;; \
	esac
endif

# artifact produces the release asset the in-app updater downloads for this
# platform. Names must contain GOOS+GOARCH (the GitHub provider's
# DefaultAssetMatcher picks by substring). The release skill adds a
# SHA256SUMS sidecar over all assets.
ifeq ($(WINE),1)
artifact: package
	@set -eu; \
	name="$(APP)-windows-amd64.exe"; \
	cp bin/$(APP).exe "$$name"; \
	echo "built $$name"
else
artifact: package
	@set -eu; \
	name="$$($(MAKE) -s artifact-name)"; \
	case "$$(go env GOOS)" in \
	linux) cp bin/$(APP) "$$name" ;; \
	windows) cp bin/$(APP).exe "$$name" ;; \
	esac; \
	echo "built $$name"
endif

# clean removes build outputs only — never runtime state (see deep-clean).
# With WINE=1 it removes everything the WINE=1 targets made, and nothing else.
ifeq ($(WINE),1)
clean:
	-$(WINE_ENV) wineserver -k
	rm -rf bin/$(APP).exe bin/host-tools $(APP)-windows-*.exe '$(WINE_PREFIX)' '$(WINE_DATA)' '$(DEV_XDG)/wine-downloads'
else
clean:
	rm -rf bin .task frontend/dist frontend/bindings \
	  $(APP)-linux-* $(APP)-windows-*.exe SHA256SUMS \
	  ./spectra ./cs2find
endif

# cs2find runs the in-repo dev tool against the local CS2 install
# (READ-ONLY search/decode of the VPK; see cs2find --help), e.g.
# `make cs2find ARGS='find --prefix sounds/weapons/c4/'`.
cs2find: $(WINE_DEP)
	$(GO_RUN_CMD) ./cmd/cs2find $(ARGS)$(WINE_STOP)

# demosearch is the read-only dev tool that parses ONE demo in memory and
# prints its sound/game events by name substring and tick range (see
# demosearch -h), e.g. `make demosearch ARGS='-name bounce ../golden/de_cache.dem.zst'`.
demosearch: $(WINE_DEP)
	$(GO_RUN_CMD) ./cmd/demosearch $(ARGS)$(WINE_STOP)

# Instance isolation. Runs of the app (run, dev) and deep-clean default to a
# development instance under <repo>/.xdg/{config,data,cache} (gitignored), so
# a developer never touches their personal install. The developer's own
# install is one flag away, on purpose:  make run PERSONAL=1  (same for dev
# and deep-clean).
#
# An XDG_* variable already set in the environment or on the command line
# wins over the dev default (agents set per-worktree dirs that way). A value
# equal to the standard default counts as unset: some desktops export
# XDG_CONFIG_HOME=~/.config etc. globally, which would defeat the isolation.
#
# REPO is the checkout root in both entry points: the root forwarder runs
# `make -C src`, so CURDIR is src/ here.
REPO    := $(abspath $(CURDIR)/..)
DEV_XDG := $(REPO)/.xdg

# $(1) = variable, $(2) = standard default, $(3) = dir under DEV_XDG.
# Sets EFF_$(1): the directory the app will actually use for this run.
define resolve_xdg
ifeq ($$(PERSONAL),1)
EFF_$(1) := $$(or $$($(1)),$(2))
else ifeq ($$($(1)),)
EFF_$(1) := $(DEV_XDG)/$(3)
else ifeq ($$($(1)),$(2))
EFF_$(1) := $(DEV_XDG)/$(3)
else
EFF_$(1) := $$($(1))
endif
endef
$(eval $(call resolve_xdg,XDG_CONFIG_HOME,$(HOME)/.config,config))
$(eval $(call resolve_xdg,XDG_DATA_HOME,$(HOME)/.local/share,data))
$(eval $(call resolve_xdg,XDG_CACHE_HOME,$(HOME)/.cache,cache))

APP_DATA   := $(EFF_XDG_DATA_HOME)/$(APP)
APP_CONFIG := $(EFF_XDG_CONFIG_HOME)/$(APP)
APP_CACHE  := $(EFF_XDG_CACHE_HOME)/$(APP)
# WINE=1: the Windows instance's config and cache live in its own tree (see below).
ifeq ($(WINE),1)
APP_CONFIG := $(WINE_DATA)/config/$(APP)
APP_CACHE  := $(WINE_DATA)/cache/$(APP)
endif

# APP_ENV prefixes a recipe command that starts or wipes the app. Only those
# recipes get it: exporting the XDG dirs globally would move GOCACHE (derived
# from XDG_CACHE_HOME) and the go env file for every build and test. In
# PERSONAL mode sets no XDG_* variable: the app sees the environment as it is.
# It sets only the checkout-guard opt-in (internal/data/guard.go), because a
# PERSONAL run from inside the checkout is deliberate and must not be refused.
ifeq ($(PERSONAL),1)
INSTANCE := personal install
APP_ENV := SPECTRA_ALLOW_PERSONAL_CHECKOUT=1
else ifeq ($(WINE),1)
# Z: is Wine's name for /, so the Windows app gets absolute Windows paths.
APP_DATA := $(WINE_DATA)/data/$(APP)
INSTANCE := development instance under Wine
APP_ENV := $(WINE_ENV) XDG_CONFIG_HOME='Z:$(WINE_DATA)/config' XDG_DATA_HOME='Z:$(WINE_DATA)/data' XDG_CACHE_HOME='Z:$(WINE_DATA)/cache'
else
INSTANCE := development instance (PERSONAL=1 for the personal install)
APP_ENV := XDG_CONFIG_HOME='$(EFF_XDG_CONFIG_HOME)' XDG_DATA_HOME='$(EFF_XDG_DATA_HOME)' XDG_CACHE_HOME='$(EFF_XDG_CACHE_HOME)'
endif

# deep-clean — DESTRUCTIVE runtime-state wipe (library DB included). Refuses
# without CONFIRM=1 and while a spectra process is running; cleans ONLY the
# development instance (<repo>/.xdg) unless PERSONAL=1 is given. Not a
# prerequisite of anything.
ifeq ($(WINE),1)
# WINE=1: the Windows instance only (<repo>/.xdg/windows). It does not run clean
# first (clean would wipe the library before the confirmation), and its running
# check looks for a spectra.exe whose environment names this prefix, never the
# owner's Linux app.
deep-clean:
	@set -eu; \
	for d in "$(APP_DATA)" "$(APP_CONFIG)" "$(APP_CACHE)"; do \
	  [ -n "$$d" ] && [ "$$(basename "$$d")" = "$(APP)" ] || \
	    { echo "refusing suspicious path: '$$d'" >&2; exit 1; }; \
	done; \
	if [ "$${CONFIRM:-}" != "1" ]; then \
	  echo "deep-clean DELETES the $(INSTANCE) runtime state:"; \
	  for d in "$(APP_DATA)" "$(APP_CONFIG)" "$(APP_CACHE)"; do \
	    printf '  %-40s %s\n' "$$d" "$$(du -sh "$$d" 2>/dev/null | cut -f1 || true)"; \
	  done; \
	  echo "  * $(APP_DATA)/spectra.db = the imported library (IRRECOVERABLE)"; \
	  echo "  * $(APP_DATA)/spectra.wbj + $(APP_DATA)/wbj/ = the write-back journal and its spill files (IRRECOVERABLE)"; \
	  echo "  * maps/icons/sounds re-extract from the CS2 install (minutes)"; \
	  echo "Re-run with WINE=1 CONFIRM=1."; \
	  exit 1; \
	fi; \
	for p in $$(pgrep -x $(APP).exe 2>/dev/null || true); do \
	  if tr '\0' '\n' < /proc/$$p/environ 2>/dev/null | grep -qx 'WINEPREFIX=$(WINE_PREFIX)'; then \
	    echo "error: a $(APP).exe of this Wine prefix is running (pid $$p) — close it first." >&2; exit 1; \
	  fi; \
	done; \
	rm -rf "$(APP_DATA)" "$(APP_CONFIG)" "$(APP_CACHE)"; \
	echo "removed data+config+cache: $(APP_DATA) $(APP_CONFIG) $(APP_CACHE)"
else
deep-clean: clean
	@set -eu; \
	if [ "$$(uname -s)" != "Linux" ]; then \
	  echo "deep-clean: not implemented on $$(uname -s) — delete by hand: $(APP_DATA) $(APP_CONFIG) $(APP_CACHE)" >&2; exit 1; \
	fi; \
	for d in "$(APP_DATA)" "$(APP_CONFIG)" "$(APP_CACHE)"; do \
	  [ -n "$$d" ] && [ "$$(basename "$$d")" = "$(APP)" ] || \
	    { echo "refusing suspicious path: '$$d'" >&2; exit 1; }; \
	done; \
	if [ "$${CONFIRM:-}" != "1" ]; then \
	  echo "deep-clean DELETES the $(INSTANCE) runtime state:"; \
	  for d in "$(APP_DATA)" "$(APP_CONFIG)" "$(APP_CACHE)"; do \
	    printf '  %-40s %s\n' "$$d" "$$(du -sh "$$d" 2>/dev/null | cut -f1 || true)"; \
	  done; \
	  echo "  * $(APP_DATA)/spectra.db = the imported library (IRRECOVERABLE)"; \
	  echo "  * $(APP_DATA)/spectra.wbj + $(APP_DATA)/wbj/ = the write-back journal and its spill files (IRRECOVERABLE)"; \
	  echo "  * maps/icons/sounds re-extract from the CS2 install (minutes)"; \
	  echo "Re-run with CONFIRM=1 (add PERSONAL=1 to target the personal install)."; \
	  exit 1; \
	fi; \
	if pgrep -x "$(APP)" >/dev/null 2>&1; then \
	  echo "error: a $(APP) process is running — kill it first (pkill -x $(APP))." >&2; exit 1; \
	fi; \
	rm -rf "$(APP_DATA)" "$(APP_CONFIG)" "$(APP_CACHE)"; \
	echo "removed data+config: $(APP_DATA) $(APP_CONFIG) $(APP_CACHE)"
endif
