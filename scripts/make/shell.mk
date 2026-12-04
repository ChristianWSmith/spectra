# POSIX shell for the make recipes - included by the repo-root Makefile
# (as scripts/make/shell.mk) and by src/Makefile (as ../scripts/make/shell.mk),
# each from its own working directory.
#
# Every recipe in these Makefiles is POSIX sh (case, command -v, set -eu, ...).
# On Linux nothing changes here: make already runs recipes through /bin/sh,
# and the only thing this file contributes there is PATH_SEP (":").
#
# On Windows GNU Make runs recipes through cmd.exe, which cannot execute
# them, so SHELL is pointed at a POSIX shell instead. Git for Windows ships
# one at <Git>/usr/bin/sh.exe together with the coreutils the recipes call
# (head, tr, grep, rm, mkdir, ...); an sh.exe already on PATH works just as
# well - make resolves that case by itself once SHELL says sh.exe.
ifeq ($(OS),Windows_NT)

# The probes below are cmd syntax (where, if exist), so pin the shell used
# for $(shell) to cmd.exe first: it exists on every Windows box, and pinning
# keeps the probes working even when sh.exe is on PATH (which would
# otherwise hand $(shell) a POSIX shell that does not understand them).
SHELL := $(SystemRoot)\System32\cmd.exe

# Is sh.exe already on PATH? Truthiness only: `where` may return several
# hits and a path may contain spaces, which make's word functions would
# split - never use this value as a path.
WIN_SH_ON_PATH := $(filter %.exe,$(shell where sh.exe 2>nul))

# Standard install locations, first hit wins. Each probe is cmd-only syntax
# (valid because $(shell) is pinned to cmd.exe above); `cd` prints the
# directory unquoted even when it holds spaces or parentheses.
ifeq ($(WIN_SH_ON_PATH),)
WIN_SH_BIN := $(shell if exist "C:\Program Files\Git\usr\bin\sh.exe" cd /d "C:\Program Files\Git\usr\bin" && cd)
endif
ifeq ($(WIN_SH_BIN),)
WIN_SH_BIN := $(shell if exist "$(ProgramFiles)\Git\usr\bin\sh.exe" cd /d "$(ProgramFiles)\Git\usr\bin" && cd)
endif
ifeq ($(WIN_SH_BIN),)
WIN_SH_BIN := $(shell if exist "$(LOCALAPPDATA)\Programs\Git\usr\bin\sh.exe" cd /d "$(LOCALAPPDATA)\Programs\Git\usr\bin" && cd)
endif
ifeq ($(WIN_SH_BIN),)
WIN_SH_BIN := $(shell if exist "C:\cygwin64\bin\sh.exe" cd /d "C:\cygwin64\bin" && cd)
endif

ifneq ($(WIN_SH_BIN),)
# Found outside PATH: run recipes with it and put its coreutils on PATH.
SHELL := $(WIN_SH_BIN)\sh.exe
export PATH := $(WIN_SH_BIN);$(PATH)
else ifeq ($(WIN_SH_ON_PATH),)
$(error no POSIX shell found: these Makefiles run POSIX-sh recipes that cmd.exe cannot execute. Install Git for Windows (https://git-scm.com/download/win) or put a POSIX sh.exe on PATH)
else
# sh.exe is on PATH but not in a standard location: make finds it there.
SHELL := sh.exe
endif

# ';' joins PATH entries on Windows; the shared PATH line in src/Makefile
# joins with PATH_SEP so Linux keeps its ':'.
PATH_SEP := ;

else

PATH_SEP := :

endif
