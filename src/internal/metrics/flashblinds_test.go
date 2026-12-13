package metrics

import (
	"database/sql"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// storeFlashBlinds writes a fixture match's utility_flash_blinds rows the way analyze
// does: the ONE pairing rule (analytics.PairFlashes) over the fixture's own flash
// utility_events rows (seq is the stored seq) and its blind events. Fixtures that
// insert utility_events by hand call it after seeding so the flash metrics read pairs.
func storeFlashBlinds(t *testing.T, st *store.Store, path string, matchID int64, tickRate float64) {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open fixture conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	var dets, blinds []models.Event
	rows, err := db.Query(`SELECT seq, tick, round, thrower FROM utility_events WHERE match_id = ? AND kind = 'flash'`, matchID)
	if err != nil {
		t.Fatalf("read flashes: %v", err)
	}
	for rows.Next() {
		var e models.Event
		e.Kind = models.EventGrenade
		if err := rows.Scan(&e.Seq, &e.Tick, &e.Round, &e.Attacker); err != nil {
			t.Fatalf("scan flash: %v", err)
		}
		dets = append(dets, e)
	}
	_ = rows.Close()
	rows, err = db.Query(`SELECT seq, tick, round, COALESCE(attacker, ''), COALESCE(victim, ''), COALESCE(detail_json, '') FROM events WHERE match_id = ? AND kind = 'blind'`, matchID)
	if err != nil {
		t.Fatalf("read blinds: %v", err)
	}
	details := map[int]string{}
	for rows.Next() {
		var e models.Event
		var det string
		e.Kind = models.EventBlind
		if err := rows.Scan(&e.Seq, &e.Tick, &e.Round, &e.Attacker, &e.Victim, &det); err != nil {
			t.Fatalf("scan blind: %v", err)
		}
		details[e.Seq] = det
		blinds = append(blinds, e)
	}
	_ = rows.Close()
	pairs := analytics.PairFlashes(dets, blinds, details, analytics.Config{TickRate: tickRate})
	// The blind rule over the live events and round sides analyze reads.
	evRows, err := st.GetEvents(models.EventFilter{MatchID: matchID, Limit: store.MaxEventLimit})
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	var evs []models.Event
	for _, r := range evRows {
		if !r.PostMatch {
			evs = append(evs, models.EventFromRow(r))
		}
	}
	sides, err := st.GetRoundPlayerSides(matchID)
	if err != nil {
		t.Fatalf("read sides: %v", err)
	}
	pairs = analytics.ApplyBlindRule(pairs, evs, sides, analytics.Config{TickRate: tickRate, BlindFloorMS: thresholds.UtilBlindFloorMS})
	if err := st.ReplaceFlashBlinds(matchID, pairs); err != nil {
		t.Fatalf("ReplaceFlashBlinds: %v", err)
	}
}
