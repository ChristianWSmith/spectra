package navmesh_test

// Install-gated pins against the shipped nav corpus (skipped when CS2 is
// not installed — the synthetic fixtures in navmesh_test.go carry the
// portable coverage). These pin the facts the pipeline adopts on:
// every supported map parses clean through the v36/navgen-13 gate (no
// refusal path fires on real files, comp=1-with-blobs included), dust2's
// area count, Nuke's ladder table, and the nav-vs-geometry world frame
// (CheckFrame) on de_nuke and de_cache — the latter logging the measured
// containment margins that calibrate FrameTolerance.
//
// Output goes to a temp dir; nothing Valve-derived is kept.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/navmesh"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// shippedCorpus is the ten supported maps whose .nav files this package's
// consumers see.
var shippedCorpus = []string{
	"de_ancient", "de_anubis", "de_cache", "de_dust2", "de_inferno",
	"de_mirage", "de_nuke", "de_overpass", "de_train", "de_vertigo",
}

// readMapNav opens <cs2>/maps/<map>.vpk and returns the embedded
// maps/<map>.nav bytes. Minimal VPK v2 reader (test-only mirror of
// mappack/vpk.go: 28-byte header, NUL-terminated ext/dir/name tree,
// 18-byte entries; archiveIndex 0x7fff data sits at 28+treeSize+off —
// every shipped .nav is embedded).
func readMapNav(cs2Dir, mapName string) ([]byte, error) {
	path := filepath.Join(cs2Dir, "maps", mapName+".vpk")
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var hdr [28]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return nil, err
	}
	if binary.LittleEndian.Uint32(hdr[0:4]) != 0x55aa1234 ||
		binary.LittleEndian.Uint32(hdr[4:8]) != 2 {
		return nil, fmt.Errorf("%s: not a Source 2 VPK", path)
	}
	treeSize := int(binary.LittleEndian.Uint32(hdr[8:12]))
	tree := make([]byte, treeSize)
	if _, err := io.ReadFull(f, tree); err != nil {
		return nil, err
	}
	want := "maps/" + mapName + ".nav"
	pos := 0
	cstr := func() (string, bool) {
		if pos >= len(tree) {
			return "", false
		}
		end := -1
		for i := pos; i < len(tree); i++ {
			if tree[i] == 0 {
				end = i
				break
			}
		}
		if end < 0 {
			return "", false
		}
		s := string(tree[pos:end])
		pos = end + 1
		return s, true
	}
	for {
		ext, ok := cstr()
		if !ok || ext == "" {
			return nil, fmt.Errorf("%s: not in tree", want)
		}
		for {
			dir, ok := cstr()
			if !ok || dir == "" {
				break
			}
			for {
				name, ok := cstr()
				if !ok || name == "" {
					break
				}
				if pos+18 > len(tree) {
					return nil, fmt.Errorf("%s: truncated entry", path)
				}
				e := tree[pos : pos+18]
				pos += 18
				preload := int(binary.LittleEndian.Uint16(e[4:6]))
				arch := binary.LittleEndian.Uint16(e[6:8])
				off := binary.LittleEndian.Uint32(e[8:12])
				length := binary.LittleEndian.Uint32(e[12:16])
				if pos+preload > len(tree) {
					return nil, fmt.Errorf("%s: truncated preload", path)
				}
				pos += preload
				full := dir + "/" + name + "." + ext
				if !strings.EqualFold(full, want) {
					continue
				}
				if arch != 0x7fff {
					return nil, fmt.Errorf("%s: nav not embedded (arch %d)", want, arch)
				}
				buf := make([]byte, length)
				if _, err := f.ReadAt(buf, int64(28+treeSize)+int64(off)); err != nil {
					return nil, err
				}
				return buf, nil
			}
		}
	}
}

// TestShippedNavCorpus parses all ten supported maps' nav files: every one
// must parse CLEAN through the gate (no ErrUnsupported — the version gate
// and the comp=1-with-blobs KV3 refusal must not fire on shipped data),
// and dust2's area count is pinned to the independently measured value.
func TestShippedNavCorpus(t *testing.T) {
	cs2Dir := mappack.FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	files := map[string]*navmesh.File{}
	for _, m := range shippedCorpus {
		data, err := readMapNav(cs2Dir, m)
		if err != nil {
			t.Fatalf("%s: read nav: %v", m, err)
		}
		f, err := navmesh.Parse(data)
		if errors.Is(err, navmesh.ErrUnsupported) {
			t.Fatalf("%s: shipped file refused by the gate: %v", m, err)
		}
		if err != nil {
			t.Fatalf("%s: Parse: %v", m, err)
		}
		if f.Version != navmesh.AcceptedVersion ||
			f.Generation.NavGenVersion != navmesh.AcceptedNavGen {
			t.Errorf("%s: version %d navgen %d", m, f.Version, f.Generation.NavGenVersion)
		}
		if len(f.Areas) == 0 {
			t.Errorf("%s: no areas", m)
		}
		if f.MovableMeshSettings == nil || f.GameData == nil ||
			f.ExtraGeneration == nil || f.CustomData == nil {
			t.Errorf("%s: kv3 blocks: settings=%v game=%v extra=%v custom=%v", m,
				f.MovableMeshSettings != nil, f.GameData != nil,
				f.ExtraGeneration != nil, f.CustomData != nil)
		}
		files[m] = f
		t.Logf("%s: areas=%d ladders=%d bounds=(%.0f,%.0f,%.0f)..(%.0f,%.0f,%.0f)",
			m, len(f.Areas), len(f.Ladders),
			f.Bounds.Min.X, f.Bounds.Min.Y, f.Bounds.Min.Z,
			f.Bounds.Max.X, f.Bounds.Max.Y, f.Bounds.Max.Z)
	}
	// dust2 = 2,242 areas (matches awpy's published count; research-wave
	// decode, CS2.md "CS2 navigation meshes ship in the map VPKs").
	if n := len(files["de_dust2"].Areas); n != 2242 {
		t.Errorf("de_dust2 areas = %d, want 2242", n)
	}
}

// TestShippedNukeLadderTable pins Nuke's ladder table: 6 ladders, and
// ladder 4 — the mini-roof ladder at (1130, −444), rise 271 — connecting
// ground area 1122 to roof areas 944/937/1059 (the research-wave
// cross-validation against the render-material ladder cluster), plus the
// area-side LaddersBelow wiring.
func TestShippedNukeLadderTable(t *testing.T) {
	cs2Dir := mappack.FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	data, err := readMapNav(cs2Dir, "de_nuke")
	if err != nil {
		t.Fatalf("read nav: %v", err)
	}
	f, err := navmesh.Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(f.Ladders) != 6 {
		t.Fatalf("ladders = %d, want 6", len(f.Ladders))
	}
	var l4 *navmesh.Ladder
	for i := range f.Ladders {
		if f.Ladders[i].ID == 4 {
			l4 = &f.Ladders[i]
		}
	}
	if l4 == nil {
		t.Fatal("no ladder id 4")
	}
	if l4.Top.X != 1130 || l4.Top.Y != -444 || l4.Bottom.X != 1130 || l4.Bottom.Y != -444 {
		t.Errorf("ladder 4 xy = top %+v bottom %+v, want (1130,-444) both",
			l4.Top, l4.Bottom)
	}
	// z is float32; the documented 271u rise holds to sub-unit precision
	// (measured: top -122.x, bottom -393.x).
	if rise := l4.Top.Z - l4.Bottom.Z; math.Abs(float64(rise)-271) > 0.5 {
		t.Errorf("ladder 4 rise = %f, want 271 (top %f bottom %f)",
			rise, l4.Top.Z, l4.Bottom.Z)
	} else {
		t.Logf("ladder 4 top z=%f bottom z=%f rise=%f", l4.Top.Z, l4.Bottom.Z, rise)
	}
	if l4.BottomArea != 1122 {
		t.Errorf("ladder 4 bottom area = %d, want 1122", l4.BottomArea)
	}
	tops := map[uint32]bool{}
	for _, id := range l4.TopAreas() {
		tops[id] = true
	}
	for _, want := range []uint32{944, 937, 1059} {
		if !tops[want] {
			t.Errorf("ladder 4 tops missing area %d (have %v)", want, tops)
		}
		if _, ok := f.AreaByID[want]; !ok {
			t.Errorf("ladder 4 top area %d not in AreaByID", want)
		}
	}
	if _, ok := f.AreaByID[1122]; !ok {
		t.Error("area 1122 (ladder 4 bottom) not in AreaByID")
	}
	a944 := f.Areas[f.AreaByID[944]]
	found := false
	for _, id := range a944.LaddersBelow {
		if id == 4 {
			found = true
		}
	}
	if !found {
		t.Errorf("area 944 laddersBelow = %v, want ladder 4", a944.LaddersBelow)
	}
}

// TestShippedZFrame verifies nav's union bounds sit inside the physics
// geometry's bounds on de_nuke (exact) and de_cache (nav z 1586..1906 in
// the elevated world origin), logs the measured containment margins that
// calibrate FrameTolerance, and pins that a shifted frame is refused.
func TestShippedZFrame(t *testing.T) {
	cs2Dir := mappack.FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	for _, m := range []string{"de_nuke", "de_cache"} {
		t.Run(m, func(t *testing.T) {
			data, err := readMapNav(cs2Dir, m)
			if err != nil {
				t.Fatalf("read nav: %v", err)
			}
			nf, err := navmesh.Parse(data)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			wcPath, _, err := mappack.ExtractWorldCollision(cs2Dir, m, t.TempDir())
			if err != nil {
				t.Fatalf("worldcol: %v", err)
			}
			fh, err := os.Open(wcPath)
			if err != nil {
				t.Fatalf("open worldcol: %v", err)
			}
			meshes, _, err := source2.ReadShapes(fh)
			_ = fh.Close()
			if err != nil {
				t.Fatalf("read shapes: %v", err)
			}
			geo := navmesh.Bounds{Min: navmesh.Vec3{X: 1e30, Y: 1e30, Z: 1e30},
				Max: navmesh.Vec3{X: -1e30, Y: -1e30, Z: -1e30}}
			for _, mesh := range meshes {
				geo.Min.X = min(geo.Min.X, float32(mesh.Min[0]))
				geo.Min.Y = min(geo.Min.Y, float32(mesh.Min[1]))
				geo.Min.Z = min(geo.Min.Z, float32(mesh.Min[2]))
				geo.Max.X = max(geo.Max.X, float32(mesh.Max[0]))
				geo.Max.Y = max(geo.Max.Y, float32(mesh.Max[1]))
				geo.Max.Z = max(geo.Max.Z, float32(mesh.Max[2]))
			}
			// Measured containment margins per side — the FrameTolerance
			// calibration data (must be ≥ 0 for in-frame).
			margins := [6]float64{
				float64(nf.Bounds.Min.X - geo.Min.X), float64(geo.Max.X - nf.Bounds.Max.X),
				float64(nf.Bounds.Min.Y - geo.Min.Y), float64(geo.Max.Y - nf.Bounds.Max.Y),
				float64(nf.Bounds.Min.Z - geo.Min.Z), float64(geo.Max.Z - nf.Bounds.Max.Z),
			}
			minMargin := margins[0]
			for _, v := range margins[1:] {
				minMargin = min(minMargin, v)
			}
			t.Logf("nav (%.0f,%.0f,%.0f)..(%.0f,%.0f,%.0f)",
				nf.Bounds.Min.X, nf.Bounds.Min.Y, nf.Bounds.Min.Z,
				nf.Bounds.Max.X, nf.Bounds.Max.Y, nf.Bounds.Max.Z)
			t.Logf("geo (%.0f,%.0f,%.0f)..(%.0f,%.0f,%.0f)",
				geo.Min.X, geo.Min.Y, geo.Min.Z, geo.Max.X, geo.Max.Y, geo.Max.Z)
			t.Logf("margins loX=%.1f hiX=%.1f loY=%.1f hiY=%.1f loZ=%.1f hiZ=%.1f min=%.1f (FrameTolerance=%d)",
				margins[0], margins[1], margins[2], margins[3], margins[4],
				margins[5], minMargin, navmesh.FrameTolerance)
			if minMargin < 0 {
				t.Errorf("nav union pokes outside geometry by %.1f - frame mismatch", -minMargin)
			}
			if err := navmesh.CheckFrame(nf.Bounds, geo); err != nil {
				t.Errorf("CheckFrame: %v", err)
			}
			// A stale-frame mesh (z shifted by a map origin change) must be
			// refused, not silently accepted.
			shifted := nf.Bounds
			shifted.Min.Z += 4096
			shifted.Max.Z += 4096
			if err := navmesh.CheckFrame(shifted, geo); !errors.Is(err, navmesh.ErrFrameMismatch) {
				t.Errorf("shifted frame err = %v, want ErrFrameMismatch", err)
			}
		})
	}
}
