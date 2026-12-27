package mappack

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/floors"
)

// TestWriteFloorArtifactRealInstall builds de_nuke's floor map through the
// shipped decode path (DecodeWorldShapes from the install's VPK) and checks
// the reference counts. Skipped without a local CS2 install; the output goes
// to a temp dir.
func TestWriteFloorArtifactRealInstall(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()
	if _, err := writeFloorArtifact(cs2Dir, "de_nuke", out); err != nil {
		t.Fatalf("writeFloorArtifact: %v", err)
	}
	path := filepath.Join(out, "de_nuke.floors")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := floors.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	t.Logf("de_nuke.floors bytes=%d columns=%d floors=%d", st.Size(), len(f.Columns), f.Floors)
	if f.Floors != 4052 {
		t.Fatalf("floors = %d, want 4052 (bounded by the overview square; unbounded it is 4467)", f.Floors)
	}
}
