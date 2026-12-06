package extract

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Smoke pairing for the encounter windows (owner ruling 2026-12-05: smoke
// aware, NOT blind aware). smokeVolumes pairs raw smokegrenade_detonate →
// smokegrenade_expired rows FIFO by (round, entityid), the same rule the
// replay frontend applies (world.js loadAreaEnds).

func smokeGen(name string, tick, round int, payload string) models.GenericEvent {
	return models.GenericEvent{Name: name, Tick: tick, Round: round, PayloadJSON: payload}
}

// TestSmokeVolumesPairFIFO: two lifetimes reusing one entity id in one round
// pair in row order; the position comes from the typed `grenade` row of the
// same game event (round+tick bridge) and falls back to the raw payload's
// own x/y/z when no typed row exists.
func TestSmokeVolumesPairFIFO(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	m := &models.ExtractedMatch{
		Events: []models.Event{{
			Tick: 100, Round: 1, Kind: models.EventGrenade, Weapon: "Smoke Grenade",
			PosX: f(10), PosY: f(20), PosZ: f(30),
		}},
		GenericEvents: []models.GenericEvent{
			smokeGen("smokegrenade_detonate", 100, 1, `{"entityid":5,"x":1,"y":2,"z":3}`),
			smokeGen("smokegrenade_detonate", 140, 1, `{"entityid":5,"x":11,"y":21,"z":31}`),
			smokeGen("smokegrenade_expired", 200, 1, `{"entityid":5}`),
			smokeGen("smokegrenade_expired", 300, 1, `{"entityid":5}`),
		},
	}
	vols := smokeVolumes(m)
	if len(vols) != 2 {
		t.Fatalf("volumes = %d, want 2 (FIFO per entityid)", len(vols))
	}
	if vols[0].Start != 100 || vols[0].End != 200 || vols[0].X != 10 {
		t.Errorf("first volume = %+v, want start 100 end 200 x 10 (typed-row position)", vols[0])
	}
	if vols[1].Start != 140 || vols[1].End != 300 || vols[1].X != 11 {
		t.Errorf("second volume = %+v, want start 140 end 300 x 11 (payload fallback)", vols[1])
	}
}

// TestSmokeVolumesPairingGuards: the never-guess rules — a row without a
// usable entityid pairs nothing, an end that does not follow its start is
// discarded (leaving the start waiting), an end without a start is ignored, a
// detonation with no recorded position yields no volume, and pairing never
// crosses rounds.
func TestSmokeVolumesPairingGuards(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	pos := []models.Event{{
		Tick: 100, Round: 1, Kind: models.EventGrenade, Weapon: "Smoke Grenade",
		PosX: f(10), PosY: f(20), PosZ: f(30),
	}}
	cases := []struct {
		name string
		evs  []models.Event
		gen  []models.GenericEvent
		want int
	}{
		{"no entityid never pairs",
			nil,
			[]models.GenericEvent{
				smokeGen("smokegrenade_detonate", 100, 1, `{"x":1,"y":2,"z":3}`),
				smokeGen("smokegrenade_expired", 200, 1, `{"entityid":0}`),
			},
			0},
		{"end not after its start is discarded, start keeps waiting",
			pos,
			[]models.GenericEvent{
				smokeGen("smokegrenade_detonate", 100, 1, `{"entityid":5}`),
				smokeGen("smokegrenade_expired", 100, 1, `{"entityid":5}`), // equal tick: not this end
				smokeGen("smokegrenade_expired", 150, 1, `{"entityid":5}`), // real end still pairs
			},
			1},
		{"end with no waiting start is ignored",
			nil,
			[]models.GenericEvent{
				smokeGen("smokegrenade_expired", 200, 1, `{"entityid":5}`),
			},
			0},
		{"detonation without any recorded position yields no volume",
			nil, // no typed row
			[]models.GenericEvent{
				smokeGen("smokegrenade_detonate", 100, 1, `{"entityid":5}`), // no x/y/z either
				smokeGen("smokegrenade_expired", 200, 1, `{"entityid":5}`),
			},
			0},
		{"pairing never crosses rounds",
			nil,
			[]models.GenericEvent{
				smokeGen("smokegrenade_detonate", 100, 1, `{"entityid":5,"x":1,"y":2,"z":3}`),
				smokeGen("smokegrenade_expired", 200, 2, `{"entityid":5}`), // other round
			},
			0},
	}
	for _, c := range cases {
		if got := len(smokeVolumes(&models.ExtractedMatch{Events: c.evs, GenericEvents: c.gen})); got != c.want {
			t.Errorf("%s: volumes = %d, want %d", c.name, got, c.want)
		}
	}
}

// TestBlindAndFlashEventsNeverSetSmokeFlag: the owner's ruling pinned
// mechanically — blind/flash rows (player_blind, flashbang_explode, a typed
// flash detonation ON the sightline) create no smoke volume and change
// nothing about the volumes a real smoke pair produces. Only the two
// smokegrenade_* names are read.
func TestBlindAndFlashEventsNeverSetSmokeFlag(t *testing.T) {
	pair := []models.GenericEvent{
		smokeGen("smokegrenade_detonate", 100, 1, `{"entityid":9,"x":150,"y":0,"z":64}`),
		smokeGen("smokegrenade_expired", 200, 1, `{"entityid":9}`),
	}
	noise := []models.GenericEvent{
		smokeGen("player_blind", 101, 1, `{"userid":4,"blind_duration":2.5}`),
		smokeGen("flashbang_explode", 102, 1, `{"entityid":9,"x":150,"y":0,"z":64}`),
		smokeGen("player_blind", 199, 1, `{"userid":5,"blind_duration":3.1}`),
	}
	// Blind/flash rows ALONE: no volume at all.
	if vols := smokeVolumes(&models.ExtractedMatch{GenericEvents: noise}); len(vols) != 0 {
		t.Fatalf("blind/flash-only volumes = %d, want 0 (blind plays no part)", len(vols))
	}
	// Interleaved with a real pair: the volumes are byte-identical to the
	// pair alone — the noise cannot add, remove or move a volume.
	alone := smokeVolumes(&models.ExtractedMatch{GenericEvents: pair})
	mixed := smokeVolumes(&models.ExtractedMatch{GenericEvents: []models.GenericEvent{
		noise[0], pair[0], noise[1], pair[1], noise[2],
	}})
	if len(alone) != 1 || len(mixed) != 1 || alone[0] != mixed[0] {
		t.Errorf("with blind rows = %+v, want the same single volume as without: %+v", mixed, alone)
	}
}
