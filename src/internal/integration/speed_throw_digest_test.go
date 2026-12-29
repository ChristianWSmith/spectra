package integration_test

import (
	"encoding/json"
	"flag"
	"os"
	"testing"
)

// speedThrowDigest pins the stored rows the tick-speed and throw-snapshot moves can change:
// the encounter window samples (the per-tick speeds of the window build), the aim shots (the
// counter-strafe judgement that reads those speeds) and the throw facts (the snapshot pairing
// and the derived speed). Each entry is the store's per-match table digest and its row count.
type speedThrowDigest struct {
	Rows   int    `json:"rows"`
	Digest string `json:"digest"`
}

// speedThrowDigestPath is the committed fixture: a digest, not a copy of any demo.
const speedThrowDigestPath = "testdata/speed_throw_digest.json"

// updateSpeedThrowDigest re-pins the fixture from this build. Run it only to capture the
// baseline before a change; the commit message carries the justification for any re-pin.
var updateSpeedThrowDigest = flag.Bool("update-speed-throw-digest", false, "regenerate testdata/speed_throw_digest.json")

// TestGoldenSpeedThrowDigest stores the golden demo through the real pipeline and digests the
// tables the speed and throw-snapshot rules write. The digests must equal the committed baseline
// exactly; a difference must be explained in the commit that moves it.
func TestGoldenSpeedThrowDigest(t *testing.T) {
	requireRenderGeometry(t)
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	gst, gid, _, _ := loadGoldenStore(t)
	tables := []string{"encounter_window_samples", "encounter_windows", "aim_shots", "throw_facts"}
	got := map[string]speedThrowDigest{}
	for _, table := range tables {
		digest, n, err := gst.MatchTableDigest(table, gid)
		if err != nil {
			t.Fatalf("digest %s: %v", table, err)
		}
		got[table] = speedThrowDigest{Rows: n, Digest: digest}
	}
	if *updateSpeedThrowDigest {
		raw, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(speedThrowDigestPath, append(raw, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(speedThrowDigestPath) //nolint:gosec // fixed testdata path
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var want map[string]speedThrowDigest
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	for _, table := range tables {
		if got[table] != want[table] {
			t.Errorf("%s = %+v, want %+v", table, got[table], want[table])
		}
	}
}
