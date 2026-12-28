package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// cancelStagingRoots lists the staging roots left in the data root.
func cancelStagingRoots(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(data.RootDir())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), stagingPrefix) {
			out = append(out, e.Name())
		}
	}
	return out
}

// TestCancelBeforePromoteLeavesLiveAndDatabaseUntouched: a read cancelled while its steps run promotes
// nothing (the live files keep their old content), writes no database row, reports Cancelled and removes
// its staging root.
func TestCancelBeforePromoteLeavesLiveAndDatabaseUntouched(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedRunLive(t, live)
	st := openGateStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	installRunFixture(t, runFixture{
		pack:    runPack("de_mirage"),
		weapons: runWeapons(),
		// The weapons step is the last one: the cancel lands after the map pack and icon steps wrote their staged files.
		duringSteps: cancel,
	})

	rep := runCS2ExtractionEnding(ctx, "/fake/cs2", runSelection, nil, nil, st, nil, nil, nil)
	if !rep.Cancelled {
		t.Fatalf("cancelled run did not report Cancelled: %+v", rep)
	}
	if rep.PromoteError != "" || rep.DBError != "" {
		t.Errorf("cancelled run reported promote=%q db=%q, want none", rep.PromoteError, rep.DBError)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Icons, "ak47.svg")); got != "icons old" {
		t.Errorf("live icon = %q after a cancelled read, want the old data", got)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, "de_dust2", "meta.json")); got != "maps old" {
		t.Errorf("live map pack = %q after a cancelled read, want the old data", got)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, runMap, "logo.svg")); got != "<absent>" {
		t.Errorf("the staged map of a cancelled read reached the live data: %q", got)
	}
	if p, z, w, pr := dbRowCounts(t, st); p+z+w+pr != 0 {
		t.Errorf("database rows after a cancelled read = %d, want none", p+z+w+pr)
	}
	if _, pending, err := st.ExtractionPending(); err != nil || pending {
		t.Errorf("pending after a cancelled read = %v (%v), want none", pending, err)
	}
	if left := cancelStagingRoots(t); len(left) != 0 {
		t.Errorf("staging roots left after a cancelled read: %v", left)
	}
}

// TestCancelAfterPromoteBeganCompletes: a cancel that arrives once the commit has started is not honoured.
// The run promotes, writes its database rows and reports success.
func TestCancelAfterPromoteBeganCompletes(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedRunLive(t, live)
	st := openGateStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	installRunFixture(t, runFixture{pack: runPack("de_mirage"), weapons: runWeapons()})

	progress := func(family, stage string, done, total int) {
		// The promote family's first announcement is made inside the commit, after the last cancel check.
		if family == assetFamilyPromote && done == 0 {
			cancel()
		}
	}
	rep := runCS2ExtractionEnding(ctx, "/fake/cs2", runSelection, progress, nil, st, nil, nil, nil)
	if rep.Cancelled {
		t.Fatal("a cancel after the promote began was reported as Cancelled")
	}
	if rep.anyFailed() || rep.PromoteError != "" || rep.DBError != "" {
		t.Fatalf("committed run failed: steps=%+v promote=%q db=%q", rep.Steps, rep.PromoteError, rep.DBError)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, runMap, "logo.svg")); got != "logo new" {
		t.Errorf("live map after the committed run = %q, want the promoted data", got)
	}
	if p, _, _, _ := dbRowCounts(t, st); p != 1 {
		t.Errorf("map pack rows after the committed run = %d, want 1", p)
	}
	if left := cancelStagingRoots(t); len(left) != 0 {
		t.Errorf("staging roots left after the committed run: %v", left)
	}
}
