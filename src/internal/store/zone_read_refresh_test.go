package store

// The statement-level staleness check the console and component reads share
// (store.RefreshZoneLinksForRead): which statements ask for a linkage
// refresh, and which matches they name.

import (
	"errors"
	"slices"
	"testing"
)

// TestRefreshZoneLinksForRead pins the statement-level staleness check the two
// parameterless read paths share (the SQL console's Run and a component's
// query(sql)): a statement that reads the zone-event linkages refreshes
// exactly the matches its own filter names, every other statement refreshes
// nothing, and a refresh failure is reported instead of serving stale rows.
func TestRefreshZoneLinksForRead(t *testing.T) {
	s := openMem(t)
	var refreshed []int64
	s.SetZoneLinkRefresh(func(matchID int64) error {
		refreshed = append(refreshed, matchID)
		return nil
	})
	cases := []struct {
		name string
		stmt string
		want []int64
	}{
		{"a match filter", `SELECT zone FROM event_zones WHERE match_id = 42`, []int64{42}},
		{"the throw log's shape: join on the row, filter on the match",
			`SELECT tz.zone FROM utility_events u LEFT JOIN event_zones tz ON tz.match_id = u.match_id AND tz.role = 'throw' WHERE u.match_id = 42`,
			[]int64{42}},
		// The idiomatic join shape: the filter compares the matches table's
		// own primary key through its alias, never the words `match_id`.
		{"a join filtered on the matches primary key",
			`SELECT z.zone FROM event_zones z JOIN matches m ON m.id = z.match_id WHERE m.id = 42`,
			[]int64{42}},
		{"the matches table qualified by its own name",
			`SELECT z.zone FROM event_zones z JOIN matches ON matches.id = z.match_id WHERE matches.id = 7`,
			[]int64{7}},
		{"a bare id with matches in the FROM list",
			`SELECT z.zone FROM matches, event_zones z WHERE id = 5`,
			[]int64{5}},
		{"an in list, deduplicated", `SELECT zone FROM event_zones WHERE match_id IN (7, 9, 7)`, []int64{7, 9}},
		{"a quoted table name", `SELECT zone FROM "event_zones" WHERE match_id = 3`, []int64{3}},
		{"a library-wide read", `SELECT zone FROM event_zones`, nil},
		{"column to column", `SELECT tz.zone FROM events e JOIN event_zones tz ON tz.match_id = e.match_id`, nil},
		{"another table", `SELECT kind FROM events WHERE match_id = 42`, nil},
		{"the table name as data", `SELECT 'event_zones' FROM events WHERE match_id = 42`, nil},
		{"text the lexer cannot read", `SELECT zone FROM event_zones WHERE '`, nil},
		// KNOWN MISSES, deliberate: detection is token-level (no SQL parsing),
		// so a filter the tokens cannot read names no match and the read takes
		// the linkages as stored. Each row pins one shape that stays unseen —
		// a future change to any of these is a change to this limitation.
		{"a BETWEEN range", `SELECT zone FROM event_zones WHERE match_id BETWEEN 40 AND 44`, nil},
		{"an inequality", `SELECT zone FROM event_zones WHERE match_id <> 42`, nil},
		{"an equality to a subquery", `SELECT zone FROM event_zones WHERE match_id = (SELECT 42)`, nil},
		{"a parenthesized column", `SELECT zone FROM event_zones WHERE (match_id) = 42`, nil},
		{"a fractional literal", `SELECT zone FROM event_zones WHERE match_id = 5.0`, nil},
		{"a signed literal", `SELECT zone FROM event_zones WHERE match_id = +5`, nil},
	}
	for _, tc := range cases {
		refreshed = nil
		if err := s.RefreshZoneLinksForRead(tc.stmt); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if !slices.Equal(refreshed, tc.want) {
			t.Errorf("%s: refreshed %v, want %v", tc.name, refreshed, tc.want)
		}
	}
	s.SetZoneLinkRefresh(func(int64) error { return errors.New("relink failed") })
	if err := s.RefreshZoneLinksForRead(`SELECT zone FROM event_zones WHERE match_id = 5`); err == nil {
		t.Error("a refresh failure was swallowed")
	}
}
