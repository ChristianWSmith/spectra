package mappack

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// worldcolMinVertexFraction / worldcolMinFloorFraction are the shares of a
// map's collision vertices — and of its up-facing (walkable) triangle
// centroids — that must project inside the overview's world extent.
// Measured against a local install (2026-12-04): vertices ≥90.3% (de_dust2,
// the map with the most geometry past the radar crop — skybox shells and
// boundary walls), floors ≥91.6% (de_nuke). A wrong space (model-local,
// units, flipped axes) scores near zero and fails either gate.
const (
	worldcolMinVertexFraction = 0.85
	worldcolMinFloorFraction  = 0.90
)

// TestWorldCollisionWithinOverviewBounds checks that the extracted world
// collision sits in the coordinate space the radar transform describes: for
// every supported map, the mesh vertices must project inside the world
// rectangle the overview (pos_x/pos_y/scale) and the default radar image's
// pixel size define. A wrong space (model-local, units, flipped axes) puts
// the geometry far outside that rectangle and fails here. Skipped without a
// local CS2 install (CI never has one).
func TestWorldCollisionWithinOverviewBounds(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install found")
	}
	pak, err := openVPK(filepath.Join(cs2, "pak01_dir.vpk"))
	if err != nil {
		t.Fatal(err)
	}
	defer pak.close()
	out := t.TempDir()

	for _, name := range SupportedWorldCollisionMaps() {
		path, _, err := ExtractWorldCollision(cs2, name, out)
		if err != nil {
			t.Errorf("%s: extract: %v", name, err)
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		meshes, err := source2.ReadMeshes(f)
		_ = f.Close()
		if err != nil {
			t.Errorf("%s: ReadMeshes: %v", name, err)
			continue
		}
		ov, err := readOverview(pak, name)
		if err != nil {
			t.Errorf("%s: overview: %v", name, err)
			continue
		}
		if ov == nil {
			t.Errorf("%s: no overview (every official map carries one)", name)
			continue
		}
		rdata, found, err := pak.read(radarPrefix + name + radarSuffix)
		if err != nil || !found {
			t.Errorf("%s: default radar image: found=%v err=%v", name, found, err)
			continue
		}
		img, err := decodeVTex(rdata)
		if err != nil {
			t.Errorf("%s: radar decode: %v", name, err)
			continue
		}
		w := float64(img.Bounds().Dx())
		h := float64(img.Bounds().Dy())
		// The overview transform maps world → radar pixels:
		// px = (x - pos_x) / scale, py = (pos_y - y) / scale — so the image
		// extent is the world rectangle [pos_x, pos_x + w*scale] ×
		// [pos_y - h*scale, pos_y].
		x0, x1 := ov.PosX, ov.PosX+w*ov.Scale
		y0, y1 := ov.PosY-h*ov.Scale, ov.PosY

		total, inside := 0, 0
		zmin, zmax := 0.0, 0.0
		// Walkable floors (up-facing triangles) projected through the same
		// transform: how many land on drawn radar pixels, with uniform
		// random points as the control. Diagnostic only — the radar crops
		// and pads per map, so the assertion is the containment above.
		floor, floorIn, floorHit, rnd, rndHit := 0, 0, 0, 0, 0
		rng := rand.New(rand.NewSource(3))
		for _, m := range meshes {
			for _, v := range m.Vertices {
				total++
				x, y := float64(v[0]), float64(v[1])
				if x >= x0 && x <= x1 && y >= y0 && y <= y1 {
					inside++
				}
				if total == 1 || float64(v[2]) < zmin {
					zmin = float64(v[2])
				}
				if total == 1 || float64(v[2]) > zmax {
					zmax = float64(v[2])
				}
			}
			for _, tri := range m.Triangles {
				a, b, c := m.Vertices[tri[0]], m.Vertices[tri[1]], m.Vertices[tri[2]]
				nz := (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])
				if nz <= 0 {
					continue // only triangles facing up (walkable)
				}
				floor++
				cx := (float64(a[0]) + float64(b[0]) + float64(c[0])) / 3
				cy := (float64(a[1]) + float64(b[1]) + float64(c[1])) / 3
				px := int((cx - ov.PosX) / ov.Scale)
				py := int((ov.PosY - cy) / ov.Scale)
				if px >= 0 && py >= 0 && px < int(w) && py < int(h) {
					floorIn++
					if img.NRGBAAt(px, py).A > 0 {
						floorHit++
					}
				}
			}
		}
		for i := 0; i < 20000; i++ {
			x := ov.PosX + rng.Float64()*w*ov.Scale
			y := ov.PosY - rng.Float64()*h*ov.Scale
			px := int((x - ov.PosX) / ov.Scale)
			py := int((ov.PosY - y) / ov.Scale)
			rnd++
			if px >= 0 && py >= 0 && px < int(w) && py < int(h) && img.NRGBAAt(px, py).A > 0 {
				rndHit++
			}
		}
		sections := "none"
		if len(ov.Sections) > 0 {
			sections = ""
			for i, s := range ov.Sections {
				if i > 0 {
					sections += ", "
				}
				sections += s.Name
			}
		}
		t.Logf("%s: %d/%d vertices inside overview world bounds (%.1f%%), %d/%d floor centroids (%.1f%%); z %.0f..%.0f; sections %s; floor on drawn radar %.1f%% (control random %.1f%%, %d floor triangles)",
			name, inside, total, 100*float64(inside)/float64(total),
			floorIn, floor, 100*float64(floorIn)/float64(max(floor, 1)),
			zmin, zmax, sections,
			100*float64(floorHit)/float64(max(floorIn, 1)),
			100*float64(rndHit)/float64(max(rnd, 1)), floor)
		if total == 0 {
			t.Errorf("%s: no vertices extracted", name)
			continue
		}
		if frac := float64(inside) / float64(total); frac < worldcolMinVertexFraction {
			t.Errorf("%s: only %.1f%% of collision vertices project inside the overview world bounds [%g,%g]×[%g,%g] — wrong coordinate space?",
				name, 100*frac, x0, x1, y0, y1)
		}
		if floor > 0 {
			if frac := float64(floorIn) / float64(floor); frac < worldcolMinFloorFraction {
				t.Errorf("%s: only %.1f%% of walkable floor centroids project inside the overview world bounds — wrong coordinate space?",
					name, 100*frac)
			}
		}
	}
}
