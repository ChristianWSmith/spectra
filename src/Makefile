# Windows: give the recipes a POSIX shell to run under — scripts/make/shell.mk
# finds Git for Windows' sh.exe (plus the coreutils the recipes call) or an
# sh.exe already on PATH, and defines PATH_SEP for the PATH line below. On
# Linux it only defines PATH_SEP (":") — no behaviour changes there.
include ../scripts/make/shell.mk

APP := spectra
GOPATH_BIN := $(shell go env GOPATH)/bin
# Pin the CLI to the same version the app imports: go.mod is the single
# source of truth (Dependabot bumps it like any other dependency).
WAILS_VERSION := $(shell go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)

# The stock Taskfiles shell out to `wails3`, so the CLI must be on PATH.
# PATH_SEP is ':' on Linux and ';' on Windows (shell.mk) — a ':' would turn
# the Windows PATH into one invalid entry.
export PATH := $(GOPATH_BIN)$(PATH_SEP)$(PATH)

.PHONY: build run dev build-assets test lint fmt vet deadscan linux-deps deps package artifact artifact-name cs2find clean deep-clean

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
	wails3 build

# The built binary's name: bin/spectra on Linux, bin/spectra.exe on Windows.
ifeq ($(OS),Windows_NT)
EXE_EXT := .exe
endif

run: build
	./bin/$(APP)$(EXE_EXT)

dev: deps
	wails3 dev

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

test: | frontend/dist
	go test -short -timeout 30m ./...

lint: | frontend/dist
	go tool golangci-lint run ./...

# test-full — THE canonical full suite (AGENTS.md "Canonical full suite"): Go vet, lint and tests,
# then the frontend's test:all (the node unit suite, every DOM harness, the production build).
# Run it before a commit that touches either side, and before any push to main.
test-full: | frontend/dist
	$(MAKE) vet lint test
	go run ./cmd/deadscan -js frontend/src,frontend/test
	cd frontend && node scripts/deadscan.mjs
	cd frontend && npm test && npm run test:dom && npm run build

# deadscan — dead-code scan over Go (cmd/deadscan), the frontend JS/Svelte and the
# CSS (frontend/scripts/deadscan.mjs). Never edits. Exits 1 on any finding in either
# scanner, and test-full runs both, so a finding fails the suite. Every finding is a
# candidate to verify by hand (see the script headers).
deadscan:
	go run ./cmd/deadscan -js frontend/src,frontend/test
	cd frontend && node scripts/deadscan.mjs

fmt:
	gofmt -w .

vet: | frontend/dist
	go vet ./...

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

artifact-name:
	@case "$$(go env GOOS)" in \
	linux) echo "$(APP)-linux-$$(go env GOARCH)" ;; \
	windows) echo "$(APP)-windows-$$(go env GOARCH).exe" ;; \
	*) echo "unsupported GOOS $$(go env GOOS)" >&2; exit 1 ;; \
	esac

# artifact produces the release asset the in-app updater downloads for this
# platform. Names must contain GOOS+GOARCH (the GitHub provider's
# DefaultAssetMatcher picks by substring). The release skill adds a
# SHA256SUMS sidecar over all assets.
artifact: package
	@set -eu; \
	name="$$($(MAKE) -s artifact-name)"; \
	case "$$(go env GOOS)" in \
	linux) cp bin/$(APP) "$$name" ;; \
	windows) cp bin/$(APP).exe "$$name" ;; \
	esac; \
	echo "built $$name"

# clean removes build outputs only — never runtime state (see deep-clean).
clean:
	rm -rf bin .task frontend/dist frontend/bindings \
	  $(APP)-linux-* $(APP)-windows-*.exe SHA256SUMS \
	  ./spectra ./cs2find

# cs2find runs the in-repo dev tool against the local CS2 install
# (READ-ONLY search/decode of the VPK; see cs2find --help), e.g.
# `make cs2find ARGS='find --prefix sounds/weapons/c4/'`.
cs2find:
	go run ./cmd/cs2find $(ARGS)

# Runtime-state paths — resolved exactly like the app (adrg/xdg): env wins,
# XDG defaults below. Setting XDG_* (env or `make XDG_DATA_HOME=…`) selects
# WHICH instance gets cleaned.
XDG_DATA_HOME   := $(if $(XDG_DATA_HOME),$(XDG_DATA_HOME),$(HOME)/.local/share)
XDG_CONFIG_HOME := $(if $(XDG_CONFIG_HOME),$(XDG_CONFIG_HOME),$(HOME)/.config)
XDG_CACHE_HOME  := $(if $(XDG_CACHE_HOME),$(XDG_CACHE_HOME),$(HOME)/.cache)
APP_DATA   := $(XDG_DATA_HOME)/$(APP)
APP_CONFIG := $(XDG_CONFIG_HOME)/$(APP)
APP_CACHE  := $(XDG_CACHE_HOME)/$(APP)

# deep-clean — DESTRUCTIVE runtime-state wipe (library DB included). Refuses
# without CONFIRM=1 and while a spectra process is running; cleans ONLY the
# instance selected by the current XDG_* environment. Not a prerequisite of
# anything.
deep-clean: clean
	@set -eu; \
	if [ "$$(uname -s)" != "Linux" ]; then \
	  echo "deep-clean: not implemented on $$(uname -s) — delete \$$(LOCALAPPDATA)/spectra (XDG_* are honored there too)." >&2; exit 1; \
	fi; \
	for d in "$(APP_DATA)" "$(APP_CONFIG)" "$(APP_CACHE)"; do \
	  [ -n "$$d" ] && [ "$$(basename "$$d")" = "$(APP)" ] || \
	    { echo "refusing suspicious path: '$$d'" >&2; exit 1; }; \
	done; \
	if [ "$${CONFIRM:-}" != "1" ]; then \
	  echo "deep-clean DELETES this instance's runtime state:"; \
	  for d in "$(APP_DATA)" "$(APP_CONFIG)" "$(APP_CACHE)"; do \
	    printf '  %-40s %s\n' "$$d" "$$(du -sh "$$d" 2>/dev/null | cut -f1 || true)"; \
	  done; \
	  echo "  * $(APP_DATA)/spectra.db = the imported library (IRRECOVERABLE)"; \
	  echo "  * maps/icons/sounds re-extract from the CS2 install (minutes)"; \
	  echo "Re-run with CONFIRM=1. XDG_DATA_HOME/XDG_CONFIG_HOME select the instance."; \
	  exit 1; \
	fi; \
	if pgrep -x "$(APP)" >/dev/null 2>&1; then \
	  echo "error: a $(APP) process is running — kill it first (pkill -x $(APP))." >&2; exit 1; \
	fi; \
	rm -rf "$(APP_DATA)" "$(APP_CONFIG)" "$(APP_CACHE)"; \
	echo "removed data+config: $(APP_DATA) $(APP_CONFIG) $(APP_CACHE)"
