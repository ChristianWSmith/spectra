# WINE=1 (Linux only) — the same targets for the WINDOWS app, run under Wine:
#   make build WINE=1          bin/spectra.exe (the Windows build, cross-compiled)
#   make run WINE=1            the Windows app on a development instance of its own
#   make dev WINE=1            the same with hot reload
#   make test WINE=1           every Go test as a Windows program (WRITEBACK=manual as usual)
#   make vet WINE=1            go vet of the Windows build
#   make lint WINE=1           golangci-lint and applycheck of the Windows build (host-built tools)
#   make deadscan WINE=1       dead-code scan of the Windows build (host-built tool)
#   make test-full WINE=1      test-full with the Windows Go half and the same frontend half
#   make test-auto(-fast) BASE=<ref> WINE=1   the auto selection with the Windows Go half
#   make package|artifact|artifact-name WINE=1   spectra-windows-amd64.exe
#   make cs2find|demosearch WINE=1 ARGS=...      the dev tools as Windows programs
#   make probe-run|probe-export|probe-matches WINE=1   the Windows app and its data
#   make deep-clean WINE=1 CONFIRM=1   the Windows instance's data (not the Linux one)
#   make clean WINE=1          delete bin/spectra.exe, the Wine prefix and that instance's data
#                              (its library too); the Linux build and instance stay
# Every other target refuses WINE=1 with a reason (the error lines below; linux-deps
# explains why, any other goal is listed as not supported). The targets
# that do the same work either way (fmt, deps, bindings, build-assets, test-select,
# the root boardview) accept WINE=1 unchanged.
#
# The prefix is <repo>/.xdg/wine, never ~/.wine, and the app's data is
# <repo>/.xdg/windows: a Windows and a Linux build must not share a library.
# Wine is not Windows. A failure here is worth a look; the real check is the
# Windows job of .github/workflows/ci.yml.
WINE_PREFIX = $(DEV_XDG)/wine
WINE_DATA = $(DEV_XDG)/windows

ifeq ($(WINE),1)
ifneq ($(shell uname -s),Linux)
$(error WINE=1 is for Linux only)
endif
ifeq ($(shell command -v wine),)
$(error WINE=1 needs wine on PATH)
endif
ifeq ($(PERSONAL),1)
$(error WINE=1 always uses the development instance: drop PERSONAL=1)
endif
# The one refused goal: why it does not run under Wine.
ifneq ($(filter linux-deps,$(MAKECMDGOALS)),)
$(error WINE=1 refuses linux-deps: it installs the Linux GTK4/WebKitGTK packages with apt, nothing Wine can use; run it without WINE=1)
endif
# Goals that run under WINE=1 (the same list the Makefiles print when refusing).
WINE_GOALS := build run dev test test-golden vet lint deadscan package artifact artifact-name \
  cs2find demosearch probe-run probe-export probe-matches clean deep-clean \
  test-full test-auto test-auto-fast test-select fmt deps bindings build-assets \
  frontend/dist wine-host-tools wine-prefix wine-start wine-webview2-install
ifneq ($(filter-out $(WINE_GOALS),$(MAKECMDGOALS)),)
$(error WINE=1 works with: $(WINE_GOALS). Not with: $(filter-out $(WINE_GOALS),$(MAKECMDGOALS)))
endif

EXE_EXT := .exe
# The overrides keep a new prefix from asking to install Mono and Gecko, which
# nothing here uses.
WINE_ENV = WINEPREFIX='$(WINE_PREFIX)' WINEDEBUG='$(or $(WINEDEBUG),-all)' WINEDLLOVERRIDES='mscoree,mshtml='
# Only the recipes that need it get GOOS: the go tools the Makefile runs itself
# (wails3, the host-built linters) stay Linux programs.
GO_TARGET_ENV := GOOS=windows GOARCH=amd64 CGO_ENABLED=0
GO_TEST_ENV = $(GO_TARGET_ENV) $(WINE_ENV)
GO_TEST_EXEC := -exec wine
WAILS_BUILD_ARGS := GOOS=windows ARCH=amd64
# The Windows app's XDG dirs. Wine 11 does not hand a Unix XDG_* variable to the
# Windows program under its own name (it arrives as WINE_HOST_XDG_*), and adrg/xdg
# reads XDG_DATA_HOME, so cmd sets them inside the program's own environment.
WIN_APP_VARS = set XDG_CONFIG_HOME=Z:$(WINE_DATA)/config&& set XDG_DATA_HOME=Z:$(WINE_DATA)/data&& set XDG_CACHE_HOME=Z:$(WINE_DATA)/cache&&
RUN_APP = wine cmd /c '$(WIN_APP_VARS)bin\spectra.exe'
# Wine's server outlives the program and inherits its files, scripts/heavy-test's
# lock among them, so a recipe stops it. -k reaches this prefix only.
WINE_STOP = ; status=$$?; $(WINE_ENV) wineserver -k; exit $$status
# AUTO_TEST_ENV: the environment the auto selector (frontend/scripts/test-select.mjs)
# reads: SPECTRA_GO_TEST_EXEC (the -exec program of its go test runs) and
# SPECTRA_MAKE_ARGS (extra make arguments for its vet/lint gate).
AUTO_TEST_ENV = $(GO_TARGET_ENV) $(WINE_ENV) SPECTRA_GO_TEST_EXEC=wine SPECTRA_MAKE_ARGS='WINE=1'
AUTO_TEST_STOP = $(WINE_STOP)

# Host-built tools. The analysis of the Windows build runs with GO_TARGET_ENV,
# but these programs must be Linux programs: `go run`/`go tool` under GOOS=windows
# would build them for Windows and fail to start.
WINE_TOOLS = $(CURDIR)/bin/host-tools
WINE_HOST_DEPS = wine-host-tools
# Wine chdirs into its prefix on start, so the prefix directory must exist first.
WINE_DEP = wine-prefix
.PHONY: wine-prefix
wine-prefix:
	mkdir -p '$(WINE_PREFIX)' '$(WINE_DATA)'

# The app's window needs Microsoft's WebView2 runtime. The Evergreen Bootstrapper comes
# from Microsoft's own link (go.microsoft.com redirects to a *.microsoft.com address; the
# download must end there over https). Installed once per prefix.
WEBVIEW2_URL = https://go.microsoft.com/fwlink/p/?LinkId=2124703
WEBVIEW2_SETUP = $(DEV_XDG)/wine-downloads/MicrosoftEdgeWebview2Setup.exe
WEBVIEW2_APP = $(WINE_PREFIX)/drive_c/Program Files (x86)/Microsoft/EdgeWebView/Application
WINE_RUN_DEP = wine-webview2
.PHONY: wine-webview2
wine-webview2: wine-prefix
	@if [ ! -d '$(WEBVIEW2_APP)' ]; then $(MAKE) --no-print-directory wine-webview2-install; fi
	@# WebView2 paints nothing under Wine as Windows 10; as Windows 7 it does.
	@$(WINE_ENV) wine reg add 'HKCU\Software\Wine\AppDefaults\msedgewebview2.exe' /v Version /d win7 /f >/dev/null
.PHONY: wine-webview2-install
wine-webview2-install:
	@echo "installing Microsoft's WebView2 Evergreen runtime into the Wine prefix (once, from go.microsoft.com)"; \
	mkdir -p '$(dir $(WEBVIEW2_SETUP))'; \
	final=$$(curl -fsSL --proto '=https' --tlsv1.2 -o '$(WEBVIEW2_SETUP)' -w '%{url_effective}' '$(WEBVIEW2_URL)') || { echo "error: could not download the WebView2 bootstrapper from $(WEBVIEW2_URL)" >&2; exit 1; }; \
	case "$$final" in https://*.microsoft.com/*) ;; *) echo "error: WebView2 download ended at $$final, not a microsoft.com address" >&2; exit 1;; esac; \
	$(WINE_ENV) wine '$(WEBVIEW2_SETUP)' /silent /install; status=$$?; \
	$(WINE_ENV) wineserver -k; \
	if [ -d '$(WEBVIEW2_APP)' ]; then exit 0; fi; \
	echo "error: WebView2 is not installed in the prefix (installer status $$status)" >&2; exit 1
# dev: Wails' own dev config, with the Windows build and this Makefile's Wine start in
# place of the two commands that build and run the Linux app.
DEV_CMD = mkdir -p bin; sed -e 's|wails3 build DEV=true|wails3 build DEV=true $(WAILS_BUILD_ARGS)|' \
	  -e 's|wails3 task run$$|make wine-start WINE=1|' build/config.yml > bin/dev-wine.yml; \
	grep -q 'wine-start' bin/dev-wine.yml && grep -q 'GOOS=windows' bin/dev-wine.yml || { echo "error: build/config.yml no longer has the dev commands WINE=1 replaces" >&2; exit 1; }; \
	wails3 dev -config ./bin/dev-wine.yml -port $(or $(WAILS_VITE_PORT),9245)
.PHONY: wine-start
wine-start:
	$(APP_ENV) $(RUN_APP)
.PHONY: wine-host-tools
wine-host-tools: | frontend/dist
	mkdir -p $(WINE_TOOLS)
	GOOS=linux GOARCH=amd64 go build -o $(WINE_TOOLS)/deadscan ./cmd/deadscan
	GOOS=linux GOARCH=amd64 go build -o $(WINE_TOOLS)/applycheck ./cmd/applycheck
	cp "$$(GOOS=linux GOARCH=amd64 go tool -n golangci-lint)" $(WINE_TOOLS)/golangci-lint
# `env` makes the assignments part of the command: the warnings gate (NOWARN) starts
# its command without a shell.
LINT_CMD = env $(GO_TARGET_ENV) $(WINE_TOOLS)/golangci-lint
APPLYCHECK_CMD = env $(GO_TARGET_ENV) $(WINE_TOOLS)/applycheck
DEADSCAN_CMD = env $(GO_TARGET_ENV) $(WINE_TOOLS)/deadscan
# cs2find / demosearch: go run builds the Windows program, -exec runs it under wine.
GO_RUN_CMD = $(GO_TEST_ENV) go run $(GO_TEST_EXEC)
# The Windows program reads Z:/ paths for the Linux files it is given (Wine maps Z: to /).
PROBE_PATH_PREFIX = Z:
endif
