package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// runMap is the one map the fixtures extract (its files are written under it).
const runMap = "de_mirage"

// runFixture replaces every install read of a run with a fixed result, so a run's staging, steps,
// promote and database apply are exercised without a CS2 install. Restored on cleanup.
type runFixture struct {
	pack       mappack.PackRecord // the record the map pack step returns
	weapons    mappack.WeaponData // the weapon payload the weapons step returns
	weaponErr  error              // when set, the weapons step fails
	breakIcons bool               // when set, the icons output is removed after it is written, so promote fails
	// geoMaps is the geometry step's written maps; nil defaults to the one
	// map the fixture extracts. An empty slice is a run whose geometry step
	// wrote nothing.
	geoMaps []string
	// geoErrors are the geometry step's failures (GeometryOutcome.Errors).
	geoErrors []string
	// duringSteps runs inside the weapons read, after the pack step: the database state a step sees.
	duringSteps func()
}

func installRunFixture(t *testing.T, f runFixture) {
	t.Helper()
	prevMaps, prevIcons, prevSounds, prevWeapons := extractMapPacks, extractIcons, extractSounds, extractWeaponData
	t.Cleanup(func() {
		extractMapPacks, extractIcons, extractSounds, extractWeaponData = prevMaps, prevIcons, prevSounds, prevWeapons
	})
	extractMapPacks = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]mappack.ExtractResult, mappack.GeometryOutcome, []string, error) {
		dir := filepath.Join(outDir, runMap)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeStagingTestFile(t, filepath.Join(dir, "logo.svg"), "logo new")
		res := []mappack.ExtractResult{{Map: runMap, Record: f.pack}}
		geo := mappack.GeometryOutcome{Maps: f.geoMaps, Errors: f.geoErrors}
		if f.geoMaps == nil {
			geo.Maps = []string{runMap}
		}
		return res, geo, nil, nil
	}
	extractIcons = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]string, []string, error) {
		writeStagingTestFile(t, filepath.Join(outDir, "ak47.svg"), "icons new")
		if f.breakIcons {
			if err := os.RemoveAll(outDir); err != nil {
				t.Fatal(err)
			}
		}
		return []string{"ak47"}, nil, nil
	}
	extractSounds = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]string, []string, error) {
		return nil, nil, nil
	}
	extractWeaponData = func(cs2Dir string, opts ...mappack.ExtractOption) (mappack.WeaponData, error) {
		if f.duringSteps != nil {
			f.duringSteps()
		}
		if f.weaponErr != nil {
			return mappack.WeaponData{}, f.weaponErr
		}
		return f.weapons, nil
	}
}

// runPack is the map record of the fixtures: de_mirage with one extracted zone.
func runPack(mapName string) mappack.PackRecord {
	return mappack.PackRecord{
		Pack:  models.MapPack{Map: mapName, Radar: `{"pos_x":-3230}`, Sites: "[]", Spawns: "[]"},
		Zones: []models.Zone{{Name: "A", Polygon: [][2]float64{{0, 0}, {10, 0}, {10, 10}}}},
	}
}

// runWeapons is the weapon payload of the fixtures: one weapon, two prices.
func runWeapons() mappack.WeaponData {
	return mappack.WeaponData{
		Stats:  map[string]data.WeaponStats{"weapon_ak47": {MaxRunSpeed: 215, MoveInaccuracy: 0.175}},
		Prices: map[string]int{"AK-47": 2700, "MP9": 1250},
	}
}

// runSelection is the one-map selection every run test extracts.
var runSelection = mapSelection{Selected: []string{"de_mirage"}}

// seedRunLive writes the old live data the promote replaces: one map pack file and one icon.
func seedRunLive(t *testing.T, live extractDirs) {
	t.Helper()
	seedLiveFamilies(t, live, "old")
}

// dbRowCounts reports what the database holds for the extraction's families.
func dbRowCounts(t *testing.T, st *store.Store) (packs, zones, weapons, prices int) {
	t.Helper()
	names, err := st.MapPackNames()
	if err != nil {
		t.Fatal(err)
	}
	sets, err := st.ListZoneSets("de_mirage", []string{"extracted"})
	if err != nil {
		t.Fatal(err)
	}
	facts, err := st.WeaponFacts()
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.EquipmentPrices()
	if err != nil {
		t.Fatal(err)
	}
	return len(names), len(sets), len(facts), len(p)
}

// TestRunWritesDatabaseAfterPromote: the steps write nothing to the database; the run applies the
// whole payload after promote, before its closing payload, in one transaction.
func TestRunWritesDatabaseAfterPromote(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedRunLive(t, live)
	st := openGateStore(t)

	var duringSteps []int
	count := func() {
		p, z, w, pr := dbRowCounts(t, st)
		duringSteps = append(duringSteps, p+z+w+pr)
	}
	installRunFixture(t, runFixture{
		pack:        runPack("de_mirage"),
		weapons:     runWeapons(),
		duringSteps: count,
	})

	var closingDB [4]int
	var closingLive string
	progress := func(family, stage string, done, total int) {
		// The install's closing payload (done == total): after the database apply.
		if family == assetFamilyPromote && done == promoteStages {
			closingLive = readStagingTestFile(t, filepath.Join(live.Maps, "de_mirage", "logo.svg"))
			p, z, w, pr := dbRowCounts(t, st)
			closingDB = [4]int{p, z, w, pr}
		}
	}
	rep := runCS2Extraction(context.Background(), "/fake/cs2", runSelection, progress, nil, st, nil, nil)
	if rep.anyFailed() || rep.PromoteError != "" || rep.DBError != "" {
		t.Fatalf("run failed: steps=%+v promote=%q db=%q", rep.Steps, rep.PromoteError, rep.DBError)
	}
	if !slices.Equal(duringSteps, []int{0}) {
		t.Errorf("database rows seen during the steps = %v, want none", duringSteps)
	}
	if closingLive != "logo new" {
		t.Errorf("live radar at the closing payload = %q, want the promoted run", closingLive)
	}
	if closingDB != [4]int{1, 1, 1, 2} {
		t.Errorf("database at the closing payload (packs, zone sets, weapons, prices) = %v, want all written", closingDB)
	}
	if p, _, _, _ := dbRowCounts(t, st); p != 1 {
		t.Errorf("map pack rows after the run = %d, want 1", p)
	}
	if _, pending, err := st.ExtractionPending(); err != nil || pending {
		t.Errorf("pending after a complete run = %v (%v), want none", pending, err)
	}
}

// TestRunFailingAfterPacksWritesNoRows: a run whose weapons step fails after the map pack step
// writes no database rows and promotes nothing.
func TestRunFailingAfterPacksWritesNoRows(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedRunLive(t, live)
	st := openGateStore(t)
	installRunFixture(t, runFixture{
		pack:      runPack("de_mirage"),
		weaponErr: errors.New("weapons: no m_nPrice on any loadout item"),
	})

	rep := runCS2Extraction(context.Background(), "/fake/cs2", runSelection, nil, nil, st, nil, nil)
	if !rep.Failed(stepNameWeapons) {
		t.Fatalf("weapons step did not fail: %+v", rep.Steps)
	}
	if p, z, w, pr := dbRowCounts(t, st); p+z+w+pr != 0 {
		t.Errorf("database rows after a failed run = packs %d zone sets %d weapons %d prices %d, want none", p, z, w, pr)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, "de_dust2", "meta.json")); got != "maps old" {
		t.Errorf("live data changed by a failed run: %q", got)
	}
}

// TestRunPromoteFailureWritesNoRows: when promote fails after the steps succeeded, the database
// payload is not applied and the live files keep the previous data.
func TestRunPromoteFailureWritesNoRows(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedRunLive(t, live)
	st := openGateStore(t)
	installRunFixture(t, runFixture{
		pack:       runPack("de_mirage"),
		weapons:    runWeapons(),
		breakIcons: true, // the staged icons vanish, so promote's rename of the icons unit fails
	})

	rep := runCS2Extraction(context.Background(), "/fake/cs2", runSelection, nil, nil, st, nil, nil)
	if rep.PromoteError == "" {
		t.Fatalf("PromoteError empty, want the failed promote reported")
	}
	if rep.DBError != "" {
		t.Errorf("DBError = %q, want none (the database is not reached after a failed promote)", rep.DBError)
	}
	if p, z, w, pr := dbRowCounts(t, st); p+z+w+pr != 0 {
		t.Errorf("database rows after a failed promote = packs %d zone sets %d weapons %d prices %d, want none", p, z, w, pr)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, "de_dust2", "meta.json")); got != "maps old" {
		t.Errorf("live map data after a failed promote = %q, want the previous data", got)
	}
}

// TestRunRepublishesMapGeometryHashesAfterPromote: the run's completion
// point for the render geometry — once the staged files are live, every map
// the geometry step rewrote gets its content hash republished
// (publishGeometryHashes), so that map's matches read behind instead of
// keeping an EncounterBuild stamp that names the old geometry.
func TestRunRepublishesMapGeometryHashesAfterPromote(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedRunLive(t, live)
	st := openGateStore(t)
	installRunFixture(t, runFixture{pack: runPack(runMap), weapons: runWeapons()})

	// The map's render geometry in the LIVE data (the fixture's geometry
	// step reports the map as written; the carried-over files survive
	// promote).
	renderDir := data.RenderGeometryDir()
	if err := os.MkdirAll(renderDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(renderDir, runMap+".render"), []byte("render geometry"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(renderDir, runMap+".doors"), []byte("door geometry"), 0o644); err != nil {
		t.Fatal(err)
	}
	// What an earlier export published: a different value, so the run's
	// republish is observable.
	if err := st.PublishMapGeometryHash(runMap, "geometry-before-this-run"); err != nil {
		t.Fatalf("PublishMapGeometryHash: %v", err)
	}

	rep := runCS2Extraction(context.Background(), "/fake/cs2", runSelection, nil, nil, st, nil, nil)
	if rep.anyFailed() || rep.PromoteError != "" || rep.DBError != "" {
		t.Fatalf("run failed: steps=%+v promote=%q db=%q", rep.Steps, rep.PromoteError, rep.DBError)
	}
	want, err := encounter.GeometryContentHash(renderDir, runMap)
	if err != nil {
		t.Fatalf("GeometryContentHash: %v", err)
	}
	res, err := st.RunReadOnly(`SELECT hash FROM map_geometry_hashes WHERE map = ?`, []any{runMap}, -1, 0)
	if err != nil {
		t.Fatalf("read the published hash: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("published geometry hash rows for %s = %d, want 1", runMap, len(res.Rows))
	}
	if got := fmt.Sprint(res.Rows[0][0]); got != want {
		t.Errorf("published geometry hash after the run = %q, want %q (the export's republish)", got, want)
	}
}

// TestExtractOutcomeFlagsGeometryOnlyWhenTheGeometryStepWrites pins the
// outcome flag the frontend's extractAll reads to kick the one background
// recompute (geometryChanged): it is set only when the run actually rewrote
// a map's render and door geometry and promoted it — never for a run whose
// geometry step wrote nothing, and never for a run that failed before
// promote.
func TestExtractOutcomeFlagsGeometryOnlyWhenTheGeometryStepWrites(t *testing.T) {
	geometryRun := func() runFixture {
		return runFixture{pack: runPack(runMap), weapons: runWeapons()}
	}
	cases := []struct {
		name    string
		fixture runFixture
		want    bool
	}{
		{name: "the geometry step wrote a map", fixture: geometryRun(), want: true},
		{name: "the geometry step wrote nothing", fixture: func() runFixture {
			f := geometryRun()
			f.geoMaps = []string{}
			return f
		}(), want: false},
		{name: "the geometry step failed before promote", fixture: func() runFixture {
			f := geometryRun()
			// A fatal (non map-named) geometry error fails the step, so the
			// run is never promoted — nothing was written.
			f.geoErrors = []string{"render: the map resource is missing"}
			return f
		}(), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useTempXDG(t)
			if err := data.EnsureDirs(); err != nil {
				t.Fatal(err)
			}
			seedRunLive(t, dirsUnder(data.RootDir()))
			st := openGateStore(t)
			installRunFixture(t, tc.fixture)

			rep := runCS2Extraction(context.Background(), "/fake/cs2", runSelection, nil, nil, st, nil, nil)
			if rep.GeometryChanged != tc.want {
				t.Errorf("GeometryChanged = %v, want %v (steps=%+v promote=%q db=%q)",
					rep.GeometryChanged, tc.want, rep.Steps, rep.PromoteError, rep.DBError)
			}
		})
	}
}

// TestRunDatabaseApplyFailureIsRunError: the files promote, the database apply fails: the run
// reports a DB error, the pending marker keeps the asset check incomplete, and a later run that
// applies clears the marker.
func TestRunDatabaseApplyFailureIsRunError(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedRunLive(t, live)
	st := openGateStore(t)

	bad := runPack("de_mirage")
	bad.Pack.Map = "not_an_official_map" // the pack write rejects it: the whole apply rolls back
	installRunFixture(t, runFixture{pack: bad, weapons: runWeapons()})

	rep := runCS2Extraction(context.Background(), "/fake/cs2", runSelection, nil, nil, st, nil, nil)
	if rep.PromoteError != "" {
		t.Fatalf("PromoteError = %q, want none (the files promote)", rep.PromoteError)
	}
	if rep.DBError == "" {
		t.Fatal("DBError empty, want the database failure reported as a run error")
	}
	if got := readStagingTestFile(t, filepath.Join(live.Maps, "de_mirage", "logo.svg")); got != "logo new" {
		t.Errorf("live radar = %q, want the promoted files", got)
	}
	if p, z, w, pr := dbRowCounts(t, st); p+z+w+pr != 0 {
		t.Errorf("database rows after a failed apply = packs %d zone sets %d weapons %d prices %d, want none (one transaction)", p, z, w, pr)
	}
	if _, pending, err := st.ExtractionPending(); err != nil || !pending {
		t.Fatalf("pending after a failed apply = %v (%v), want the run recorded as pending", pending, err)
	}
	if c := checkAssets(st); c.Applied || c.complete() {
		t.Errorf("asset check after a failed apply: applied=%v complete=%v, want incomplete", c.Applied, c.complete())
	}

	// A later run that applies its payload clears the pending record.
	installRunFixture(t, runFixture{pack: runPack("de_mirage"), weapons: runWeapons()})
	rep = runCS2Extraction(context.Background(), "/fake/cs2", runSelection, nil, nil, st, nil, nil)
	if rep.anyFailed() || rep.DBError != "" {
		t.Fatalf("second run failed: %+v db=%q", rep.Steps, rep.DBError)
	}
	if _, pending, err := st.ExtractionPending(); err != nil || pending {
		t.Errorf("pending after the applying run = %v (%v), want cleared", pending, err)
	}
}

// TestZeroMapRunOpensTheMapGate pins that a successful run with no selected
// maps is a valid extraction and opens the map part of the gate: first-run is
// not trapped with zero maps. Before the run the gate stays closed.
func TestZeroMapRunOpensTheMapGate(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openGateStore(t)
	if c := checkAssets(st); c.Packs || c.Shapes {
		t.Fatalf("empty data: Packs=%v Shapes=%v, want the map part closed", c.Packs, c.Shapes)
	}
	installRunFixture(t, runFixture{weapons: runWeapons()})
	extractMapPacks = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]mappack.ExtractResult, mappack.GeometryOutcome, []string, error) {
		return nil, mappack.GeometryOutcome{}, nil, nil
	}
	rep := runCS2Extraction(context.Background(), "/fake/cs2", mapSelection{Selected: []string{}}, nil, nil, st, nil, nil)
	if rep.anyFailed() || rep.PromoteError != "" || rep.DBError != "" {
		t.Fatalf("zero-map run failed: steps=%+v promote=%q db=%q", rep.Steps, rep.PromoteError, rep.DBError)
	}
	for _, step := range rep.Steps {
		if (step.Name == stepNameMapPacks || step.Name == stepNameRender) && !step.Skipped {
			t.Errorf("%s Skipped = false after a zero-map run, want true", step.Name)
		}
		if (step.Name == "icons" || step.Name == "sounds" || step.Name == "weapons") && step.Skipped {
			t.Errorf("%s Skipped = true, want the step to run", step.Name)
		}
	}
	if p, _, _, _ := dbRowCounts(t, st); p != 0 {
		t.Errorf("map pack rows after a zero-map run = %d, want 0", p)
	}
	if !zeroMapRunApplied(st) {
		t.Error("zeroMapRunApplied = false after a zero-map run, want true")
	}
	if c := checkAssets(st); !c.Packs || !c.Shapes {
		t.Errorf("after a zero-map run: Packs=%v Shapes=%v, want both true", c.Packs, c.Shapes)
	}
}

// TestZeroMapGateNeedsWeaponsAndNoPendingRun: a zero-map run opens the map gate
// only when it is a valid one. A pending database record (the last apply failed)
// and a run whose weapon step failed both keep the gate closed.
func TestZeroMapGateNeedsWeaponsAndNoPendingRun(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openGateStore(t)

	installRunFixture(t, runFixture{weapons: runWeapons()})
	extractMapPacks = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]mappack.ExtractResult, mappack.GeometryOutcome, []string, error) {
		return nil, mappack.GeometryOutcome{}, nil, nil
	}
	if rep := runCS2Extraction(context.Background(), "/fake/cs2", mapSelection{Selected: []string{}}, nil, nil, st, nil, nil); rep.anyFailed() {
		t.Fatalf("zero-map run failed: %+v", rep.Steps)
	}
	if !zeroMapRunApplied(st) {
		t.Fatal("setup: the zero-map run did not open the gate")
	}

	if err := st.MarkExtractionPending("simulated failed apply"); err != nil {
		t.Fatal(err)
	}
	if zeroMapRunApplied(st) {
		t.Error("zeroMapRunApplied = true with a pending run, want false")
	}
	if c := checkAssets(st); c.Packs || c.Shapes {
		t.Errorf("pending run: Packs=%v Shapes=%v, want the map part closed", c.Packs, c.Shapes)
	}
}

// TestZeroMapGateStaysClosedWithoutWeapons: a zero-map run whose weapon step fails
// is not a valid run, so the map part of the gate stays closed.
func TestZeroMapGateStaysClosedWithoutWeapons(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openGateStore(t)
	installRunFixture(t, runFixture{weapons: runWeapons(), weaponErr: errors.New("weapon step failed")})
	extractMapPacks = func(cs2Dir, outDir string, opts ...mappack.ExtractOption) ([]mappack.ExtractResult, mappack.GeometryOutcome, []string, error) {
		return nil, mappack.GeometryOutcome{}, nil, nil
	}
	rep := runCS2Extraction(context.Background(), "/fake/cs2", mapSelection{Selected: []string{}}, nil, nil, st, nil, nil)
	if !rep.Failed("weapons") {
		t.Fatalf("setup: weapon step did not fail: %+v", rep.Steps)
	}
	if zeroMapRunApplied(st) {
		t.Error("zeroMapRunApplied = true after a failed weapon step, want false")
	}
	if c := checkAssets(st); c.Packs || c.Shapes {
		t.Errorf("failed weapon step: Packs=%v Shapes=%v, want the map part closed", c.Packs, c.Shapes)
	}
}

// assetRecords reports each asset family's recorded extractor version ("0" when it has no record).
func assetRecords(t *testing.T, st *store.Store) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, family := range store.AssetFamilies() {
		v, ok, err := st.AssetExtractorVersion(family)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			out[family] = "0"
			continue
		}
		out[family] = fmt.Sprint(v)
	}
	return out
}

// TestRunRecordsAssetExtractorVersion: a complete read writes the extractor version that made the icons and
// sounds (mappack.ExtractorVersion, 1) in the same transaction as its payload.
func TestRunRecordsAssetExtractorVersion(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	seedRunLive(t, dirsUnder(data.RootDir()))
	st := openGateStore(t)
	installRunFixture(t, runFixture{pack: runPack("de_mirage"), weapons: runWeapons()})
	rep := runCS2Extraction(context.Background(), "/fake/cs2", runSelection, nil, nil, st, nil, nil)
	if rep.anyFailed() || rep.PromoteError != "" || rep.DBError != "" {
		t.Fatalf("run failed: steps=%+v promote=%q db=%q", rep.Steps, rep.PromoteError, rep.DBError)
	}
	want := map[string]string{"icons": "1", "sounds": "1"}
	if got := assetRecords(t, st); !maps.Equal(got, want) {
		t.Errorf("asset extractor versions after a read = %v, want %v", got, want)
	}
	if stale := staleAssetFamilies(st); len(stale) != 0 {
		t.Errorf("stale families right after a read = %v, want none", stale)
	}
}

// TestFailedRunKeepsAssetRecord: a read that fails writes no asset record, so the previous one stays.
func TestFailedRunKeepsAssetRecord(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	seedRunLive(t, dirsUnder(data.RootDir()))
	st := openGateStore(t)
	if _, err := st.ApplyExtraction(store.ExtractionWrite{AssetVersion: 2}); err != nil {
		t.Fatal(err)
	}
	installRunFixture(t, runFixture{pack: runPack("de_mirage"), weapons: runWeapons(), weaponErr: errors.New("boom")})
	if rep := runCS2Extraction(context.Background(), "/fake/cs2", runSelection, nil, nil, st, nil, nil); !rep.anyFailed() {
		t.Fatal("the weapons failure did not fail the run")
	}
	want := map[string]string{"icons": "2", "sounds": "2"}
	if got := assetRecords(t, st); !maps.Equal(got, want) {
		t.Errorf("asset extractor versions after a failed read = %v, want the old %v", got, want)
	}
}

// TestMissingAssetRecordIsNotStale: a store with no asset record reads as the first extractor's version, so
// the families are current and no re-read is asked for.
func TestMissingAssetRecordIsNotStale(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openGateStore(t)
	if got := assetRecords(t, st); !maps.Equal(got, map[string]string{"icons": "0", "sounds": "0"}) {
		t.Fatalf("precondition: records = %v, want none", got)
	}
	if stale := staleAssetFamilies(st); len(stale) != 0 {
		t.Errorf("stale families with no record = %v, want none", stale)
	}
	if c := checkAssets(st); len(c.StaleAssets) != 0 {
		t.Errorf("checkAssets.StaleAssets with no record = %v, want none", c.StaleAssets)
	}
}

// TestOtherAssetVersionIsStaleAndLeavesFilesAlone: a record that is not this build's extractor version marks
// its family stale (the setup screen's staleness, not a missing family: the import gate still passes), and
// the check changes no file and no record.
func TestOtherAssetVersionIsStaleAndLeavesFilesAlone(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	live := dirsUnder(data.RootDir())
	seedRunLive(t, live)
	st := openGateStore(t)
	missingWithoutRecord := checkAssets(st).missing
	if _, err := st.ApplyExtraction(store.ExtractionWrite{AssetVersion: mappack.ExtractorVersion + 1}); err != nil {
		t.Fatal(err)
	}
	before := readStagingTestFile(t, filepath.Join(live.Icons, "ak47.svg"))
	c := checkAssets(st)
	if want := []string{"icons", "sounds"}; !slices.Equal(c.StaleAssets, want) {
		t.Errorf("stale families = %v, want %v", c.StaleAssets, want)
	}
	if !slices.Equal(c.missing, missingWithoutRecord) {
		t.Errorf("missing with a stale record = %v, want the same as without one (%v): staleness must not gate imports", c.missing, missingWithoutRecord)
	}
	if got := readStagingTestFile(t, filepath.Join(live.Icons, "ak47.svg")); got != before {
		t.Error("the staleness check changed an icon file")
	}
	if got := assetRecords(t, st); !maps.Equal(got, map[string]string{"icons": "2", "sounds": "2"}) {
		t.Errorf("records after the check = %v, want unchanged", got)
	}
}
