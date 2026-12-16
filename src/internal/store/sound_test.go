package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// readSoundRowsForTest reads one match's sound_events rows in (tick, rowid)
// order with raw SQL: the table's own read order, without a store read
// method (the store has no production sound read; replay reads the sidecar).
func readSoundRowsForTest(t *testing.T, s *Store, matchID int64) []models.SoundEvent {
	t.Helper()
	// Raw read: settle the ackOnly saves that fed it (admit.go).
	settlePendingOps(t, s)
	rows, err := s.db.Query(`SELECT `+soundEventsCols+` FROM sound_events WHERE match_id = ? ORDER BY tick, rowid`, matchID)
	if err != nil {
		t.Fatalf("query sound_events: %v", err)
	}
	defer rows.Close()
	var out []models.SoundEvent
	for rows.Next() {
		var se models.SoundEvent
		if err := rows.Scan(&se.Tick, &se.Round, &se.SteamID, &se.Kind, &se.Material, &se.TeamPrefix, &se.SOSName); err != nil {
			t.Fatalf("scan sound_events: %v", err)
		}
		se.MatchID = matchID
		out = append(out, se)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("sound_events rows: %v", err)
	}
	return out
}

// TestSoundEventsSaveAndRead pins the sound_events persistence contract
// (extract.sos.go writes, the replay sidecar reads): SaveExtracted's batch
// insert roundtrips every column, the table reads back in tick order, a
// reprocess (second SaveExtracted) replaces the rows instead of appending,
// and DeleteMatchData clears them with the rest of the children.
func TestSoundEventsSaveAndRead(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/sound.dem", "sha-sound-read", time.Now())

	em := testExtracted("sha-sound-read", time.Now())
	em.SoundEvents = []models.SoundEvent{
		{Tick: 300, Round: 2, SteamID: "100", Kind: models.SoundStep, Material: "Gravel", TeamPrefix: "ct", SOSName: "CT_Gravel.StepLeft"},
		{Tick: 100, Round: 1, SteamID: "200", Kind: models.SoundLand, Material: "Concrete", TeamPrefix: "", SOSName: "Land_Concrete.StepLeft"},
		{Tick: 200, Round: 1, SteamID: "100", Kind: models.SoundJump, TeamPrefix: "ct", SOSName: "Gear.JumpLand.CT"},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}

	all := readSoundRowsForTest(t, s, id)
	if len(all) != 3 {
		t.Fatalf("rows = %d, want 3", len(all))
	}
	wantTicks := []int{100, 200, 300}
	for i, se := range all {
		if se.Tick != wantTicks[i] {
			t.Errorf("row %d tick = %d, want %d (tick order)", i, se.Tick, wantTicks[i])
		}
		if se.MatchID != id {
			t.Errorf("row %d matchId = %d, want %d", i, se.MatchID, id)
		}
	}
	// Full-column roundtrip on the first row.
	if all[0].SteamID != "200" || all[0].Kind != models.SoundLand ||
		all[0].Material != "Concrete" || all[0].SOSName != "Land_Concrete.StepLeft" || all[0].Round != 1 {
		t.Errorf("row 0 = %+v", all[0])
	}
	// A jump carries no material (the name spells none) — "" is stored, not
	// a fabricated token.
	if all[1].Material != "" || all[1].TeamPrefix != "ct" {
		t.Errorf("jump row material/team = %q/%q, want empty material", all[1].Material, all[1].TeamPrefix)
	}

	// A second SaveExtracted REPLACES the rows (childTables delete-first).
	// Its payload is its own: the first save's op may still be queued, so
	// the copy keeps that payload untouched (ackOnly, admit.go).
	em2 := *em
	em2.SoundEvents = em.SoundEvents[:1]
	if err := s.SaveExtracted(id, &em2); err != nil {
		t.Fatalf("SaveExtracted (2nd): %v", err)
	}
	after := readSoundRowsForTest(t, s, id)
	if len(after) != 1 || after[0].Tick != 300 {
		t.Errorf("after reprocess = %+v, want only the kept row", after)
	}
	// DeleteMatchData clears the rows with the rest of the children.
	if err := s.DeleteMatchData(id); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if rows := readSoundRowsForTest(t, s, id); len(rows) != 0 {
		t.Errorf("after delete = %d rows; want 0", len(rows))
	}
}

// TestSoundEventsPresenceOptional pins the optional-read contract: a match
// with no sound rows yields no rows. NUL bytes in a name are scrubbed like
// every other bound string (demo-sourced text can carry them).
func TestSoundEventsPresenceOptional(t *testing.T) {
	s := openMem(t)

	if rows := readSoundRowsForTest(t, s, 4242); len(rows) != 0 {
		t.Errorf("unknown match rows = %d; want empty", len(rows))
	}

	id := saveTestMatch(t, s, "/d/sound2.dem", "sha-sound-presence", time.Now())
	em := testExtracted("sha-sound-presence", time.Now())
	em.SoundEvents = []models.SoundEvent{
		{Tick: 10, Round: 1, SteamID: "100", Kind: models.SoundStep, Material: "Gravel\x00dust", TeamPrefix: "ct", SOSName: "CT_Gravel\x00. StepLeft"},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	got := readSoundRowsForTest(t, s, id)
	if len(got) != 1 {
		t.Fatalf("rows = %d", len(got))
	}
	if got[0].Material != "Graveldust" || got[0].SOSName != "CT_Gravel. StepLeft" {
		t.Errorf("NUL scrub failed: material=%q sos=%q", got[0].Material, got[0].SOSName)
	}
}
