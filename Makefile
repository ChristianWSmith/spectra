# Repo-root forwarder: the Wails/Go project lives in src/ (see AGENTS.md).
# Any target is forwarded to src/Makefile; command-line vars (ARGS=… etc.)
# and -s/-j propagate automatically via MAKEFLAGS.
#
# Windows: the recipes are POSIX sh, so this locates a shell to run them
# with (Git for Windows' bundled sh.exe + coreutils, or an sh.exe already
# on PATH) — see scripts/make/shell.mk. No-op on Linux.
include scripts/make/shell.mk

.DEFAULT_GOAL := deps

# Read-only dev viewer for BOARD.json (swimlanes, live). Runs in the foreground.
# Override the port with `make boardview BOARDVIEW_PORT=9000`.
BOARDVIEW_PORT ?= 8765
.PHONY: boardview
boardview:
	python3 scripts/boardview --port $(BOARDVIEW_PORT)

%:
	$(MAKE) -C src $@
