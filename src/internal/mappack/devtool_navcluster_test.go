package mappack

// Stage-4c clustering on real input: `cs2find navzones` (islands + pairing
// + clustering) must keep Mini's roof zone WHOLE. Mini's roof is the
// flagship of the island repair (CS2.md "Nuke Mini's roof") — the region
// at the roof's anchor must still be exactly ONE region after clustering,
// at the same level and footprint, still inside the hand Mini region, and
// its scope must still admit the roof's standing z. Skipped without the
// local worldcol, a CS2 install or the shipped .nav (CI has none); output
// goes to temp dirs, nothing is kept.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/elevzone"
)

const (
	// roofX/roofY is the centre of nav cell (42, −104) — the cell the
	// island-repair diagnosis clicked Mini's roof in (CS2.md "Nuke Mini's
	// roof"), whose standing z is roofZoneZ.
	roofX, roofY = (42 + 0.5) * 16, (-104 + 0.5) * 16
	// roofZoneZ is the standing z of Mini's roof (the −236 nav surface
	// the island admission reaches).
	roofZoneZ = -236.0
)

// fmtOrNil renders an optional bound for a failure line.
func fmtOrNil(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestNavZonesClusteringKeepsTheMiniRoofZoneWhole(t *testing.T) {
	if FindCS2("") == "" {
		t.Skip("no local CS2 install found")
	}
	wc := filepath.Join(os.TempDir(), "cs2find")
	if _, err := os.Stat(filepath.Join(wc, "de_nuke.worldcol")); err != nil {
		t.Skip("no local de_nuke.worldcol (run `cs2find worldcol --map de_nuke` first)")
	}
	metaDir, err := findBundledMetaDir()
	if err != nil {
		t.Fatalf("bundled meta dir: %v", err)
	}
	meta, err := readBundledMeta(filepath.Join(metaDir, "de_nuke", "meta.json"))
	if err != nil || meta == nil {
		t.Fatalf("bundled de_nuke meta: %v (%v)", meta, err)
	}
	if len(meta.ElevationRegions) < 3 {
		t.Fatalf("de_nuke meta has %d elevation regions, want the Mini region among them",
			len(meta.ElevationRegions))
	}
	mini := meta.ElevationRegions[2] // the hand Mini footprint (layout pinned by nuke-elevation.test.js)

	run := func(args ...string) []elevzone.Region {
		t.Helper()
		out := t.TempDir()
		code, _, stderr := runDevToolForTest(t, "",
			append([]string{"navzones", "--map", "de_nuke", "-o", out, "--worldcol", wc}, args...)...)
		if code != 0 {
			t.Fatalf("navzones %v: exit %d: %s", args, code, stderr)
		}
		raw, err := os.ReadFile(filepath.Join(out, "zones_de_nuke.json"))
		if err != nil {
			t.Fatalf("read zones: %v", err)
		}
		var rs []elevzone.Region
		if err := json.Unmarshal(raw, &rs); err != nil {
			t.Fatalf("unmarshal zones: %v", err)
		}
		return rs
	}
	atRoof := func(rs []elevzone.Region) []elevzone.Region {
		var hit []elevzone.Region
		for _, r := range rs {
			if r.X <= roofX && roofX < r.X+r.W && r.Y <= roofY && roofY < r.Y+r.H {
				hit = append(hit, r)
			}
		}
		return hit
	}

	plain := run("--no-cluster")
	clustered := run()
	if len(clustered) >= len(plain) {
		t.Fatalf("clustering did not merge anything: %d -> %d regions", len(plain), len(clustered))
	}

	// Exactly one region at the roof anchor: two would mean a cluster
	// SPLIT the zone, none would mean it is gone.
	before, after := atRoof(plain), atRoof(clustered)
	if len(before) != 1 {
		t.Fatalf("%d unclustered regions at the roof anchor, want exactly 1", len(before))
	}
	if len(after) != 1 {
		xy := make([][4]float64, len(after))
		for i, r := range after {
			xy[i] = [4]float64{r.X, r.Y, r.W, r.H}
		}
		t.Fatalf("%d clustered regions at the roof anchor, want exactly 1 (split or gone): %v",
			len(after), xy)
	}
	got, want := after[0], before[0]
	// Not swallowed: clustering may not grow the zone, change its level,
	// or push it out of the hand Mini region it is claimed inside.
	if got.X != want.X || got.Y != want.Y || got.W != want.W || got.H != want.H {
		t.Errorf("clustering swallowed Mini's roof zone: (%v,%v %vx%v) -> (%v,%v %vx%v)",
			want.X, want.Y, want.W, want.H, got.X, got.Y, got.W, got.H)
	}
	if got.ReferenceZ != want.ReferenceZ {
		t.Errorf("roof zone reference_z %v -> %v, want it unchanged",
			want.ReferenceZ, got.ReferenceZ)
	}
	if got.X < mini.X || got.Y < mini.Y ||
		got.X+got.W > mini.X+mini.W || got.Y+got.H > mini.Y+mini.H {
		t.Errorf("roof zone (%v,%v %vx%v) left the hand Mini region (%v,%v %vx%v)",
			got.X, got.Y, got.W, got.H, mini.X, mini.Y, mini.W, mini.H)
	}
	// The roof's standing z must fall inside the region's scope AND be
	// proven by its thresholds (layers.js elevationFor: above/below, never
	// the dead band) — otherwise the zone stops identifying the roof.
	if got.ZMin == nil || got.ZMax == nil ||
		!(roofZoneZ >= *got.ZMin && roofZoneZ < *got.ZMax) {
		t.Errorf("zone scope [%v,%v) does not admit the roof at z=%v",
			fmtOrNil(got.ZMin), fmtOrNil(got.ZMax), roofZoneZ)
	}
	if roofZoneZ <= got.ReferenceZ+got.Above {
		t.Errorf("roof z=%v is not above the zone's reference %v (thresholds [%v,%v]) — no above mark",
			roofZoneZ, got.ReferenceZ, got.ReferenceZ-got.Below, got.ReferenceZ+got.Above)
	}
}
