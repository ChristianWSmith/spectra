package store

import "testing"

// TestGetProfileClutchesOrdersAcrossMatches seeds three extracted matches
// with the clutch fixture (A: one 1v2 won; B: one 1v1 lost) plus one
// unextracted match that must not count. Match order is patch ascending
// with the unknown patch (0) last, then extracted_at: the 1.0.0 match
// imported first, then the later 1.0.0 match, then the unknown-patch match.
func TestGetProfileClutchesOrdersAcrossMatches(t *testing.T) {
	s := openMem(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	mk := func(path string, patch int, extracted string) int64 {
		t.Helper()
		id, err := s.CreateMatchRow(path, "sha-"+path, 0)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		seedClutchFixture(t, s, id)
		exec(`INSERT INTO player_stats (match_id, steam_id) VALUES (?, 'A'), (?, 'B')`, id, id)
		if extracted == "" {
			exec(`UPDATE matches SET patch_version = ?, extracted_at = NULL WHERE id = ?`, patch, id)
		} else {
			exec(`UPDATE matches SET patch_version = ?, extracted_at = ? WHERE id = ?`, patch, extracted, id)
		}
		return id
	}
	late := mk("late-1-0", 10000, "2026-03-05 10:00:00")
	early := mk("early-1-0", 10000, "2026-02-01 09:00:00")
	unknown := mk("unknown-patch", 0, "2026-01-02 08:00:00")
	unextracted := mk("unextracted", 10000, "")

	got, err := s.GetProfileClutches("A")
	if err != nil {
		t.Fatalf("GetProfileClutches: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("GetProfileClutches(A) = %+v, want 3 rows (one per extracted match)", got)
	}
	wantIDs := []int64{early, late, unknown}
	for i, c := range got {
		if c.MatchID != wantIDs[i] || c.SteamID != "A" || c.Size != 2 || c.Round != 1 || !c.Won ||
			c.StartTick != 200 || c.EndTick != 400 || c.Name != "Alice" || c.KillTicks != "[300,400]" {
			t.Errorf("row %d = %+v, want the A 1v2 won clutch of match %d", i, c, wantIDs[i])
		}
	}
	if got[0].Date != "2026-02-01" || got[2].Date != "2026-01-02" {
		t.Errorf("dates = %q, %q, want the import days 2026-02-01 and 2026-01-02", got[0].Date, got[2].Date)
	}
	for _, c := range got {
		if c.MatchID == unextracted {
			t.Errorf("unextracted match %d must not appear", unextracted)
		}
	}

	b, err := s.GetProfileClutches("B")
	if err != nil {
		t.Fatalf("GetProfileClutches B: %v", err)
	}
	if len(b) != 3 || b[0].Size != 1 || b[0].Won || b[0].StartTick != 300 || b[0].HPLeft != 0 {
		t.Errorf("GetProfileClutches(B) = %+v, want three 1v1 lost clutches from tick 300", b)
	}

	none, err := s.GetProfileClutches("Z")
	if err != nil {
		t.Fatalf("GetProfileClutches Z: %v", err)
	}
	if none == nil || len(none) != 0 {
		t.Errorf("GetProfileClutches(Z) = %#v, want an empty non-nil list", none)
	}
}
