package fpview

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// writeOtherWorld writes a second one-wall .render file, so a switch to it
// loads a real world (the untextured fallback, no CS2 install).
func writeOtherWorld(t *testing.T, dir, mapName string) {
	t.Helper()
	var buf bytes.Buffer
	if err := source2.WriteMeshes(&buf, []source2.Mesh{wallMesh(false)}); err != nil {
		t.Fatalf("WriteMeshes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, mapName+".render"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestStillKeyStableForEqualCameras: the cache key is the map plus every camera
// input in shortest round-trip form. Cameras whose floats are equal (however
// they were computed) share a key; a camera one ulp away, or one that differs
// only in eye height, or a different map, does not.
func TestStillKeyStableForEqualCameras(t *testing.T) {
	three, ten := 3.0, 10.0
	a := Camera{Feet: [3]float64{0.3, 100, -64}, Yaw: 33.5, Pitch: -7.25}
	b := Camera{Feet: [3]float64{three / ten, 100.0, -64.0}, Yaw: 33.5, Pitch: -7.25}
	if stillKey("testmap", a) != stillKey("testmap", b) {
		t.Fatalf("equal cameras keyed differently: %q vs %q", stillKey("testmap", a), stillKey("testmap", b))
	}
	if stillKey("testmap", a) == stillKey("other", a) {
		t.Fatal("the map name is not part of the key")
	}
	oneUlp := a
	oneUlp.Yaw = math.Nextafter(a.Yaw, math.Inf(1))
	if stillKey("testmap", a) == stillKey("testmap", oneUlp) {
		t.Fatal("cameras one ulp apart collide on the key")
	}
	standing, crouched := a, a
	standing.EyeZ, crouched.EyeZ = 64, 46
	if stillKey("testmap", standing) == stillKey("testmap", crouched) {
		t.Fatal("different eye heights collide on the key")
	}
}

// TestStillWorldRefcountRetiresOnLastRelease: concurrent acquires of one map
// share one world and count references. A map switch retires it while renders
// still read it; it closes only when the last reference is released, and a
// release after that does not close it again.
func TestStillWorldRefcountRetiresOnLastRelease(t *testing.T) {
	svc := wallService(t, 1)
	writeOtherWorld(t, svc.RenderDir, "othermap")

	first, err := svc.acquireWorld("testmap")
	if err != nil {
		t.Fatalf("acquireWorld: %v", err)
	}
	second, err := svc.acquireWorld("testmap")
	if err != nil {
		t.Fatalf("second acquireWorld: %v", err)
	}
	if first != second {
		t.Fatal("two acquires of one map returned different worlds")
	}
	if first.refs != 2 {
		t.Fatalf("refs = %d, want 2", first.refs)
	}
	closed := 0
	first.close = func() { closed++ }

	// Switching to another map retires the world; both renders still hold it.
	other, err := svc.acquireWorld("othermap")
	if err != nil {
		t.Fatalf("acquireWorld(othermap): %v", err)
	}
	if !first.retired || closed != 0 {
		t.Fatalf("switch with two live refs: retired=%v closed=%d, want retired and open", first.retired, closed)
	}
	svc.releaseWorld(first)
	if closed != 0 {
		t.Fatalf("closed after one of two references released: closed=%d", closed)
	}
	svc.releaseWorld(second)
	if closed != 1 {
		t.Fatalf("closed after the last reference released: closed=%d, want 1", closed)
	}
	svc.releaseWorld(second)
	if closed != 1 {
		t.Fatalf("a release after close closed again: closed=%d", closed)
	}
	svc.releaseWorld(other)
}

// TestStillWorldIdleRetiredClosesAtSwitch: a world no render reads is closed by
// the switch itself, not held until a release that never comes.
func TestStillWorldIdleRetiredClosesAtSwitch(t *testing.T) {
	svc := wallService(t, 1)
	writeOtherWorld(t, svc.RenderDir, "othermap")
	idle, err := svc.acquireWorld("testmap")
	if err != nil {
		t.Fatalf("acquireWorld: %v", err)
	}
	closed := 0
	idle.close = func() { closed++ }
	svc.releaseWorld(idle)
	if _, err := svc.acquireWorld("othermap"); err != nil {
		t.Fatalf("acquireWorld(othermap): %v", err)
	}
	if closed != 1 {
		t.Fatalf("idle world on a map switch: closed=%d, want 1", closed)
	}
}
