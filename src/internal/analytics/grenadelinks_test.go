package analytics

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestGrenadeLinksPairByProjectile: two same-kind throws by one player close in time link to
// their own detonations by projectile entity, not by the nearest throw.
func TestGrenadeLinksPairByProjectile(t *testing.T) {
	ents := []models.GrenadeEntity{
		{Seq: 1, Kind: models.EventGrenadeThrow, Tick: 100, Round: 1, Attacker: "a", Util: "flash", Entity: 7},
		{Seq: 2, Kind: models.EventGrenadeThrow, Tick: 102, Round: 1, Attacker: "a", Util: "flash", Entity: 8},
		{Seq: 3, Kind: models.EventGrenade, Tick: 150, Round: 1, Attacker: "a", Util: "flash", Entity: 7},
		{Seq: 4, Kind: models.EventGrenade, Tick: 160, Round: 1, Attacker: "a", Util: "flash", Entity: 8},
	}
	got := GrenadeLinks(ents, 30*64)
	want := []models.GrenadeLink{{ThrowSeq: 1, DetSeq: 3}, {ThrowSeq: 2, DetSeq: 4}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("links = %+v, want %+v", got, want)
	}
}

// TestGrenadeLinksBounds: an entity id that recurs in another round does not link across it, a
// detonation past the window has no throw, a row with no entity links to nothing, and a throw
// links at most one detonation.
func TestGrenadeLinksBounds(t *testing.T) {
	ents := []models.GrenadeEntity{
		{Seq: 1, Kind: models.EventGrenadeThrow, Tick: 100, Round: 1, Attacker: "a", Util: "smoke", Entity: 5},
		{Seq: 2, Kind: models.EventGrenade, Tick: 120, Round: 2, Attacker: "a", Util: "smoke", Entity: 5},
		{Seq: 3, Kind: models.EventGrenadeThrow, Tick: 200, Round: 2, Attacker: "a", Util: "smoke", Entity: 6},
		{Seq: 4, Kind: models.EventGrenade, Tick: 2500, Round: 2, Attacker: "a", Util: "smoke", Entity: 6},
		{Seq: 5, Kind: models.EventGrenadeThrow, Tick: 300, Round: 2, Attacker: "a", Util: "smoke", Entity: -1},
		{Seq: 6, Kind: models.EventGrenade, Tick: 310, Round: 2, Attacker: "a", Util: "smoke", Entity: -1},
		{Seq: 7, Kind: models.EventGrenade, Tick: 330, Round: 2, Attacker: "a", Util: "smoke", Entity: 5},
	}
	if got := GrenadeLinks(ents, 64*30); len(got) != 0 {
		t.Fatalf("links = %+v, want none (other round, out of window, no entity)", got)
	}
	twice := []models.GrenadeEntity{
		{Seq: 1, Kind: models.EventGrenadeThrow, Tick: 100, Round: 1, Attacker: "a", Util: "he", Entity: 9},
		{Seq: 2, Kind: models.EventGrenade, Tick: 110, Round: 1, Attacker: "a", Util: "he", Entity: 9},
		{Seq: 3, Kind: models.EventGrenade, Tick: 112, Round: 1, Attacker: "a", Util: "he", Entity: 9},
	}
	if got := GrenadeLinks(twice, 64*30); len(got) != 1 || got[0].DetSeq != 2 {
		t.Fatalf("links = %+v, want the one throw linked to the first detonation", got)
	}
}

// TestComputeWritesGrenadeLinks: the analyze stage writes the throw → detonation link of every
// grenade of the match (grenade_links), by the projectile entity, and a re-run rewrites the same rows.
func TestComputeWritesGrenadeLinks(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "links.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, _, err := setConfigFP(st, models.AnalysisConfig{TradeWindowS: 5, TradeOppDistance: 1000}, models.DefaultBuyLoadouts()); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	id, err := st.CreateMatchRow("/d/links.dem", "sha-grenade-links", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{Events: []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Flashbang", DetailJSON: `{"entity":7}`},
		{Tick: 102, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Flashbang", DetailJSON: `{"entity":8}`},
		{Tick: 150, Round: 1, Kind: models.EventGrenade, Attacker: "100", Weapon: "Flashbang", DetailJSON: `{"entity":7}`},
	}}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	for pass := 0; pass < 2; pass++ {
		if err := ComputeContextDeferCareer(context.Background(), st, id, Config{TickRate: 64}, nil); err != nil {
			t.Fatalf("ComputeContextDeferCareer (pass %d): %v", pass, err)
		}
		got, err := st.GrenadeLinksOf(id)
		if err != nil {
			t.Fatalf("GrenadeLinksOf: %v", err)
		}
		// seq 0 is the throw at 100 (entity 7), seq 2 the detonation at 150 (entity 7).
		if len(got) != 1 || got[0].ThrowSeq != 0 || got[0].DetSeq != 2 {
			t.Fatalf("pass %d: links = %+v, want throw seq 0 linked to detonation seq 2", pass, got)
		}
		// The stored utility row carries the linked throw's tick (100), the same pairing every reader sees.
		utils, _, err := st.GetUtility(id)
		if err != nil {
			t.Fatalf("GetUtility: %v", err)
		}
		if len(utils) != 1 || utils[0].Tick != 150 || utils[0].ThrowTick != 100 {
			t.Fatalf("pass %d: utility rows = %+v, want the detonation at 150 paired with the throw at 100", pass, utils)
		}
	}
}

// TestUtilityPairsByProjectileLink: two same-kind HE throws by one player 2 ticks apart, whose
// detonations come back in the other order (the second throw detonates first). The projectile
// link pairs each detonation with its own throw; the tick heuristic would give both detonations
// the later throw (tick 102). A grenade with no entity id (an old demo) keeps the heuristic.
func TestUtilityPairsByProjectileLink(t *testing.T) {
	players := []PlayerRef{{SteamID: "A", Name: "Alice", Side: "ct"}}
	events := []models.Event{
		ev(0, 100, 1, models.EventGrenadeThrow, "A", "", withWeapon("HE Grenade"), func(e *models.Event) { e.PosX, e.PosY = pf(1), pf(1) }),
		ev(1, 102, 1, models.EventGrenadeThrow, "A", "", withWeapon("HE Grenade"), func(e *models.Event) { e.PosX, e.PosY = pf(2), pf(2) }),
		ev(2, 104, 1, models.EventGrenade, "A", "", withWeapon("HE Grenade")), // B's projectile (entity 8)
		ev(3, 106, 1, models.EventGrenade, "A", "", withWeapon("HE Grenade")), // A's projectile (entity 7)
	}
	grenades := []models.GrenadeEntity{
		{Seq: 0, Kind: models.EventGrenadeThrow, Tick: 100, Round: 1, Attacker: "A", Util: "he", Entity: 7},
		{Seq: 1, Kind: models.EventGrenadeThrow, Tick: 102, Round: 1, Attacker: "A", Util: "he", Entity: 8},
		{Seq: 2, Kind: models.EventGrenade, Tick: 104, Round: 1, Attacker: "A", Util: "he", Entity: 8},
		{Seq: 3, Kind: models.EventGrenade, Tick: 106, Round: 1, Attacker: "A", Util: "he", Entity: 7},
	}
	got := Utility(events, players, testCfg, nil, nil, grenades)
	if len(got) != 2 {
		t.Fatalf("utility rows = %d (%+v), want 2", len(got), got)
	}
	want := map[int]int{104: 102, 106: 100} // detonation tick → paired throw tick
	for _, u := range got {
		if want[u.Tick] != u.ThrowTick {
			t.Errorf("detonation %d paired throw %d, want %d (row %+v)", u.Tick, u.ThrowTick, want[u.Tick], u)
		}
		if wantX := map[int]float64{104: 2, 106: 1}[u.Tick]; u.ThrowX == nil || *u.ThrowX != wantX {
			t.Errorf("detonation %d throw origin = %v, want x=%v", u.Tick, u.ThrowX, wantX)
		}
	}

	// No entity ids (an old demo): the heuristic pairs both detonations with the latest throw.
	noEntity := make([]models.GrenadeEntity, len(grenades))
	for i, g := range grenades {
		g.Entity = -1
		noEntity[i] = g
	}
	for _, u := range Utility(events, players, testCfg, nil, nil, noEntity) {
		if u.ThrowTick != 102 {
			t.Errorf("entity-less detonation %d paired throw %d, want the heuristic 102", u.Tick, u.ThrowTick)
		}
	}
}
