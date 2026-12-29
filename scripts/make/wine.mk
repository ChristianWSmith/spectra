# WINE=1 (Linux only) — build, vet, test and run the WINDOWS app under Wine:
#   make build WINE=1        bin/spectra.exe
#   make run WINE=1          the Windows app on a development instance of its own
#   make test WINE=1         every Go test as a Windows program (add WRITEBACK=manual as usual)
#   make vet WINE=1          go vet of the Windows build
#   make clean WINE=1        delete bin/spectra.exe, the Wine prefix and that instance's data
#                            (its library too); the Linux build and instance stay
# Every other target refuses WINE=1 rather than quietly doing the Linux thing.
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
WINE_GOALS := build run test vet clean deps
ifneq ($(filter-out $(WINE_GOALS),$(MAKECMDGOALS)),)
$(error WINE=1 works with: $(WINE_GOALS). Not with: $(filter-out $(WINE_GOALS),$(MAKECMDGOALS)))
endif

EXE_EXT := .exe
# The overrides keep a new prefix from asking to install Mono and Gecko, which
# nothing here uses.
WINE_ENV = WINEPREFIX='$(WINE_PREFIX)' WINEDEBUG='$(or $(WINEDEBUG),-all)' WINEDLLOVERRIDES='mscoree,mshtml='
# Only the recipes that need it get GOOS: the go tools the Makefile runs itself
# (wails3, applycheck) stay Linux programs.
GO_TARGET_ENV := GOOS=windows GOARCH=amd64 CGO_ENABLED=0
GO_TEST_ENV = $(GO_TARGET_ENV) $(WINE_ENV)
GO_TEST_EXEC := -exec wine
WAILS_BUILD_ARGS := GOOS=windows ARCH=amd64
WINE_RUN := wine
# Wine's server outlives the program and inherits its files, scripts/heavy-test's
# lock among them, so a recipe stops it. -k reaches this prefix only.
WINE_STOP = ; status=$$?; $(WINE_ENV) wineserver -k; exit $$status
endif
