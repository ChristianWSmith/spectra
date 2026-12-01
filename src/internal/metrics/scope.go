package metrics

import (
	"errors"
	"strconv"
)

// The scope vocabulary (owner ruling, 2026-11-28). A live scope carries five
// binds. 'all' is always "no filter". The frontend's profile-scope parser
// (src/frontend/src/lib/profilescope.js) reads the same grammar.
//
//	:window    a positive integer N, the N most recent matches, or 'all' (no
//	           window). Decimal digits only, no sign, no leading zero, at most
//	           MaxWindow. Durations such as '30m' are refused.
//	:map       'all' (no map filter) or a map name such as 'de_mirage'.
//	:side      'all' (no side filter), 't' or 'ct'.
//	:baseline  the comparison set, one of:
//	             'all_other' every match outside the window.
//	             'previous'  the window before it, the same length N. Needs a
//	                         window count (refused with 'all').
//	             'same_map'  matches on the scope's map, outside the window.
//	                         Needs a map (refused with 'all').
//	             'none'      no comparison set.
//
// The window is the N most recent matches in the existing match order: patch,
// then import time, then id. The engine checks each value against this grammar
// and passes it to the statement as text. The statement decides what the
// window and baseline select, so a statement reads them in SQL, for example
// `CAST(:window AS INTEGER)` for N and `:baseline = 'none'`. The save path
// never supplies these binds (see allRawBinds).
const WindowAll = "all"

// MaxWindow is the largest window count either parser accepts.
const MaxWindow = 1<<31 - 1

// Baseline values of the :baseline bind.
const (
	BaselineAllOther = "all_other"
	BaselinePrevious = "previous"
	BaselineSameMap  = "same_map"
	BaselineNone     = "none"
)

var errWindowGrammar = errors.New("window must be a positive number of matches, or all")

// ParseWindow checks a window value against the grammar and returns it
// unchanged. Anything else is refused, including durations and '0'.
func ParseWindow(s string) (string, error) {
	if s == WindowAll {
		return s, nil
	}
	if s == "" || s[0] == '0' {
		return "", errWindowGrammar
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return "", errWindowGrammar
		}
	}
	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil || n < 1 {
		return "", errWindowGrammar
	}
	return s, nil
}

// ParseBaseline checks a baseline value against the four values.
func ParseBaseline(s string) (string, error) {
	switch s {
	case BaselineAllOther, BaselinePrevious, BaselineSameMap, BaselineNone:
		return s, nil
	}
	return "", errors.New("baseline must be all_other, previous, same_map or none")
}

// checkLiveScopeBinds validates the window and baseline of a live scope and
// the two combinations that have no set to select: 'previous' with no window
// count and 'same_map' with no map.
func checkLiveScopeBinds(scope LiveScope) error {
	window, err := ParseWindow(scope.Window)
	if err != nil {
		return err
	}
	baseline, err := ParseBaseline(scope.Baseline)
	if err != nil {
		return err
	}
	if baseline == BaselinePrevious && window == WindowAll {
		return errors.New("baseline previous needs a window count; it can't follow all")
	}
	if baseline == BaselineSameMap && scope.Map == "all" {
		return errors.New("baseline same_map needs a map; it can't follow map all")
	}
	return nil
}

// LiveScope is the scope of one profile read: a player (SteamID) under one
// window, map, side and baseline. Window, Map, Side and Baseline are always
// supplied, so each must be set: the read refuses a window or baseline outside
// the grammar above and never invents a default. Map 'all' means no map filter.
type LiveScope struct {
	SteamID  string
	MatchID  int64
	Window   string
	Map      string
	Side     string
	Baseline string
}
