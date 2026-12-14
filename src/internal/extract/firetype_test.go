package extract

import (
	"context"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// Characterization for the burn-row weapon question: is the entity's
// networked m_nInfernoType (0/1) the SAME split as the THROWN weapon on
// the thrower's grenade row (the truth the game event's GrenadeType does
// not carry — demoinfocs hardcodes EqIncendiary in its inferno handlers),
// and does it correlate perfectly? If yes, the entity type is a usable
// direction (and a fix for the typed row's mislabeled weapon), pinned
// here against the golden demo's known 42/46 split.
//
// One raw parse: fire-nade throws record (projectile entity → weapon),
// FireGrenadeStart records (projectile entity → m_nInfernoType read off
// the INFERNO entity the event names), then the join by projectile
// entity (handlers.go records that the typed blast row's `entity` is the
// projectile for exactly this reason).
//
// Skip-if-absent: golden de_cache, skips in -short. No network.
func TestGoldenInfernoTypeMatchesThrownWeapon(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	p := demoinfocs.NewParser(openGoldenDemo(t))
	defer func() { _ = p.Close() }()

	// projectile entity → every fire-nade throw carrying it, in throw
	// order (entity ids are REUSED across rounds — the join below takes
	// the latest throw at or before the startburn, never a later reuse).
	type throwRec struct {
		tick   int
		weapon string
	}
	throws := map[int][]throwRec{}
	type startRec struct {
		proj    int // projectile entity id (0 = unknown)
		typ     int
		nilProj int
		tick    int
	}
	var starts []startRec
	var throwN int

	p.RegisterEventHandler(func(e events.GrenadeProjectileThrow) {
		if e.Projectile == nil || e.Projectile.WeaponInstance == nil {
			return
		}
		w := e.Projectile.WeaponInstance.Type
		if w != common.EqMolotov && w != common.EqIncendiary {
			return
		}
		throwN++
		if e.Projectile.Entity != nil {
			id := e.Projectile.Entity.ID()
			throws[id] = append(throws[id], throwRec{tick: p.GameState().IngameTick(), weapon: w.String()})
		}
	})
	p.RegisterEventHandler(func(e events.FireGrenadeStart) {
		rec := startRec{}
		rec.tick = p.GameState().IngameTick()
		if e.Projectile != nil && e.Projectile.Entity != nil {
			rec.proj = e.Projectile.Entity.ID()
		} else {
			rec.nilProj = 1
		}
		if inf, ok := p.GameState().Infernos()[e.GrenadeEntityID]; ok && inf.Entity != nil {
			if v, ok := inf.Entity.PropertyValue("m_nInfernoType"); ok {
				if iv, ok := v.Any.(int32); ok {
					rec.typ = int(iv)
				}
			}
		}
		starts = append(starts, rec)
	})

	if err := p.ParseToEnd(context.Background()); err != nil {
		t.Fatalf("parse: %v", err)
	}

	// contingency: m_nInfernoType value × the thrown weapon
	table := map[int]map[string]int{}
	joined := 0
	reused := 0
	for _, s := range starts {
		w := "unknown"
		if s.proj > 0 {
			// the latest throw of that projectile AT OR BEFORE the start
			best := -1
			for i, tr := range throws[s.proj] {
				if tr.tick <= s.tick && (best < 0 || throws[s.proj][i].tick > throws[s.proj][best].tick) {
					best = i
				}
			}
			if best >= 0 {
				w = throws[s.proj][best].weapon
				joined++
				if len(throws[s.proj]) > 1 {
					reused++
				}
			}
		}
		if table[s.typ] == nil {
			table[s.typ] = map[string]int{}
		}
		table[s.typ][w]++
	}
	t.Logf("fire-nade throws=%d startburns=%d joined-by-projectile=%d (projectile ids seen on >1 throw: %d) nilProjectile=%d",
		throwN, len(starts), joined, reused, len(starts)-joined)
	for typ, row := range table {
		t.Logf("m_nInfernoType=%d → %v", typ, row)
	}

	// Direction + purity: every type value must map to ONE thrown weapon
	// and vice versa (a mixed cell means the type does not carry the
	// split — the question stays open).
	typeToWeapon := map[int]string{}
	weaponToType := map[string]int{}
	pure := true
	for typ, row := range table {
		for w := range row {
			if prev, ok := typeToWeapon[typ]; ok && prev != w {
				pure = false
			}
			typeToWeapon[typ] = w
			if prev, ok := weaponToType[w]; ok && prev != typ {
				pure = false
			}
		}
	}
	if len(starts) == 0 {
		t.Fatal("no inferno_startburn events on golden")
	}
	if !pure {
		t.Errorf("m_nInfernoType does not map purely to the thrown weapon — direction UNVERIFIED: %v / %v", typeToWeapon, weaponToType)
	} else {
		t.Logf("verified direction: %v", typeToWeapon)
	}
	// The known split (CS2.md / the golden pin): 42 molotovs + 46
	// incendiaries — both values must appear, so the mapping is tested
	// against both cells, not one.
	counts := map[int]int{}
	for typ, row := range table {
		for _, c := range row {
			counts[typ] += c
		}
	}
	if len(counts) != 2 {
		t.Errorf("m_nInfernoType took %d distinct values, want the known 0/1 split: %v", len(counts), counts)
	}
}

// TestStartburnRowWeaponDistribution pins the burn-row weapon fix at
// the row level: every inferno_startburn blast row carries Molotov or
// Incendiary Grenade, in the golden demo's known 42/46 split (the
// demo-event label alone would put all 88 under Incendiary — the
// mislabel this fix corrects). With TestGoldenInfernoTypeMatchesThrownWeapon
// (entity type ↔ thrown weapon, pure), row weapon = thrown weapon for
// every fire.
func TestStartburnRowWeaponDistribution(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	m, err := Parse(context.Background(), openGoldenDemo(t), ParseOptions{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	// Every EventGrenade row carrying a fire-nade label IS a startburn
	// blast row: inferno_startburn is the ONLY game event that emits one
	// (he/flash/smoke carry their own labels, decoy activation is
	// EventDecoyActivated, inferno_expire is generic-only) — and golden has
	// exactly 88 startburns.
	dist := map[string]int{}
	fireBlasts := 0
	for _, e := range m.Events {
		if e.Kind != models.EventGrenade {
			continue
		}
		if e.Weapon == "Molotov" || e.Weapon == "Incendiary Grenade" {
			fireBlasts++
			dist[e.Weapon]++
		}
	}
	if fireBlasts != 88 {
		t.Errorf("fire-nade blast rows = %d, want 88 (the golden startburn count)", fireBlasts)
	}
	t.Logf("startburn row weapons: %v", dist)
	if dist["Molotov"] != 42 || dist["Incendiary Grenade"] != 46 {
		t.Errorf("startburn weapon split = %v, want {Molotov:42 Incendiary Grenade:46} (the known golden split — every burn row labeled from m_nInfernoType, none left at the demo event's hardcoded Incendiary)",
			dist)
	}
	if len(dist) != 2 {
		t.Errorf("startburn rows carry %d distinct weapons, want exactly the two fire-nade labels: %v", len(dist), dist)
	}
}
