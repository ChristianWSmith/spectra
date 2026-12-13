package store

import (
	"database/sql"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestCareerPoolRefusesOnlyForATouchedStaleStamp pins the no-mixed-pool
// doctrine per derivation: a career metric's pool refuses while one ready
// pool match has a stale stamp for a derivation the metric TOUCHES, and does
// not refuse for a stale stamp of a derivation it does not touch.
func TestCareerPoolRefusesOnlyForATouchedStaleStamp(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	loadouts := models.DefaultBuyLoadouts()
	if _, _, err := s.setConfigT(cfg, loadouts); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	live := testFingerprints(cfg, loadouts)
	const steam = "76561198000000001"
	pool := []int64{seedReadyMatch(t, s, "pool-a"), seedReadyMatch(t, s, "pool-b")}
	for _, id := range pool {
		if _, err := s.db.Exec(`INSERT INTO players (match_id, steam_id, name, side) VALUES (?, ?, 'p', 'T')`, id, steam); err != nil {
			t.Fatalf("insert player: %v", err)
		}
		stampMatchAt(t, s, id, live)
	}
	scope := RawScope{SteamID: steam}
	touched := []string{"trade_kill_tags", "players"} // produced by TradeOpps

	pending := func(t *testing.T, touched []string) bool {
		t.Helper()
		got, err := s.AnalysisPending(touched, scope)
		if err != nil {
			t.Fatalf("AnalysisPending: %v", err)
		}
		return got
	}
	if pending(t, touched) {
		t.Fatal("a pool with every stamp current refuses")
	}

	// One pool match goes stale for TradeOpps: the touched metric refuses.
	stale := map[string]string{}
	for k, v := range live {
		stale[k] = v
	}
	stale["TradeOpps"] = "stale-tradeopps"
	if err := s.WriteDerivation(pool[1], "TradeOpps", stale["TradeOpps"], func(*sql.Tx) error { return nil }); err != nil {
		t.Fatalf("WriteDerivation: %v", err)
	}
	if !pending(t, touched) {
		t.Error("a touched derivation's stale stamp in the pool did not refuse the career pool")
	}

	// Restore it, then make a DIFFERENT derivation stale (Utility, which the
	// trade metric does not touch): the pool does not refuse.
	if err := s.WriteDerivation(pool[1], "TradeOpps", live["TradeOpps"], func(*sql.Tx) error { return nil }); err != nil {
		t.Fatalf("WriteDerivation: %v", err)
	}
	if err := s.WriteDerivation(pool[1], "Utility", "stale-utility", func(*sql.Tx) error { return nil }); err != nil {
		t.Fatalf("WriteDerivation: %v", err)
	}
	if pending(t, touched) {
		t.Error("an untouched derivation's stale stamp refused the career pool")
	}
}
