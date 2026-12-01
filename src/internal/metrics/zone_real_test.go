package metrics

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// zoneRealSubject is the de_mirage fixture player with the most kills (30).
const zoneRealSubject = "76561198386265483"

type zoneRealZone struct {
	id         int
	label      string
	cx, cy, cz float64
	planes     [][4]float64 // nx, ny, nz, d; a point is inside when n·p <= d on every plane
}

// expectedZoneReal places one point independently of the SQL: a zone with
// hull planes containing the point wins, the nearest hull centre (ties to the
// lowest zone_id) decides overlaps, and a point inside no hull takes the
// nearest centre over all zones. A missing position is 'unplaced'.
func expectedZoneReal(zones []zoneRealZone, x, y, z float64, placed bool) string {
	if !placed || len(zones) == 0 {
		return "unplaced"
	}
	best := -1
	bestD := 0.0
	bestInside := false
	for i, zn := range zones {
		inside := len(zn.planes) > 0
		for _, p := range zn.planes {
			if p[0]*x+p[1]*y+p[2]*z > p[3] {
				inside = false
				break
			}
		}
		if !inside {
			continue
		}
		dx, dy, dz := zn.cx-x, zn.cy-y, zn.cz-z
		d := dx*dx + dy*dy + dz*dz
		if best < 0 || d < bestD {
			best, bestD, bestInside = i, d, true
		}
	}
	if !bestInside {
		for i, zn := range zones {
			dx, dy, dz := zn.cx-x, zn.cy-y, zn.cz-z
			d := dx*dx + dy*dy + dz*dz
			if best < 0 || d < bestD {
				best, bestD = i, d
			}
		}
	}
	return zones[best].label
}

func TestZoneRealFixtureContainment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zonereal.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := LoadZoneRealFixture(db); err != nil {
		t.Fatalf("LoadZoneRealFixture: %v", err)
	}

	// Zones and planes are read straight from the fixture rows.
	const mapName = "de_mirage"
	zrows, err := db.Query(`SELECT zone_id, label, cx, cy, cz FROM map_zones WHERE map = ? ORDER BY zone_id`, mapName)
	if err != nil {
		t.Fatalf("query map_zones: %v", err)
	}
	var zones []zoneRealZone
	byID := map[int]int{}
	for zrows.Next() {
		var zn zoneRealZone
		if err := zrows.Scan(&zn.id, &zn.label, &zn.cx, &zn.cy, &zn.cz); err != nil {
			t.Fatalf("scan map_zones: %v", err)
		}
		byID[zn.id] = len(zones)
		zones = append(zones, zn)
	}
	_ = zrows.Close()
	prows, err := db.Query(`SELECT zone_id, nx, ny, nz, d FROM map_zone_planes WHERE map = ? ORDER BY zone_id, plane`, mapName)
	if err != nil {
		t.Fatalf("query map_zone_planes: %v", err)
	}
	for prows.Next() {
		var id int
		var p [4]float64
		if err := prows.Scan(&id, &p[0], &p[1], &p[2], &p[3]); err != nil {
			t.Fatalf("scan map_zone_planes: %v", err)
		}
		i, ok := byID[id]
		if !ok {
			t.Fatalf("plane for unknown zone_id %d", id)
		}
		zones[i].planes = append(zones[i].planes, p)
	}
	_ = prows.Close()
	if len(zones) == 0 {
		t.Fatal("fixture has no map_zones rows for de_mirage")
	}

	// Kill rows: killer side (apos_*) for zone_kills, victim side (pos_*) for zone_deaths.
	type killRow struct {
		attacker, victim       string
		px, py, pz, ax, ay, az sql.NullFloat64
	}
	krows, err := db.Query(`SELECT e.attacker, e.victim, e.pos_x, e.pos_y, e.pos_z, e.apos_x, e.apos_y, e.apos_z
		FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE e.kind = 'kill' AND m.map = ?`, mapName)
	if err != nil {
		t.Fatalf("query kill events: %v", err)
	}
	var kills []killRow
	for krows.Next() {
		var k killRow
		if err := krows.Scan(&k.attacker, &k.victim, &k.px, &k.py, &k.pz, &k.ax, &k.ay, &k.az); err != nil {
			t.Fatalf("scan kill events: %v", err)
		}
		kills = append(kills, k)
	}
	_ = krows.Close()

	wantKills := map[string]float64{}
	wantDeaths := map[string]float64{}
	nKills, nDeaths := 0, 0
	for _, k := range kills {
		if k.attacker == zoneRealSubject {
			nKills++
			placed := k.ax.Valid && k.ay.Valid && k.az.Valid
			wantKills[expectedZoneReal(zones, k.ax.Float64, k.ay.Float64, k.az.Float64, placed)]++
		}
		if k.victim == zoneRealSubject {
			nDeaths++
			placed := k.px.Valid && k.py.Valid && k.pz.Valid
			wantDeaths[expectedZoneReal(zones, k.px.Float64, k.py.Float64, k.pz.Float64, placed)]++
		}
	}
	if nKills == 0 || nDeaths == 0 {
		t.Fatalf("fixture subject has %d kills and %d deaths; need both > 0", nKills, nDeaths)
	}

	gotKills := zoneLabels(runZoneSeedFor(t, st, "career_zone_kills", zoneRealSubject))
	if !sameDims(gotKills, wantKills) {
		t.Errorf("zone_kills = %v, want %v", gotKills, wantKills)
	}
	gotDeaths := zoneLabels(runZoneSeedFor(t, st, "career_zone_deaths", zoneRealSubject))
	if !sameDims(gotDeaths, wantDeaths) {
		t.Errorf("zone_deaths = %v, want %v", gotDeaths, wantDeaths)
	}
	t.Logf("fixture: %d kill events on %s; zone_kills %v; zone_deaths %v", len(kills), mapName, gotKills, gotDeaths)
}
