package integration_test

import (
	"encoding/json"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// dropKey is one death drop as both paths name it: the round, the tick, the
// victim, the item and its category.
type dropKey struct {
	round  int
	tick   int
	player string
	item   string
	cat    string
}

// TestDeathDropsEquivalentToImportEmission holds the derived death_drops rows to
// the weapon_drop rows the import emitted from the same parse: the set of
// (round, tick, player, item, cat) must be identical on the golden demo. The
// import side is the parser's in-memory weapon_drop events (the emission the
// readers still use); the derived side is analytics.DeathDrops run over the stored
// kill facts and death inventories.
func TestDeathDropsEquivalentToImportEmission(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo death-drop equivalence in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}
	gst, gid, m, _ := loadGoldenStore(t)

	want := map[dropKey]int{}
	for _, e := range m.Events {
		if e.Kind != models.EventWeaponDrop {
			continue
		}
		var d struct {
			Cat string `json:"cat"`
		}
		if err := json.Unmarshal([]byte(e.DetailJSON), &d); err != nil {
			t.Fatalf("weapon_drop detail %q: %v", e.DetailJSON, err)
		}
		want[dropKey{e.Round, e.Tick, e.Attacker, e.Weapon, d.Cat}]++
	}

	rows, err := gst.GetDeathDrops(gid)
	if err != nil {
		t.Fatalf("GetDeathDrops: %v", err)
	}
	got := map[dropKey]int{}
	for _, r := range rows {
		got[dropKey{r.Round, r.Tick, r.SteamID, r.Item, r.Kind}]++
	}

	if len(want) == 0 {
		t.Fatal("the golden demo produced no import weapon_drop rows; the equivalence is vacuous")
	}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("drop %+v: import emitted %d, derived %d", k, n, got[k])
		}
	}
	for k, n := range got {
		if want[k] == 0 {
			t.Errorf("drop %+v: derived %d, import emitted none", k, n)
		}
	}
	t.Logf("%d death drops on the golden demo, import and derivation agree", len(rows))
}
