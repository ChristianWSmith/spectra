package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A re-extraction rewrites the geometry file; the occluder cache keys on
// stampOf, so the rewrite must change the stamp and an untouched file must
// not.
func TestOccluderStampFollowsRewrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "de_mirage.render")
	if got := stampOf(path); got != (fileStamp{}) {
		t.Fatalf("missing file stamp = %+v, want zero", got)
	}
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	first := stampOf(path)
	if again := stampOf(path); again != first {
		t.Fatalf("untouched file stamp changed: %+v then %+v", first, again)
	}
	later := time.Now().Add(time.Hour)
	if err := os.WriteFile(path, []byte("rewritten with more bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if rewritten := stampOf(path); rewritten == first {
		t.Fatalf("rewritten file kept stamp %+v", first)
	}
}
