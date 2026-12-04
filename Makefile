# Repo-root forwarder: the Wails/Go project lives in src/ (see AGENTS.md).
# Any target is forwarded to src/Makefile; command-line vars (ARGS=… etc.)
# and -s/-j propagate automatically via MAKEFLAGS.
#
# Windows: the recipes are POSIX sh, so this locates a shell to run them
# with (Git for Windows' bundled sh.exe + coreutils, or an sh.exe already
# on PATH) — see scripts/make/shell.mk. No-op on Linux.
include scripts/make/shell.mk

.DEFAULT_GOAL := deps

# Points .git/hooks/pre-push at scripts/git-hooks/pre-push: the Git LFS hook
# still runs first, then the push-to-main gate (make -C src test-full).
# Safe to re-run. Hooks live in .git, so each clone runs this once.
.PHONY: install-hooks
install-hooks:
	@hook=$$(git rev-parse --git-path hooks/pre-push) && \
	mkdir -p "$$(dirname "$$hook")" && \
	printf '#!/bin/sh\nexec "%s/scripts/git-hooks/pre-push" "$$@"\n' "$(CURDIR)" > "$$hook" && \
	chmod +x "$$hook" "$(CURDIR)/scripts/git-hooks/pre-push" && \
	echo "installed $$hook -> scripts/git-hooks/pre-push"

%:
	$(MAKE) -C src $@
