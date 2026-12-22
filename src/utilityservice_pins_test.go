package main

import (
	"context"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// seedUtilityMatch saves one match with two grenade throws by the same thrower: a smoke at tick
// 100 (seq 1) and a molotov at tick 200 (seq 2), each carrying its facing. It returns the match id.
func seedUtilityMatch(t *testing.T, st *store.Store, sha string) int64 {
	t.Helper()
	const thrower = "100"
	em := &models.ExtractedMatch{
		Match: models.Match{
			Path: "/d/" + sha + ".dem", SHA256: sha, Size: 1,
			Map: "de_mirage", TickRate: 64, DurationTicks: 1000, Frames: 100,
			PlaybackTimeS: 15.625, RealRounds: 1, ExtractedAt: time.Now(), ParseMS: 1,
		},
		Players: []models.Player{
			{SteamID: thrower, Name: "a", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "b", Side: "t", FinalStatePresent: true},
		},
		Rounds: []models.Round{{Number: 1, Winner: "ct", StartTick: 0, EndTick: 1000}},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: thrower, Side: "ct"},
			{Round: 1, SteamID: "200", Side: "t"},
		},
		Events: []models.Event{
			{Seq: 1, Tick: 100, Round: 1, Kind: models.EventGrenadeThrow, Attacker: thrower, Weapon: "Smoke Grenade",
				DetailJSON: `{"pos":[10,20,0],"ang":[-5,90]}`},
			{Seq: 2, Tick: 200, Round: 1, Kind: models.EventGrenadeThrow, Attacker: thrower, Weapon: "Molotov",
				DetailJSON: `{"pos":[30,40,0],"ang":[0,180]}`},
		},
	}
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle the match: %v", err)
	}
	return id
}

// TestUtilityServicePinRoundTrip: a pin made through the service lists under its kind tab and
// under every-kind, and an unpin of the same triple removes it from both.
func TestUtilityServicePinRoundTrip(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &UtilityService{st: st}
	id := seedUtilityMatch(t, st, "util-roundtrip")

	if err := svc.PinUtility(id, 100, "100", "smoke"); err != nil {
		t.Fatalf("PinUtility: %v", err)
	}
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle the pin: %v", err)
	}
	all, err := svc.ListUtilityPins("")
	if err != nil {
		t.Fatalf("ListUtilityPins(all): %v", err)
	}
	if len(all) != 1 || all[0].MatchID != id || all[0].ThrowTick != 100 ||
		all[0].Thrower != "100" || all[0].Kind != "smoke" || all[0].Map != "de_mirage" {
		t.Fatalf("pins after pin = %+v, want the one smoke pin", all)
	}
	if all[0].State != models.UtilityPinCurrent {
		t.Errorf("state = %q, want %q", all[0].State, models.UtilityPinCurrent)
	}
	if len(all[0].Pos) != 3 || all[0].Pos[0] != 10 || len(all[0].Ang) != 2 || all[0].Ang[1] != 90 {
		t.Errorf("pos/ang = %v / %v, want the throw's stored facing", all[0].Pos, all[0].Ang)
	}

	if err := svc.UnpinUtility(id, 100, "100", "smoke"); err != nil {
		t.Fatalf("UnpinUtility: %v", err)
	}
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle the unpin: %v", err)
	}
	after, err := svc.ListUtilityPins("")
	if err != nil {
		t.Fatalf("ListUtilityPins after unpin: %v", err)
	}
	if len(after) != 0 {
		t.Errorf("pins after unpin = %+v, want none", after)
	}
	if err := svc.UnpinUtility(id, 100, "100", "smoke"); err == nil {
		t.Error("second UnpinUtility of the same throw: want a not-found refusal")
	}
}

// TestUtilityServiceListKindFilter: the "fire" tab lists the molotov (and incendiary) pins only,
// a single kind tab lists its own kind only, "" lists every kind, and an unknown tab is refused.
func TestUtilityServiceListKindFilter(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &UtilityService{st: st}
	id := seedUtilityMatch(t, st, "util-kinds")

	if err := svc.PinUtility(id, 100, "100", "smoke"); err != nil {
		t.Fatalf("pin smoke: %v", err)
	}
	if err := svc.PinUtility(id, 200, "100", "molotov"); err != nil {
		t.Fatalf("pin molotov: %v", err)
	}
	if err := st.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle the pins: %v", err)
	}

	cases := []struct {
		kind string
		want []string
	}{
		{"", []string{"molotov", "smoke"}},
		{"fire", []string{"molotov"}},
		{"smoke", []string{"smoke"}},
		{"flash", nil},
	}
	for _, c := range cases {
		rows, err := svc.ListUtilityPins(c.kind)
		if err != nil {
			t.Fatalf("ListUtilityPins(%q): %v", c.kind, err)
		}
		if len(rows) != len(c.want) {
			t.Errorf("ListUtilityPins(%q) = %d rows, want %d (%v)", c.kind, len(rows), len(c.want), c.want)
			continue
		}
		// The list is newest pin first; the membership is what the tab filters, so compare sets.
		want := map[string]bool{}
		for _, k := range c.want {
			want[k] = true
		}
		for _, r := range rows {
			if !want[r.Kind] {
				t.Errorf("ListUtilityPins(%q) includes kind %q, want only %v", c.kind, r.Kind, c.want)
			}
		}
	}

	if _, err := svc.ListUtilityPins("bogus"); err == nil {
		t.Error("ListUtilityPins(\"bogus\"): want an unknown-tab refusal")
	}
}
