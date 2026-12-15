package metrics

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// saveCombatMatch stores one extracted-match fixture under a fresh
// match row, ready for the sweep.
func saveCombatMatch(t *testing.T, st *store.Store, sha string, em *models.ExtractedMatch) int64 {
	t.Helper()
	em.Match.Path = "/d/" + sha + ".dem"
	em.Match.SHA256 = sha
	if em.Match.ExtractedAt.IsZero() {
		em.Match.ExtractedAt = time.Now()
	}
	id, err := st.CreateMatchRow(em.Match.Path, sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// The import pipeline marks a match ready after its analyze stage; the sweep counts only ready matches.
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	return id
}

// combatStore opens a file-backed store for the combat corpus fixtures.
func combatStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "combat-equiv.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// seedCombatKillCredit writes the match's kill_credit rows the way ingest does
// (analytics.KillCredit over the fixture's events and round sides). The
// builtin metrics read the credited kill, so a fixture that saves kill
// events must credit them.
func seedCombatKillCredit(t *testing.T, st *store.Store, matchID int64, em *models.ExtractedMatch) {
	t.Helper()
	sides := map[int]map[string]string{}
	for _, rs := range em.RoundSides {
		if sides[rs.Round] == nil {
			sides[rs.Round] = map[string]string{}
		}
		sides[rs.Round][rs.SteamID] = rs.Side
	}
	credits := analytics.KillCredit(em.Events, sides)
	if err := st.WriteDerivation(matchID, "KillCredit", "seed", func(tx *sql.Tx) error { return store.ReplaceKillCreditTx(tx, matchID, credits) }); err != nil {
		t.Fatalf("ReplaceKillCredit: %v", err)
	}
	if err := st.WriteDerivation(matchID, "DamageCredit", "seed", func(tx *sql.Tx) error {
		return store.ReplaceDamageCreditTx(tx, matchID, analytics.DamageCredit(em.Events, sides, credits))
	}); err != nil {
		t.Fatalf("ReplaceDamageCredit: %v", err)
	}
}

// characterizationFixture is the characterized combat corpus: alice
// deals 110 damage to bob — 60 on the kill's tick, 40 on a later tick —
// plus 10 same-side damage on carl (stamped SameSide, gated OUT by the
// enemy rule since wave B).
func characterizationFixture(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st := combatStore(t)
	em := &models.ExtractedMatch{
		Match: models.Match{Map: "de_dust2", TickRate: 64},
		Players: []models.Player{
			{SteamID: "100", Name: "alice", Side: "ct"},
			{SteamID: "200", Name: "bob", Side: "t"},
			{SteamID: "300", Name: "carl", Side: "ct"},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "100", Name: "alice", Side: "ct"},
			{SteamID: "200", Name: "bob", Side: "t"},
		},
		Events: []models.Event{
			{Seq: 0, Tick: 10, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200"},
			{Seq: 1, Tick: 10, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200", Dmg: 60},
			{Seq: 2, Tick: 20, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200", Dmg: 40},
			// Same-side damage (alice ct → carl ct): the row stays in
			// events (the feed records what happened) but is STAMPED
			// SameSide — the enemy gate drops it (owner ruling
			// 2026-11-17).
			{Seq: 3, Tick: 30, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "300", Dmg: 10},
		},
	}
	// The same-side gate is a per-round side join over
	// round_player_sides (S09). carl (ct) shares alice's side in
	// round 1, so his damage is gated out exactly as the SameSide
	// stamp gated it.
	em.RoundSides = []models.RoundPlayerSide{
		{Round: 1, SteamID: "100", Side: "ct"},
		{Round: 1, SteamID: "200", Side: "t"},
		{Round: 1, SteamID: "300", Side: "ct"},
	}
	id := saveCombatMatch(t, st, "combat-equiv-a", em)
	seedCombatKillCredit(t, st, id, em)
	// The fixture match stands in for a completed import (the analyze stage's
	// stamp), so an analysis-dependent match metric reads fresh instead of
	// behind.
	stampMatchAnalyzed(t, st, id)
	return st, id
}
