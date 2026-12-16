package writeback_test

// The journal upgrade fixture (write-back plan §7 step 3.8): committed
// bytes for the journal's first pinned generation — testdata/v1.wbj plus
// its spilled payload under testdata/wbj/ — replayed into a fresh schema
// by TestReplayV1Journal. It is a compatibility tripwire, not a
// migration: there is exactly one format today, and the fixture pins it,
// so a change to the record framing, a payload's JSON shape or a kind's
// record version shows up here as a failing replay and has to be made
// deliberately (golden-fixture rule: regenerate only with -update, and
// explain the diff).
//
// Regenerate deliberately:
//
//	go test ./internal/writeback -run TestGenerateV1JournalFixture -update
//
// The generator is deterministic: the manifest below fixes every seq,
// tenant, key and version, payloads are built from constant data
// (fixtureEvent/fixtureRound are pure functions of their index, the
// extraction stamp is a time.Date constant — never time.Now), json.Marshal
// walks structs in declaration order (no maps), and the spill's zstd
// frame carries no timestamp — so regenerating over unchanged code writes
// the byte-identical files and git diff on testdata/ stays empty.
//
// The test lives in the external test package because replay is the
// store's: store.Open replays the journal into the fresh schema (the
// package under test never imports the store). Importing the store here
// also runs its init, which registers every kind the fixture carries.

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// updateV1Journal follows the repo's golden-fixture flag convention
// (internal/integration's -update): without it the generator skips, and
// only a deliberate run rewrites the committed bytes.
var updateV1Journal = flag.Bool("update", false, "regenerate testdata/v1.wbj and its spill files")

// The fixture's files, in the data-dir layout the journal uses (the
// journal beside the library, its spills under wbj/<seq>.bin).
const (
	fixtureJournalFile = "testdata/v1.wbj"
	fixtureSpillDir    = "testdata/wbj"
)

// The values every record and assertion shares. The ids are explicit in
// the payloads (plan 4.5 item 2: a create takes its id from the
// allocator at enqueue, so replay inserts the same row) — fixtureMetricID
// sits well above the schema's seeded builtin metric ids, so the explicit
// insert can never collide with them and the fixture does not depend on
// how many builtins ship.
const (
	fixtureMatchID    int64 = 1
	fixtureJobID      int64 = 1
	fixtureMetricID   int64 = 10000
	fixtureMetricName       = "v1_fixture_metric"
	fixtureMetricExpr       = "SELECT COUNT(*) FROM events WHERE match_id = :match_id"
	// fixtureMetricRunExpr deliberately differs from the macro form: the
	// stored run_expr can only read it back off the record (the payload's
	// json:"-" inputs ride their own fields), never from Expr.
	fixtureMetricRunExpr = "SELECT COUNT(*) FROM events WHERE match_id = ?"

	fixtureMatchPath = "/demos/v1-fixture.dem"
	fixtureMatchSHA  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	fixtureMatchSize = int64(4096)
	fixtureMap       = "de_v1fixture"

	fixtureRounds = 24
	// fixtureEvents sizes the spilled payload: with the event shape below
	// the save-extracted JSON lands comfortably over SpillThreshold, so
	// the spill path is pinned alongside the inline record path.
	fixtureEvents = 1600

	fixtureJobKind = "import"

	fixturePlacementSurface   = "match-view"
	fixturePlacementComponent = "profile"
	fixturePlacementProps     = `{"tab":"overview"}`

	// The extraction stamp is a constant, never time.Now: the payload
	// bytes must not move between generator runs.
	fixtureExtractedAtYear, fixtureExtractedAtMonth, fixtureExtractedAtDay = 2026, 6, 15
)

// v1FixtureRecord is one record of the committed fixture: the manifest
// TestReplayV1Journal pins the on-disk bytes against, and the list
// TestGenerateV1JournalFixture queues. The tenants are the labels the
// store's admissions put on their ops (the record carries the op's
// tenant), the keys are the ones those ops enqueue with, and the version
// is the registry's for every kind — a deliberate kind-version move
// updates this table and regenerates the fixture together.
type v1FixtureRecord struct {
	seq     uint64
	kind    string
	tenant  string
	key     string
	version int
	spilled bool
	build   func(t *testing.T) []byte
}

// v1FixtureRecords is the fixture's manifest, in seq order.
func v1FixtureRecords() []v1FixtureRecord {
	return []v1FixtureRecord{
		{seq: 1, kind: "create-match-row", tenant: "couldn't create the match", version: 1,
			build: func(t *testing.T) []byte {
				return mustJSON(t, createMatchRowPayload{
					Path: fixtureMatchPath, SHA: fixtureMatchSHA, Size: fixtureMatchSize, ID: fixtureMatchID,
				})
			}},
		// The spilled record: over SpillThreshold, so its payload leaves
		// the journal file for wbj/2.bin.
		{seq: 2, kind: "save-extracted", tenant: "saving the match data", version: 1, spilled: true,
			build: func(t *testing.T) []byte {
				b := mustJSON(t, saveExtractedPayload{MatchID: fixtureMatchID, EM: fixtureExtractedMatch()})
				if len(b) <= writeback.SpillThreshold {
					t.Fatalf("save-extracted payload is %d bytes, must exceed SpillThreshold (%d) to spill",
						len(b), writeback.SpillThreshold)
				}
				t.Logf("save-extracted payload: %d bytes, over SpillThreshold (%d)", len(b), writeback.SpillThreshold)
				return b
			}},
		{seq: 3, kind: "create-job", tenant: "couldn't create the job", version: 1,
			build: func(t *testing.T) []byte {
				return mustJSON(t, createJobPayload{Kind: fixtureJobKind, Path: fixtureMatchPath, ID: fixtureJobID})
			}},
		// create-job then update-job: the final status can only read "done"
		// if replay applied the two records in seq order.
		{seq: 4, kind: "update-job", tenant: "couldn't update the job", version: 1,
			build: func(t *testing.T) []byte {
				return mustJSON(t, updateJobPayload{
					ID: fixtureJobID, Status: models.JobDone, Stage: models.StageAnalyze, Progress: 1,
				})
			}},
		{seq: 5, kind: "set-placements", tenant: "couldn't save the layout", version: 1,
			build: func(t *testing.T) []byte {
				return mustJSON(t, setPlacementsPayload{
					Surface: fixturePlacementSurface,
					Rows:    []placementPayload{{Component: fixturePlacementComponent, Props: fixturePlacementProps}},
				})
			}},
		// The only keyed record: metric.save enqueues with the metric
		// name as its key, which pins the record's key field.
		{seq: 6, kind: "metric.save", tenant: "metric.save", key: fixtureMetricName, version: 1,
			build: func(t *testing.T) []byte {
				return mustJSON(t, metricSavePayload{
					M: models.MetricRow{
						Name:      fixtureMetricName,
						Title:     "V1 fixture metric",
						ShortName: "v1fix",
						Expr:      fixtureMetricExpr,
						Scope:     "match",
						Format:    "int",
						Direction: "neutral",
						Doc:       "Pinned by the journal upgrade fixture.",
						Origin:    "user",
						Enabled:   true,
					},
					NewID:   fixtureMetricID,
					RunExpr: fixtureMetricRunExpr,
					Touched: []string{"events"},
				})
			}},
	}
}

// fixtureMaxSeq is the highest sequence number the fixture holds; every
// record a later Open leaves in the journal sits above it.
func fixtureMaxSeq() uint64 { return 6 }

// ---- the payload shapes the fixture pins ----

// The mirrors of internal/store's unexported op payloads: the journal
// record carries exactly these JSON objects (json.Marshal of the store's
// own structs produces the same keys, in the same order). Rename or
// retag a payload field in the store and replay decodes a zero value,
// which the assertions below catch — then regenerate deliberately.
type createMatchRowPayload struct {
	Path string
	SHA  string
	Size int64
	ID   int64
}

type saveExtractedPayload struct {
	MatchID int64
	EM      *models.ExtractedMatch
}

type createJobPayload struct {
	Kind string
	Path string
	ID   int64
}

type updateJobPayload struct {
	ID       int64
	Status   string
	Stage    string
	Progress float64
	ErrMsg   string
}

type setPlacementsPayload struct {
	Surface string
	Rows    []placementPayload
}

type placementPayload struct {
	Component string
	Props     string
	Hidden    bool
}

// metricSavePayload mirrors store's metricSaveOp: M, Deps, SemanticBump,
// Ov, NewID, then the json:"-" inputs (RunExpr, Touched) in their own
// fields — the decoder copies them back onto M. Ov is nil (no builtin
// override), which the record still carries as a null field.
type metricSavePayload struct {
	M            models.MetricRow
	Deps         []string
	SemanticBump bool
	Ov           *struct{}
	NewID        int64
	RunExpr      string
	Touched      []string
}

// ---- the extracted match the spilled record carries ----

// fixtureSteamIDs are the participants the event/round rows name.
var fixtureSteamIDs = [2]string{"76561198000000001", "76561198000000002"}

var (
	fixtureEventKinds   = [4]string{"player_death", "player_hurt", "weapon_fire", "bullet_impact"}
	fixtureEventWeapons = [4]string{"ak47", "awp", "deagle", "m4a1"}
	fixtureEventGroups  = [4]string{"head", "chest", "stomach", "left arm"}
	fixtureRoundWinners = [2]string{"ct", "t"}
	fixtureRoundReasons = [2]string{"CTWin", "TerroristsWin"}
	fixtureRoundSites   = [3]string{"", "A", "B"}
)

// fixtureExtractedMatch builds the save-extracted payload: a small but
// complete extract (match header, every counted round, enough events to
// push the payload over SpillThreshold). Pure — no clock, no randomness.
func fixtureExtractedMatch() *models.ExtractedMatch {
	em := &models.ExtractedMatch{
		Match: models.Match{
			Path:           fixtureMatchPath,
			SHA256:         fixtureMatchSHA,
			Size:           fixtureMatchSize,
			Map:            fixtureMap,
			PatchVersion:   14011,
			TickRate:       64,
			DurationTicks:  fixtureEvents * 8,
			PlaybackTimeS:  780.25,
			Frames:         fixtureEvents * 4,
			ServerName:     "v1-fixture.example",
			ClientName:     "v1-fixture",
			GameDir:        "csgo",
			NetProto:       "24",
			RealRounds:     fixtureRounds,
			ScoreCT:        13,
			ScoreT:         11,
			HalfCT:         6,
			HalfT:          6,
			SideSwitches:   1,
			EntityClasses:  4096,
			EndEntityCount: 2048,
			ParserVersion:  "fixture-parser-1",
			ExtractedAt: time.Date(fixtureExtractedAtYear, fixtureExtractedAtMonth, fixtureExtractedAtDay,
				3, 4, 5, 0, time.UTC),
			ParseMS: 4242,
		},
		Rounds: make([]models.Round, fixtureRounds),
		Events: make([]models.Event, fixtureEvents),
	}
	for i := range em.Rounds {
		em.Rounds[i] = fixtureRound(i)
	}
	for i := range em.Events {
		em.Events[i] = fixtureEvent(i)
	}
	return em
}

// fixtureRound is round i's stored facts (pure function of i — the
// generator and the assertions share it).
func fixtureRound(i int) models.Round {
	return models.Round{
		Number:        i + 1,
		Winner:        fixtureRoundWinners[i%2],
		Reason:        fixtureRoundReasons[i%2],
		StartTick:     i * 1000,
		EndTick:       i*1000 + 900,
		MVP:           fixtureSteamIDs[0],
		MVPReason:     "killed 2 enemies",
		EquipCT:       20000 + i*50,
		EquipT:        19500 + i*60,
		BombSite:      fixtureRoundSites[i%3],
		FreezeEndTick: i*1000 + 90,
	}
}

// fixtureEvent is event i's stored facts (pure function of i).
func fixtureEvent(i int) models.Event {
	e := models.Event{
		Seq:           i,
		Tick:          i * 8,
		Round:         1 + i%fixtureRounds,
		Kind:          fixtureEventKinds[i%len(fixtureEventKinds)],
		Attacker:      fixtureSteamIDs[0],
		Victim:        fixtureSteamIDs[1],
		Weapon:        fixtureEventWeapons[i%len(fixtureEventWeapons)],
		Headshot:      i%3 == 0,
		Wallbang:      i%7 == 0,
		ThroughSmoke:  i%11 == 0,
		AssistedFlash: i%13 == 0,
		Distance:      float64(i%50) + 0.5,
		Hitgroup:      fixtureEventGroups[i%len(fixtureEventGroups)],
		Dmg:           15 + i%85,
		VictimHealth:  100 - i%100,
		VictimArmor:   100 - i%50,
		DetailJSON:    fmt.Sprintf(`{"seq":%d}`, i),
	}
	x := float64(i%1000) / 4
	y := float64(i%997) / 4
	z := float64(i%13)*4 + 2
	e.PosX, e.PosY, e.PosZ = &x, &y, &z
	if i%4 == 0 {
		inAir := i%8 == 0
		e.AttackerInAir = &inAir
	}
	return e
}

// mustJSON marshals one payload or fails the test — the generator and
// the fixture's shape depend on it succeeding.
func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal fixture payload (%T): %v", v, err)
	}
	return b
}

// ---- the generator ----

// TestGenerateV1JournalFixture writes the fixture: the journal file and
// every spill file it references, through the same Journal API the
// writer stages records with. It runs only under -update, and replays
// what it just wrote, so a regeneration that does not replay fails here
// instead of landing broken bytes.
func TestGenerateV1JournalFixture(t *testing.T) {
	if !*updateV1Journal {
		t.Skip("the journal fixture is committed testdata; regenerate deliberately with -update")
	}
	dir := t.TempDir()
	journalPath := filepath.Join(dir, "spectra.wbj")
	j, err := writeback.OpenJournal(writeback.JournalOptions{Path: journalPath})
	if err != nil {
		t.Fatalf("open the generating journal: %v", err)
	}
	for _, rec := range v1FixtureRecords() {
		// Version 0 lets Queue stamp the registry's, exactly as the
		// writer's Enqueue does; the manifest's version pins the result.
		wait, qerr := j.Queue(rec.seq, rec.tenant, writeback.Record{
			Kind: rec.kind, Key: rec.key, Payload: rec.build(t),
		})
		if qerr != nil {
			t.Fatalf("queue seq=%d kind=%q: %v", rec.seq, rec.kind, qerr)
		}
		if werr := wait(); werr != nil {
			t.Fatalf("make seq=%d kind=%q durable: %v", rec.seq, rec.kind, werr)
		}
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close the generating journal: %v", err)
	}

	// Exactly one spill file, for the record the manifest marks spilled.
	spills, err := os.ReadDir(filepath.Join(dir, "wbj"))
	if err != nil {
		t.Fatalf("read the generated spills: %v", err)
	}
	if len(spills) != 1 || spills[0].Name() != fmt.Sprintf("%d.bin", fixtureSpillSeq()) {
		names := make([]string, 0, len(spills))
		for _, s := range spills {
			names = append(names, s.Name())
		}
		t.Fatalf("generated spills = %v, want only [%d.bin]", names, fixtureSpillSeq())
	}

	// Install into testdata: the journal's bytes verbatim, the spill
	// directory recreated so no spill of an older generation survives.
	if err := os.RemoveAll(fixtureSpillDir); err != nil {
		t.Fatalf("clear the fixture spill dir: %v", err)
	}
	copyFixtureFile(t, journalPath, fixtureJournalFile)
	spillEntries, err := os.ReadDir(filepath.Join(dir, "wbj"))
	if err != nil {
		t.Fatalf("read the generated spills: %v", err)
	}
	for _, e := range spillEntries {
		copyFixtureFile(t, filepath.Join(dir, "wbj", e.Name()), filepath.Join(fixtureSpillDir, e.Name()))
	}
	jstat, err := os.Stat(fixtureJournalFile)
	if err != nil {
		t.Fatalf("stat the written journal: %v", err)
	}
	sstat, err := os.Stat(filepath.Join(fixtureSpillDir, spills[0].Name()))
	if err != nil {
		t.Fatalf("stat the written spill: %v", err)
	}
	t.Logf("wrote %s (%d bytes) and %s/%s (%d bytes)",
		fixtureJournalFile, jstat.Size(), fixtureSpillDir, spills[0].Name(), sstat.Size())

	// The bytes just written must replay into a fresh schema.
	replayV1Fixture(t)
}

// fixtureSpillSeq is the sequence number the spilled record carries.
func fixtureSpillSeq() uint64 {
	for _, rec := range v1FixtureRecords() {
		if rec.spilled {
			return rec.seq
		}
	}
	panic("writeback: fixture manifest has no spilled record")
}

// copyFixtureFile writes one file into testdata (byte-for-byte; a copy,
// not a rename, because t.TempDir may sit on another filesystem).
func copyFixtureFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(dst), err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatalf("write %s: %v", dst, err)
	}
}

// ---- the replay test ----

// TestReplayV1Journal replays the committed fixture into a fresh schema
// and pins the state it must leave behind: every decoded op applied
// exactly once, in seq order, payload contents intact (spot-checked per
// kind), the applied prefix trimmed from the journal with its spill
// file gone, and both write-back markers at or above the fixture's
// highest seq. A second restart re-applies nothing.
//
// The fixture is absent from a checkout that has no testdata (the golden
// demo's rule): skip with the regeneration command rather than fail.
func TestReplayV1Journal(t *testing.T) {
	if _, err := os.Stat(fixtureJournalFile); err != nil {
		t.Skipf("journal fixture %s is absent (%v) — create it with: go test ./internal/writeback -run TestGenerateV1JournalFixture -update",
			fixtureJournalFile, err)
	}
	replayV1Fixture(t)
}

// replayV1Fixture runs the fixture through a fresh schema and asserts
// the result. The sequence mirrors how such a database comes to exist:
// a first open creates the schema and its marker row (plan 3.4 — the
// row is born with the schema), its own Open-time repair records leave
// with the baseline journal, and the fixture's bytes then become the
// whole journal over markers reset to (0, 0) — a fresh schema with
// nothing applied, which is the state the fixture replays from. (A
// journal over a database with NO marker row refuses by design — plan
// 3.4's guard — so the marker row has to exist first.)
func replayV1Fixture(t *testing.T) {
	t.Helper()
	fixtureBefore := readFixtureFiles(t)

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "spectra.db")

	// 1 — the fresh schema and its marker row.
	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("baseline open (fresh schema): %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("baseline close: %v", err)
	}
	rawExec(t, dbPath, `UPDATE writeback_applied SET durable_seq = 0, batch_seq = 0`)

	// 2 — the fixture's bytes are the journal: the baseline journal and
	// its spill directory leave, the committed files arrive.
	journal := filepath.Join(dir, "spectra.wbj")
	spillDir := filepath.Join(dir, "wbj")
	if err := os.Remove(journal); err != nil {
		t.Fatalf("remove the baseline journal: %v", err)
	}
	if err := os.RemoveAll(spillDir); err != nil {
		t.Fatalf("remove the baseline spill dir: %v", err)
	}
	copyFixtureFile(t, fixtureJournalFile, journal)
	fixtureSpills := readFixtureSpills(t)
	for name, b := range fixtureSpills {
		copyFixtureBytes(t, b, filepath.Join(spillDir, name))
	}

	// 3 — pin the fixture's own records before anything replays them:
	// seq, kind, tenant, key, version, spilled — and the spilled payload
	// back over the threshold after its CRC passed.
	inspectFixtureJournal(t, journal, spillDir)

	// 4 — replay.
	s2, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("replay open: %v", err)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("close after replay: %v", err)
	}
	assertV1Replayed(t, dbPath)
	assertV1JournalTrimmed(t, journal, spillDir)

	// 5 — exactly once: a second restart re-applies nothing.
	s3, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	if err := s3.Close(); err != nil {
		t.Fatalf("close after second open: %v", err)
	}
	assertV1Replayed(t, dbPath)
	assertV1JournalTrimmed(t, journal, spillDir)

	// 6 — replaying never touched the committed fixture.
	fixtureAfter := readFixtureFiles(t)
	if !reflect.DeepEqual(fixtureBefore, fixtureAfter) {
		t.Error("the committed fixture changed under the replay test")
	}
}

// inspectFixtureJournal opens the journal copy (the store has not run
// yet) and pins every record against the manifest.
func inspectFixtureJournal(t *testing.T, journal, spillDir string) []writeback.JournalRecord {
	t.Helper()
	j, err := writeback.OpenJournal(writeback.JournalOptions{Path: journal, SpillDir: spillDir})
	if err != nil {
		t.Fatalf("open the fixture journal for inspection: %v", err)
	}
	recs := j.Records()
	if err := j.Close(); err != nil {
		t.Fatalf("close the inspected journal: %v", err)
	}
	manifest := v1FixtureRecords()
	if len(recs) != len(manifest) {
		t.Fatalf("fixture holds %d records, manifest declares %d", len(recs), len(manifest))
	}
	for i, want := range manifest {
		got := recs[i]
		if got.Seq != want.seq {
			t.Errorf("record %d: seq=%d, want %d", i, got.Seq, want.seq)
		}
		if got.Kind != want.kind {
			t.Errorf("record seq=%d: kind=%q, want %q", got.Seq, got.Kind, want.kind)
		}
		if got.Tenant != want.tenant {
			t.Errorf("record seq=%d: tenant=%q, want %q", got.Seq, got.Tenant, want.tenant)
		}
		if got.Key != want.key {
			t.Errorf("record seq=%d: key=%q, want %q", got.Seq, got.Key, want.key)
		}
		if got.Version != want.version {
			t.Errorf("record seq=%d kind=%q: version=%d, want %d (a kind-version move is deliberate: update the manifest and regenerate)",
				got.Seq, got.Kind, got.Version, want.version)
		}
		if got.Spilled != want.spilled {
			t.Errorf("record seq=%d kind=%q: spilled=%v, want %v", got.Seq, got.Kind, got.Spilled, want.spilled)
		}
		// The record path holds payloads at or under the threshold, the
		// spill path everything above it — both halves pinned here.
		if want.spilled {
			if len(got.Payload) <= writeback.SpillThreshold {
				t.Errorf("record seq=%d: spilled payload is %d bytes, want over SpillThreshold (%d)",
					got.Seq, len(got.Payload), writeback.SpillThreshold)
			}
		} else if len(got.Payload) > writeback.SpillThreshold {
			t.Errorf("record seq=%d: inline payload is %d bytes, want at most SpillThreshold (%d)",
				got.Seq, len(got.Payload), writeback.SpillThreshold)
		}
	}
	return recs
}

// assertV1Replayed pins the database state every fixture record must
// have produced — one row (or count) per record, with payload contents
// spot-checked, read over a bare connection once the store is closed.
func assertV1Replayed(t *testing.T, dbPath string) {
	t.Helper()
	queryFixtureDB(t, dbPath, func(db *sql.DB) {
		// create-match-row: the lifecycle row, with save-extracted's
		// header update on top of it. The status reads failed because
		// the restart repair runs AFTER replay (Open's order) and flips
		// a parsing row no live job owns.
		var n int
		queryFixtureInt(t, db, `SELECT COUNT(*) FROM matches`, &n)
		if n != 1 {
			t.Errorf("matches rows = %d, want 1", n)
		}
		var (
			id          int64
			path, sha   string
			size        int64
			mapName     string
			tickRate    float64
			frames      int
			realRounds  int
			scoreCT     int
			patchVer    int
			playback    float64
			status      string
			parserVer   string
			serverName  string
			encMessages int
		)
		err := db.QueryRow(`SELECT id, path, sha256, size, map, tick_rate, frames, real_rounds,
				score_ct, patch_version, playback_time_s, status, parser_version, server_name, enc_messages
			FROM matches`).Scan(&id, &path, &sha, &size, &mapName, &tickRate, &frames, &realRounds,
			&scoreCT, &patchVer, &playback, &status, &parserVer, &serverName, &encMessages)
		if err != nil {
			t.Fatalf("read the match row: %v", err)
		}
		if id != fixtureMatchID || path != fixtureMatchPath || sha != fixtureMatchSHA || size != fixtureMatchSize {
			t.Errorf("match lifecycle row = (id %d, path %q, sha %q, size %d), want (id %d, path %q, sha %q, size %d) from create-match-row",
				id, path, sha, size, fixtureMatchID, fixtureMatchPath, fixtureMatchSHA, fixtureMatchSize)
		}
		if mapName != fixtureMap || tickRate != 64 || frames != fixtureEvents*4 || realRounds != fixtureRounds ||
			scoreCT != 13 || patchVer != 14011 || playback != 780.25 || parserVer != "fixture-parser-1" ||
			serverName != "v1-fixture.example" || encMessages != 0 {
			t.Errorf("match header = (map %q, tick_rate %v, frames %d, real_rounds %d, score_ct %d, patch %d, playback %v, parser %q, server %q, enc %d), the save-extracted payload did not land intact",
				mapName, tickRate, frames, realRounds, scoreCT, patchVer, playback, parserVer, serverName, encMessages)
		}
		if status != models.StatusFailed {
			t.Errorf("match status = %q, want %q — replay must run before the restart repair (Open's order)",
				status, models.StatusFailed)
		}

		// save-extracted: every round and event, in slice order (the
		// apply numbers events seq 0..n-1), contents intact.
		queryFixtureInt(t, db, `SELECT COUNT(*) FROM rounds WHERE match_id = ?`, &n, fixtureMatchID)
		if n != fixtureRounds {
			t.Errorf("round rows = %d, want %d", n, fixtureRounds)
		}
		queryFixtureInt(t, db, `SELECT COUNT(*) FROM events WHERE match_id = ?`, &n, fixtureMatchID)
		if n != fixtureEvents {
			t.Errorf("event rows = %d, want %d", n, fixtureEvents)
		}
		assertFixtureEvent(t, db, 0, fixtureEvent(0))
		assertFixtureEvent(t, db, fixtureEvents-1, fixtureEvent(fixtureEvents-1))
		assertFixtureRound(t, db, 1, fixtureRound(0))
		assertFixtureRound(t, db, fixtureRounds, fixtureRound(fixtureRounds-1))

		// create-job + update-job: one job, whose final status proves the
		// two records applied in seq order (create alone leaves queued,
		// and the restart repair only ever flips queued/running).
		queryFixtureInt(t, db, `SELECT COUNT(*) FROM jobs`, &n)
		if n != 1 {
			t.Errorf("jobs rows = %d, want 1", n)
		}
		var (
			jobID     int64
			jobKind   string
			jobPath   string
			jobStatus string
			jobStage  string
			jobProg   float64
			jobErr    string
		)
		if err := db.QueryRow(`SELECT id, kind, path, status, stage, progress, error FROM jobs`).
			Scan(&jobID, &jobKind, &jobPath, &jobStatus, &jobStage, &jobProg, &jobErr); err != nil {
			t.Fatalf("read the job row: %v", err)
		}
		if jobID != fixtureJobID || jobKind != fixtureJobKind || jobPath != fixtureMatchPath {
			t.Errorf("job = (id %d, kind %q, path %q), want (id %d, kind %q, path %q) from create-job",
				jobID, jobKind, jobPath, fixtureJobID, fixtureJobKind, fixtureMatchPath)
		}
		if jobStatus != models.JobDone || jobStage != models.StageAnalyze || jobProg != 1 || jobErr != "" {
			t.Errorf("job lifecycle = (%q, %q, %v, %q), want (%q, %q, 1, \"\") from update-job — did replay run out of seq order?",
				jobStatus, jobStage, jobProg, jobErr, models.JobDone, models.StageAnalyze)
		}

		// set-placements: the surface's one row, props stored verbatim.
		queryFixtureInt(t, db, `SELECT COUNT(*) FROM layout_placements`, &n)
		if n != 1 {
			t.Errorf("layout_placements rows = %d, want 1", n)
		}
		var (
			surface, component, props string
			position, hidden          int
		)
		if err := db.QueryRow(`SELECT surface, position, component, props, hidden FROM layout_placements`).
			Scan(&surface, &position, &component, &props, &hidden); err != nil {
			t.Fatalf("read the placement row: %v", err)
		}
		if surface != fixturePlacementSurface || position != 0 || component != fixturePlacementComponent ||
			props != fixturePlacementProps || hidden != 0 {
			t.Errorf("placement = (%q, %d, %q, %q, %d), want (%q, 0, %q, %q, 0) from set-placements",
				surface, position, component, props, hidden,
				fixturePlacementSurface, fixturePlacementComponent, fixturePlacementProps)
		}

		// metric.save: the keyed record, with its json:"-" inputs read
		// back off the payload (run_expr differs from expr, so only the
		// record can have supplied it).
		queryFixtureInt(t, db, `SELECT COUNT(*) FROM metrics WHERE name = ?`, &n, fixtureMetricName)
		if n != 1 {
			t.Errorf("metric rows named %q = %d, want 1", fixtureMetricName, n)
		}
		var (
			metricID    int64
			title, expr string
			runExpr     string
			touched     string
			origin      string
			direction   string
			format      string
		)
		if err := db.QueryRow(`SELECT id, title, expr, run_expr, touched, origin, direction, format
				FROM metrics WHERE name = ?`, fixtureMetricName).
			Scan(&metricID, &title, &expr, &runExpr, &touched, &origin, &direction, &format); err != nil {
			t.Fatalf("read the metric row: %v", err)
		}
		if metricID != fixtureMetricID {
			t.Errorf("metric id = %d, want %d (the payload's allocator id)", metricID, fixtureMetricID)
		}
		if expr != fixtureMetricExpr || runExpr != fixtureMetricRunExpr {
			t.Errorf("metric expr = %q, run_expr = %q, want %q / %q — the json:\"-\" inputs must ride the record",
				expr, runExpr, fixtureMetricExpr, fixtureMetricRunExpr)
		}
		if title != "V1 fixture metric" || touched != "events" || origin != "user" ||
			direction != "neutral" || format != "int" {
			t.Errorf("metric row = (title %q, touched %q, origin %q, direction %q, format %q), the payload did not land intact",
				title, touched, origin, direction, format)
		}

		// Both markers at or above the fixture's highest seq (replay's
		// fact 2) — the applied prefix is committed.
		var durable, batch uint64
		if err := db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied`).Scan(&durable, &batch); err != nil {
			t.Fatalf("read the markers: %v", err)
		}
		if durable < fixtureMaxSeq() || batch < fixtureMaxSeq() {
			t.Errorf("markers durable=%d batch=%d, both must be >= %d after replay", durable, batch, fixtureMaxSeq())
		}
	})
}

// assertFixtureEvent spot-checks one event row against the payload's
// own fixtureEvent(i).
func assertFixtureEvent(t *testing.T, db *sql.DB, seq int, want models.Event) {
	t.Helper()
	var (
		tick, round   int
		kind          string
		attacker      string
		victim        string
		weapon        string
		dmg, hs       int
		hitgroup      string
		detail        string
		posX, posZ    sql.NullFloat64
		attackerInAir sql.NullInt64
	)
	err := db.QueryRow(`SELECT tick, round, kind, attacker, victim, weapon, dmg, headshot, hitgroup,
			detail_json, pos_x, pos_z, attacker_inair FROM events WHERE seq = ?`, seq).
		Scan(&tick, &round, &kind, &attacker, &victim, &weapon, &dmg, &hs, &hitgroup, &detail, &posX, &posZ, &attackerInAir)
	if err != nil {
		t.Fatalf("read event seq=%d: %v", seq, err)
	}
	if tick != want.Tick || round != want.Round || kind != want.Kind || attacker != want.Attacker ||
		victim != want.Victim || weapon != want.Weapon || dmg != want.Dmg || hs != b2iTest(want.Headshot) ||
		hitgroup != want.Hitgroup || detail != want.DetailJSON {
		t.Errorf("event seq=%d = (tick %d, round %d, kind %q, %s->%s, weapon %q, dmg %d, hs %d, group %q, detail %q), payload contents did not survive the spill",
			seq, tick, round, kind, attacker, victim, weapon, dmg, hs, hitgroup, detail)
	}
	if want.PosX != nil {
		if !posX.Valid || posX.Float64 != *want.PosX {
			t.Errorf("event seq=%d posX = (%v, %v), want %v", seq, posX.Valid, posX.Float64, *want.PosX)
		}
	}
	if want.PosZ != nil {
		if !posZ.Valid || posZ.Float64 != *want.PosZ {
			t.Errorf("event seq=%d posZ = (%v, %v), want %v", seq, posZ.Valid, posZ.Float64, *want.PosZ)
		}
	}
	if want.AttackerInAir != nil {
		wantAir := int64(0)
		if *want.AttackerInAir {
			wantAir = 1
		}
		if !attackerInAir.Valid || attackerInAir.Int64 != wantAir {
			t.Errorf("event seq=%d attacker_inair = (%v, %d), want %d", seq, attackerInAir.Valid, attackerInAir.Int64, wantAir)
		}
	}
}

// assertFixtureRound spot-checks one round row against the payload's
// own fixtureRound(i).
func assertFixtureRound(t *testing.T, db *sql.DB, number int, want models.Round) {
	t.Helper()
	var (
		winner, reason, mvp, site string
		startTick, endTick        int
		equipCT, equipT           int
	)
	err := db.QueryRow(`SELECT winner, reason, start_tick, end_tick, mvp, equip_ct, equip_t, bomb_site
			FROM rounds WHERE match_id = ? AND number = ?`, fixtureMatchID, number).
		Scan(&winner, &reason, &startTick, &endTick, &mvp, &equipCT, &equipT, &site)
	if err != nil {
		t.Fatalf("read round %d: %v", number, err)
	}
	if winner != want.Winner || reason != want.Reason || startTick != want.StartTick ||
		endTick != want.EndTick || mvp != want.MVP || equipCT != want.EquipCT ||
		equipT != want.EquipT || site != want.BombSite {
		t.Errorf("round %d = (%q, %q, %d, %d, %q, %d, %d, %q), payload contents did not survive the spill",
			number, winner, reason, startTick, endTick, mvp, equipCT, equipT, site)
	}
}

// assertV1JournalTrimmed pins the post-replay journal: the applied
// prefix (every fixture record) is gone — every record left belongs to a
// later Open — and the spilled record's file went with it.
func assertV1JournalTrimmed(t *testing.T, journal, spillDir string) {
	t.Helper()
	j, err := writeback.OpenJournal(writeback.JournalOptions{Path: journal, SpillDir: spillDir})
	if err != nil {
		t.Fatalf("open the journal after replay: %v", err)
	}
	recs := j.Records()
	if err := j.Close(); err != nil {
		t.Fatalf("close the journal after replay: %v", err)
	}
	if len(recs) == 0 {
		t.Error("the journal is empty after replay: the Open-time repair records are missing")
	}
	for _, r := range recs {
		if r.Seq <= fixtureMaxSeq() {
			t.Errorf("journal still holds applied record seq=%d (kind %q)", r.Seq, r.Kind)
		}
	}
	entries, err := os.ReadDir(spillDir)
	if err != nil {
		t.Fatalf("read the spill dir after replay: %v", err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("spill files left after replay: %v, the applied prefix's spill must be trimmed away", names)
	}
}

// ---- small helpers ----

// queryFixtureDB runs fn over a bare connection to the closed store —
// the store's own handles are unexported, and no writer is running.
func queryFixtureDB(t *testing.T, dbPath string, fn func(*sql.DB)) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open the library for reads: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close the read connection: %v", err)
		}
	}()
	fn(db)
}

// queryFixtureInt runs one COUNT-style query and scans its single value.
func queryFixtureInt(t *testing.T, db *sql.DB, query string, dest *int, args ...any) {
	t.Helper()
	if err := db.QueryRow(query, args...).Scan(dest); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
}

// rawExec runs one statement against the closed database through a bare
// connection (no store machinery — the marker reset the way an outside
// writer would do it).
func rawExec(t *testing.T, dbPath, query string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open the library raw: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close the raw connection: %v", err)
		}
	}()
	if _, err := db.Exec(query); err != nil {
		t.Fatalf("raw exec %q: %v", query, err)
	}
}

// b2iTest is the bool→0/1 the appliers use, for comparing a stored flag.
func b2iTest(b bool) int {
	if b {
		return 1
	}
	return 0
}

// readFixtureFiles reads every committed fixture file (the journal and
// its spills) so the test can prove replay never modified them.
func readFixtureFiles(t *testing.T) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	b, err := os.ReadFile(fixtureJournalFile)
	if err != nil {
		t.Fatalf("read %s: %v", fixtureJournalFile, err)
	}
	out[fixtureJournalFile] = b
	spills := readFixtureSpills(t)
	for name, sb := range spills {
		out[filepath.Join(fixtureSpillDir, name)] = sb
	}
	return out
}

// readFixtureSpills reads the committed spill files, keyed by name.
func readFixtureSpills(t *testing.T) map[string][]byte {
	t.Helper()
	entries, err := os.ReadDir(fixtureSpillDir)
	if err != nil {
		t.Fatalf("read %s: %v", fixtureSpillDir, err)
	}
	if len(entries) == 0 {
		t.Fatalf("%s holds no spill files — the fixture is incomplete, regenerate with -update", fixtureSpillDir)
	}
	out := map[string][]byte{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(fixtureSpillDir, e.Name()))
		if err != nil {
			t.Fatalf("read spill %s: %v", e.Name(), err)
		}
		out[e.Name()] = b
	}
	return out
}

// copyFixtureBytes writes one fixture file's bytes into place.
func copyFixtureBytes(t *testing.T, b []byte, dst string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(dst), err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatalf("write %s: %v", dst, err)
	}
}
