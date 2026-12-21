package data

import (
	"fmt"
	"os"
	"path/filepath"
)

// PersonalAllowEnv is the explicit opt-in that lets a checkout run write to
// the personal data root. src/Makefile sets it for PERSONAL=1 runs (which
// deliberately use the standard XDG default); nothing else should set it.
const PersonalAllowEnv = "SPECTRA_ALLOW_PERSONAL_CHECKOUT"

// PersonalRoot returns the default personal data root
// (~/.local/share/spectra), the directory a raw run with XDG_DATA_HOME unset
// would write to. It ignores XDG_DATA_HOME on purpose.
func PersonalRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", appName), nil
}

// devWriteRefusal is the pure checkout-only guard decision. A raw run from
// inside a git checkout must not write to the personal root: it is refused
// when XDG_DATA_HOME is unset, or when it resolves to the personal root.
// Any other combination (the installed app, or a checkout run with a
// non-default XDG_DATA_HOME) is allowed.
func devWriteRefusal(inCheckout, xdgSet bool, resolvedRoot, personalRoot string) error {
	if !inCheckout {
		return nil
	}
	if xdgSet && filepath.Clean(resolvedRoot) != filepath.Clean(personalRoot) {
		return nil
	}
	return fmt.Errorf(
		"refusing to write dev data to the personal data folder %s: this binary runs from a git checkout and XDG_DATA_HOME is unset or points there; run through make (it sets XDG_DATA_HOME for the dev instance; use PERSONAL=1 for the personal install) or set XDG_DATA_HOME to a non-default directory",
		filepath.Clean(personalRoot))
}

// hasGitEntry reports whether dir itself contains a .git entry (a directory
// in a normal clone, a file in a linked worktree).
func hasGitEntry(dir string) bool {
	// A home folder that is itself a dotfiles repo is not a dev checkout; the
	// installed app run from there must still reach its own data root.
	if home, err := os.UserHomeDir(); err == nil && filepath.Clean(dir) == filepath.Clean(home) {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// inGitCheckoutAbove reports whether dir or any of its ancestors holds a
// .git entry.
func inGitCheckoutAbove(dir string) bool {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if hasGitEntry(d) {
			return true
		}
		if parent := filepath.Dir(d); parent == d {
			return false
		}
	}
}

// GuardDevRun refuses a raw dev run that would write to the personal data
// root. It is called once at startup, before any store, import or extract
// path touches the data root. A run counts as a checkout run when the working
// directory contains a .git entry, or when the executable lives inside a
// checkout tree. Set PersonalAllowEnv to bypass the guard deliberately.
func GuardDevRun() error {
	if os.Getenv(PersonalAllowEnv) != "" {
		return nil
	}
	cwd, _ := os.Getwd()
	inCheckout := cwd != "" && hasGitEntry(cwd)
	if !inCheckout {
		if exe, err := os.Executable(); err == nil {
			if resolved, err := filepath.EvalSymlinks(exe); err == nil {
				exe = resolved
			}
			inCheckout = inGitCheckoutAbove(filepath.Dir(exe))
		}
	}
	personal, err := PersonalRoot()
	if err != nil {
		return nil
	}
	xdgSet := os.Getenv("XDG_DATA_HOME") != ""
	return devWriteRefusal(inCheckout, xdgSet, RootDir(), personal)
}
