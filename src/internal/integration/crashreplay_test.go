package integration_test

// Crash-replay scenarios for the converted tenants (write-back plan §7
// Phase 7, step (e)): every ackOnly tenant gets at least one case that
// proves its op — acknowledged, i.e. its record reached the journal —
// is present EXACTLY ONCE after the reopen: never zero, never twice,
// never under a reused sequence number. The table drives the SAME
// protocol as crash_test.go: the parent is runCrashScenario itself
// (manifest cross-check, exactly-once counts, both markers over the
// highest acknowledged seq, journal truncation, no seq reuse), the
// child shares the env keys and the manifest writer, and only the
// child's flow (setup → manifest → arm → fire) and the per-kind
// count/key tables below are new. Nothing forks the harness.
//
// The injection points are spread deliberately, not crossed with every
// kind (each child costs ~10 s; ~35 kinds × 3 points would be minutes
// of near-identical cases):
//
//	after-journal  the REPLAY path, where most scenarios sit: the
//	               target's journal fsync kills the child before
//	               anything applies it, so the reopen owes the row
//	               from the record alone — the interesting point for
//	               a no-wait tenant, and the only point every
//	               delete-shaped payload needs (its decoder+apply run
//	               from the record, and the apply's gate on a missing
//	               row is what a double-apply would trip).
//	after-commit   the SKIP path for create/update-shaped payloads:
//	               the target's batch commits under the armed point
//	               (rows and both markers durable, the record still on
//	               disk), so reopen must skip it via durable_seq —
//	               applying it twice would show as two rows or a
//	               UNIQUE refusal. The target's own read-back fence
//	               commits the batch where it has one; otherwise one
//	               fenced drive read does.
//	mid-batch      BATCH replay: ≥3 concurrent targets on distinct
//	               tables with ≥2 of them asking Manual mode to apply,
//	               the slow first batch's 1 s apply is the window the
//	               rest queue in, and the kill lands inside a batch
//	               holding ≥2 targets — its transaction vanishes with
//	               the process, so the reopen owes every one of them.
//	               Targets' admission fence table sets (their write and
//	               read tables) must be pairwise DISJOINT: a target
//	               whose admission fences on a table a peer has pending
//	               blocks until that peer's batch resolves — and if
//	               that batch is the one the kill lands in, the target
//	               never enqueues and the manifest cross-check fails it
//	               as never-acknowledged. That is why no zone-set
//	               target (every zone-set write declares `metrics`)
//	               runs beside a metric target here.
//
// Seeds: every prerequisite is settled (applied AND committed) before
// the point is armed, so seeds always take the reopen's skip path and
// the target is the only pending op when after-journal or
// after-commit fires — those two are deterministic. mid-batch keeps
// the base harness's documented timing assumption (all targets
// enqueued within the slow apply's window; a miss fails the scenario,
// never the suite).
//
// Deliberately skipped: `upsert-extracted-zone-set` (no live enqueue
// path — since the extraction moved to its own transaction this payload
// travels only through the journal so older records still replay), a
// crash TARGET for `plugin.metrics.replace` (ReplacePluginMetrics
// unconditionally enqueues its `metrics.ensure-table` prelude first:
// at after-journal the child would die on the prelude's fsync and at
// after-commit on its commit, both before the replace enqueues — the
// kind is still covered as the settled seed of plugin-metrics-delete,
// where its record is acknowledged, decoded at Open and skipped via
// durable_seq), `set-equipment-prices` of tenant 11 (the same
// replay-only shape: no live enqueue path anywhere in the tree, its
// payload pinned by the kinds round trip — tenant 11 is covered by its
// other five kinds), and every kind × point combination outside the
// table (the covered combinations already run each decoder and apply
// from a record).
//
// `create-job` is not re-targeted below: crash_test.go's original
// after-journal and mid-batch scenarios already carry it as a target.
// Tenant 12 reuses it as the SETTLED SEED of its job-shaped targets —
// its record acknowledged, decoded at Open and skipped via durable_seq
// — the same reuse plugin.metrics.replace gets above.
//
// Preludes (the plugin.metrics.replace pattern): none of the new
// targets enqueues something else BEFORE its own record. Two enqueue a
// second op AFTER their own, and neither reaches it at after-journal —
// SetMatchStatus's career refresh runs only for a match with a roster
// AND a built rollup (never in these scenarios: a fresh library's
// match has neither), and DeleteMatchData's runs after its enqueue
// returns, which is exactly where the child dies (the refresh is
// Derived, so even when it runs it carries no journal record).
// ApplyExtraction's admission reads (the price and weapon comparisons,
// the pack gate) all run BEFORE its enqueue, over the queue the seeds
// have already settled. SetConfig's own read-back is the opposite: it
// IS the after-commit drive — GetConfig's ticket wait asks Manual mode
// to apply and commit the batch — so that case carries drive = nil,
// the metric-save pattern. The seed-less scenarios settle the queue
// through settleDrain first (crashDrainSetup), because Open's own
// ackOnly repair writes may still be in flight when the point is armed:
// arming over a non-idle writer lets an earlier op's batch trip the
// point for the wrong op (the bug da1c7054 fixed).

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// crashHistSQL is the append-shaped history line (its payload key is
// the SQL text, so each scenario's line is unique within its database).
const crashHistSQL = "SELECT 1 AS crash_history"

// crashExtractedZoneID is the raw-seeded extracted zone set of the
// restore scenario (see crashRawExtractedSet): an id no allocator hands
// out, so its fixture rows and any op id can never collide.
const crashExtractedZoneID = 910001

// crashState carries what setup learned — the seeded rows' ids — into
// the target declaration (the build step runs after setup, so a target
// can delete or update exactly the row its seed created).
type crashState struct {
	histID    int64
	queryID   int64
	metricID  int64
	zoneSetID int64
	// matchID and jobID seed the tenants 10–12 targets (the match
	// header the import facts write, the job the lifecycle ops move).
	matchID int64
	jobID   int64
}

// crashTarget is one target op: the manifest entry it is counted by and
// the call that enqueues it (which never returns when the injection
// fires inside it).
type crashTarget struct {
	entry   crashOp
	enqueue func(*store.Store) error
}

// crashTargetMaker declares one target once setup has run.
type crashTargetMaker func(*testing.T, *store.Store, *crashState) crashTarget

// crashBuildFn declares the target entries and returns the fire
// function that enqueues exactly those targets. It runs after setup
// and before the manifest is written and the point armed, so the
// declaration and the enqueue share one construction.
type crashBuildFn func(*testing.T, *store.Store, *crashState) ([]crashOp, func(*testing.T, *store.Store))

// tenantScenario is one crash-replay case for a converted tenant.
type tenantScenario struct {
	// point is the armed injection point (writeback.Crash*).
	point string
	// setup seeds prerequisites, settles each (so the queue is empty
	// when the point is armed), and returns what the targets need to
	// know plus their manifest entries. nil = no seeds.
	setup func(*testing.T, *store.Store, string) (*crashState, []crashOp)
	// build declares the targets and returns the fire function.
	build crashBuildFn
}

// runTenantCrashChild is the tenant scenarios' child flow, called from
// TestCrashChild (crash_test.go) instead of its three hardwired
// scenarios: open, settle the seeds, write the manifest, arm the
// point, fire. Fire never returns when the injection fires; if it
// does, the injection never happened and the scenario fails here.
func runTenantCrashChild(t *testing.T, spec *tenantScenario, dir string) {
	t.Helper()
	if spec.point == writeback.CrashMidBatch {
		// The base harness's mid-batch window, set before Open (the
		// writer folds the default at creation): the first batch's
		// slow apply is when the other targets queue in behind it.
		writeback.SetSlowApply(time.Second)
	}
	dbPath := filepath.Join(dir, "spectra.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	var state *crashState
	var ops []crashOp
	if spec.setup != nil {
		state, ops = spec.setup(t, st, dbPath)
	}
	if state == nil {
		state = &crashState{}
	}
	entries, fire := spec.build(t, st, state)
	ops = append(ops, entries...)
	writeCrashManifest(t, dir, ops)

	t.Setenv(writeback.CrashPointEnv, spec.point)
	fire(t, st)
	t.Fatalf("the %s injection never fired: the scenario returned without dying", spec.point)
}

// TestCrashTenantReplay is the tenant scenarios' parent: one subtest
// each, spawned through runCrashScenario (crash_test.go) — the same
// child protocol, the same manifest cross-check and the same reopen
// assertions as TestCrashRecovery.
func TestCrashTenantReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("the crash harness spawns and kills child processes; skipped in -short")
	}
	for _, c := range tenantCrashScenarios {
		t.Run(c.name, func(t *testing.T) {
			runCrashScenario(t, c.name, c.spec.point)
		})
	}
}

// ---- the builders (one per injection point) ----

// crashFixed wraps a static target as a maker (its entry needs no
// seeded id).
func crashFixed(tg crashTarget) crashTargetMaker {
	return func(*testing.T, *store.Store, *crashState) crashTarget { return tg }
}

// crashAfterJournal builds a one-target scenario whose enqueue IS the
// crash: the journal fsync trips the armed point, so the call never
// returns. A return means the injection never fired.
func crashAfterJournal(mk crashTargetMaker) crashBuildFn {
	return func(t *testing.T, st *store.Store, state *crashState) ([]crashOp, func(*testing.T, *store.Store)) {
		tg := mk(t, st, state)
		return []crashOp{tg.entry}, func(t *testing.T, st *store.Store) {
			if err := tg.enqueue(st); err != nil {
				t.Fatalf("the %s injection never fired: the target returned: %v", writeback.CrashAfterJournal, err)
			}
			t.Fatalf("the %s injection never fired: the target returned without dying", writeback.CrashAfterJournal)
		}
	}
}

// crashAfterCommit builds a one-target scenario whose batch must COMMIT
// under the armed point: the target enqueues (its ackOnly call
// returns), then either the target's own read-back fence drives its
// batch to commit — drive == nil — or the fenced read named by drive
// does. The crash lands post-commit, so the reopen must skip the
// record.
func crashAfterCommit(mk crashTargetMaker, drive func(*store.Store) error) crashBuildFn {
	return func(t *testing.T, st *store.Store, state *crashState) ([]crashOp, func(*testing.T, *store.Store)) {
		tg := mk(t, st, state)
		return []crashOp{tg.entry}, func(t *testing.T, st *store.Store) {
			if err := tg.enqueue(st); err != nil {
				t.Fatalf("the %s target: %v", writeback.CrashAfterCommit, err)
			}
			if drive != nil {
				if err := drive(st); err != nil {
					t.Fatalf("the %s drive read: %v", writeback.CrashAfterCommit, err)
				}
			}
			t.Fatalf("the %s injection never fired: the target returned without dying", writeback.CrashAfterCommit)
		}
	}
}

// crashMidBatch builds a many-target scenario: the targets enqueue
// concurrently, at least two of them must share one batch for the
// mid-batch point to fire inside that batch's transaction, and every
// target returning means no batch ever held two ops.
func crashMidBatch(mks ...crashTargetMaker) crashBuildFn {
	return func(t *testing.T, st *store.Store, state *crashState) ([]crashOp, func(*testing.T, *store.Store)) {
		tgs := make([]crashTarget, 0, len(mks))
		entries := make([]crashOp, 0, len(mks))
		for _, mk := range mks {
			tg := mk(t, st, state)
			tgs = append(tgs, tg)
			entries = append(entries, tg.entry)
		}
		return entries, func(t *testing.T, st *store.Store) {
			resCh := make(chan opResult, len(tgs))
			for _, tg := range tgs {
				go func(tg crashTarget) { resCh <- opResult{tg.entry.Kind, tg.enqueue(st)} }(tg)
			}
			got := make([]string, 0, len(tgs))
			for range tgs {
				r := <-resCh
				got = append(got, fmt.Sprintf("%s: %v", r.label, r.err))
			}
			t.Fatalf("the %s injection never fired; every target returned: %s",
				writeback.CrashMidBatch, strings.Join(got, "; "))
		}
	}
}

// ---- seeds ----

// crashWant is a manifest entry's explicit expected count (0 for a
// delete-shaped op, whose effect present exactly once reads as the
// row's absence).
func crashWant(n int) *int { return &n }

// crashSeed enqueues one prerequisite and settles it: the fenced read
// asks Manual mode to apply AND commit it (a method that reads its row
// back itself passes nil), so the queue is empty when the point is
// armed and every seed takes the reopen's skip path.
func crashSeed(t *testing.T, st *store.Store, entry crashOp, enqueue func(*store.Store) error, settle func(*store.Store) error) crashOp {
	t.Helper()
	if err := enqueue(st); err != nil {
		t.Fatalf("seed %s: %v", entry.Kind, err)
	}
	if settle != nil {
		if err := settle(st); err != nil {
			t.Fatalf("seed %s settle: %v", entry.Kind, err)
		}
	}
	return entry
}

// The settle reads (each fences the seed's own tables). Methods that
// read their row back — SaveQuery, SaveComponent, SaveBuiltinOverride,
// CreateReportTemplate, UpdateQuery, UpdateReportTemplate,
// SaveMetricWithDeps, SaveUserZoneSet — settle themselves and pass nil.
func crashSettleHistory(st *store.Store) error {
	_, err := st.ListQueryHistory(1)
	return err
}

func crashSettlePlacements(surface string) func(*store.Store) error {
	return func(st *store.Store) error {
		_, err := st.ListPlacements(surface, func(string) bool { return true })
		return err
	}
}

func crashSettleComponents(st *store.Store) error {
	_, err := st.ListComponents()
	return err
}

func crashSettleMetrics(st *store.Store) error {
	_, err := st.ListMetrics()
	return err
}

func crashSettleHolds(st *store.Store) error {
	_, err := st.HeldMetricIDs()
	return err
}

func crashSettleZoneSets(st *store.Store) error {
	_, err := st.ListZoneSets("", nil)
	return err
}

func crashSettleActive(mapName string) func(*store.Store) error {
	return func(st *store.Store) error {
		_, _, err := st.ActiveZoneSet(mapName)
		return err
	}
}

func crashSettlePlugins(st *store.Store) error {
	_, err := st.ListPluginRows()
	return err
}

// The per-kind seed helpers: enqueue + settle + the manifest entry
// (want is the count the REOPEN must show, so a seed a later target
// deletes or clears carries 0).
func crashSeedAppend(t *testing.T, st *store.Store, sqlText string, want *int) (crashOp, int64) {
	t.Helper()
	if err := st.AppendQueryHistory(models.QueryHistoryRow{SQL: sqlText, OK: true}); err != nil {
		t.Fatalf("seed append-query-history: %v", err)
	}
	rows, err := st.ListQueryHistory(1) // settles (the append has no read-back) and yields the id
	if err != nil {
		t.Fatalf("seed append-query-history settle: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("seed append-query-history: history holds %d rows, want the seeded one", len(rows))
	}
	return crashOp{Kind: "append-query-history", Key: sqlText, Want: want}, rows[0].ID
}

func crashSeedQuery(t *testing.T, st *store.Store, name string, want *int) (crashOp, int64) {
	t.Helper()
	row, err := st.SaveQuery(name, "SELECT 1", "crash seed") // read-back settles
	if err != nil {
		t.Fatalf("seed save-query %q: %v", name, err)
	}
	return crashOp{Kind: "save-query", Key: name, Want: want}, row.ID
}

func crashSeedPlacements(t *testing.T, st *store.Store, surface string, want *int) crashOp {
	t.Helper()
	return crashSeed(t, st, crashOp{Kind: "set-placements", Key: surface, Want: want},
		func(st *store.Store) error {
			return st.SetPlacements(surface, []store.PlacementRow{{Component: "crash-panel"}})
		},
		crashSettlePlacements(surface))
}

func crashSeedComponent(t *testing.T, st *store.Store, name string, want *int) crashOp {
	t.Helper()
	return crashSeed(t, st, crashOp{Kind: "save-component", Key: name, Want: want},
		func(st *store.Store) error {
			_, err := st.SaveComponent("", name, "<p>crash seed</p>", store.ComponentRefs{})
			return err // read-back settles
		}, nil)
}

func crashSeedOverride(t *testing.T, st *store.Store, id string, want *int) crashOp {
	t.Helper()
	return crashSeed(t, st, crashOp{Kind: "save-builtin-override", Key: id, Want: want},
		func(st *store.Store) error {
			_, err := st.SaveBuiltinOverride(id, "<p>crash seed</p>")
			return err // read-back settles
		}, nil)
}

func crashSeedReport(t *testing.T, st *store.Store, id string, want *int) crashOp {
	t.Helper()
	return crashSeed(t, st, crashOp{Kind: "create-report-template", Key: id, Want: want},
		func(st *store.Store) error {
			_, err := st.CreateReportTemplate(store.ReportTemplateRow{ID: id, Title: "Crash Seed", Scope: "match", Body: "{}"})
			return err // read-back settles
		}, nil)
}

func crashSeedMetric(t *testing.T, st *store.Store, name string, want *int) (crashOp, int64) {
	t.Helper()
	m, err := st.SaveMetricWithDeps(models.MetricRow{ // read-back settles
		Name: name, Title: name, Origin: "user",
		Expr: `SELECT '' AS subject_key, '' AS dim, 0 AS value FROM events WHERE match_id = :match_id`,
	}, nil, false)
	if err != nil {
		t.Fatalf("seed metric.save %q: %v", name, err)
	}
	return crashOp{Kind: "metric.save", Key: name, Want: want}, m.ID
}

func crashSeedHold(t *testing.T, st *store.Store, id int64, want *int) crashOp {
	t.Helper()
	return crashSeed(t, st, crashOp{Kind: "metric.hold.set", Key: strconv.FormatInt(id, 10), Want: want},
		func(st *store.Store) error { return st.HoldMetric(id) },
		crashSettleHolds)
}

func crashSeedZoneSet(t *testing.T, st *store.Store, name string, want *int) (crashOp, int64) {
	t.Helper()
	set, err := st.SaveUserZoneSet(models.ZoneSet{Name: name, Map: "de_mirage"}) // read-back settles
	if err != nil {
		t.Fatalf("seed save-user-zone-set %q: %v", name, err)
	}
	return crashOp{Kind: "save-user-zone-set", Key: name, Want: want}, set.ID
}

func crashSeedActive(t *testing.T, st *store.Store, mapName string, id int64, want *int) crashOp {
	t.Helper()
	return crashSeed(t, st, crashOp{Kind: "set-active-zone-set", Key: mapName, Want: want},
		func(st *store.Store) error { return st.SetActiveZoneSet(mapName, id) },
		crashSettleActive(mapName))
}

func crashSeedPlugin(t *testing.T, st *store.Store, id string, enabled bool, want *int) crashOp {
	t.Helper()
	return crashSeed(t, st, crashOp{Kind: "plugin.upsert", Key: id, Want: want},
		func(st *store.Store) error {
			return st.UpsertPlugin(store.PluginRow{ID: id, Name: "Crash Plugin", Version: "1.0.0", Enabled: enabled})
		},
		crashSettlePlugins)
}

func crashSeedPluginMetrics(t *testing.T, st *store.Store, id string, want *int) crashOp {
	t.Helper()
	return crashSeed(t, st, crashOp{Kind: "plugin.metrics.replace", Key: id, Want: want},
		func(st *store.Store) error {
			return st.ReplacePluginMetrics(id, []store.PluginMetricDef{
				{Name: id + "-metric", Title: "Crash", Expr: "SELECT 1"},
			})
		},
		crashSettleMetrics)
}

func crashSeedPluginComponents(t *testing.T, st *store.Store, id string, want *int) crashOp {
	t.Helper()
	return crashSeed(t, st, crashOp{Kind: "plugin.components.replace", Key: id, Want: want},
		func(st *store.Store) error {
			return st.ReplacePluginComponents(id, []store.PluginComponentDef{
				{Name: id + "-comp", Source: "<p>crash</p>"},
			})
		},
		crashSettleComponents)
}

func crashSeedPluginZoneSets(t *testing.T, st *store.Store, id string, want *int) crashOp {
	t.Helper()
	return crashSeed(t, st, crashOp{Kind: "plugin.zonesets.replace", Key: id, Want: want},
		func(st *store.Store) error {
			return st.ReplacePluginZoneSets(id, []models.ZoneSet{
				{Name: id + "-zones", Map: "de_mirage"},
			})
		},
		crashSettleZoneSets)
}

// ---- tenants 10–12: the settle, the seeds and the drives ----

// crashSettleQueue settles a seed by draining the WHOLE queue — the
// settleDrain fence (crash_test.go) in crashSeed's settle shape. An
// ackOnly seed returns at its ACKNOWLEDGEMENT, so "the call returned"
// never means "the writer is idle": arming over a non-idle writer lets
// an earlier op's batch trip the point for the wrong op, which is
// exactly the bug settleDrain exists for. Every tenant 10–12 seed
// settles through this, so each seed is applied AND committed before
// the point is armed and takes the reopen's skip path.
func crashSettleQueue(st *store.Store) error {
	return st.Fence(context.Background(), writeback.AllTables)
}

// crashDrainSetup is a seed-less scenario's setup: Open's own ackOnly
// repair writes may still be in flight when the point would be armed,
// so drain them first — the writer must be idle before the target
// fires (settleDrain, crash_test.go). Returns no state and no entries:
// there is nothing to seed.
func crashDrainSetup(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
	t.Helper()
	settleDrain(t, st)
	return nil, nil
}

// crashSeedJob creates a queued job row and settles the whole queue.
// It is the seed of the job-shaped targets (set-job-match, update-job,
// cancel-job): create-job itself is a target in crash_test.go's
// original scenarios, so here it is the settled seed — its record
// acknowledged, decoded at Open and skipped via durable_seq.
func crashSeedJob(t *testing.T, st *store.Store, path string, want *int) (crashOp, int64) {
	t.Helper()
	id, err := st.CreateJob("import", path)
	if err != nil {
		t.Fatalf("seed create-job %q: %v", path, err)
	}
	if err := crashSettleQueue(st); err != nil {
		t.Fatalf("seed create-job %q settle: %v", path, err)
	}
	return crashOp{Kind: "create-job", Key: path, Want: want}, id
}

// crashSeedMatch creates a match header row and settles the whole
// queue. It is the seed of the match-shaped targets (save-extracted,
// set-position-meta, set-match-status, delete-match-data, and the row
// set-job-match links to); its manifest entry carries the id the
// allocator handed out, stringified the way crashPayloadKey reads a
// create-match-row payload's ID back.
func crashSeedMatch(t *testing.T, st *store.Store, path, sha string, want *int) (crashOp, int64) {
	t.Helper()
	id, err := st.CreateMatchRow(path, sha, 4096)
	if err != nil {
		t.Fatalf("seed create-match-row %q: %v", path, err)
	}
	if err := crashSettleQueue(st); err != nil {
		t.Fatalf("seed create-match-row %q settle: %v", path, err)
	}
	return crashOp{Kind: "create-match-row", Key: strconv.FormatInt(id, 10), Want: want}, id
}

// The settle/drive reads of the tenants 10–12 after-commit cases: each
// fences its target's own tables, so in Manual mode it asks the writer
// to apply AND commit the pending batch — the commit that fires the
// armed point. Methods that read their row back inside the call
// (SetConfig) pass nil instead and drive the commit themselves.
func crashSettleJobs(st *store.Store) error {
	_, err := st.ListJobs()
	return err
}

func crashSettleExtractionPending(st *store.Store) error {
	_, _, err := st.ExtractionPending()
	return err
}

// crashSettleMatchSHA drives on the matches header through the derived
// GetMatchBySHA read: its ticket wait asks Manual mode to apply up to
// its own seq, so the pending set-position-meta batch commits under it.
func crashSettleMatchSHA(sha string) func(*store.Store) error {
	return func(st *store.Store) error {
		_, _, err := st.GetMatchBySHA(sha)
		return err
	}
}

// crashSpilledExtract builds the save-extracted target's payload: an
// ExtractedMatch whose JSON clears writeback.SpillThreshold (256 KiB),
// so the record's payload leaves the journal file for wbj/<seq>.bin
// and the scenario exercises the spill path end to end — the spill
// file's durability before the record's fsync, its validation and
// decompression when the parent reads the journal, and the decode of
// the spilled payload at the reopen's replay. The warnings carry the
// bulk (one inserted row each), so the reopen's count for the op is an
// exact row count, not just presence. The size is pinned here: a
// payload that stopped spilling would silently test the inline path
// instead.
func crashSpilledExtract(t *testing.T) *models.ExtractedMatch {
	t.Helper()
	const n = 11000
	em := &models.ExtractedMatch{
		Match: models.Match{Path: "/crash/tenant11/save.dem", SHA256: "crash-save-sha", Map: "de_dust2"},
	}
	em.Warnings = make([]string, n)
	for i := range em.Warnings {
		em.Warnings[i] = fmt.Sprintf("crash spill warning %05d — payload bulk for the journal spill file", i)
	}
	b, err := json.Marshal(em)
	if err != nil {
		t.Fatalf("marshal the spilled extract payload: %v", err)
	}
	if len(b) <= writeback.SpillThreshold {
		t.Fatalf("the save-extracted payload is %d bytes, must exceed SpillThreshold %d to spill",
			len(b), writeback.SpillThreshold)
	}
	t.Logf("save-extracted payload: %d bytes (SpillThreshold %d): the record spills", len(b), writeback.SpillThreshold)
	return em
}

// crashRawExtractedSet writes an extracted zone set with an edited
// override straight into the database — the fixture the restore gate
// demands (origin 'extracted' + an override row) has no live enqueue
// path, and a fixture row is not a write under test: it enters no
// journal, so the manifest never carries it. The store is already open
// (the schema exists) but idle, so the second connection writes
// exactly like any other single-writer moment.
func crashRawExtractedSet(t *testing.T, dbPath string, id int64) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open the database for the extracted-set fixture: %v", err)
	}
	defer func() { _ = db.Close() }()
	const ts = "2026-01-01 00:00:00"
	if _, err := db.Exec(
		`INSERT INTO zone_sets (id, name, map, origin, plugin_id, created_at, updated_at)
		 VALUES (?, 'crash-extracted-zones', 'de_mirage', 'extracted', '', ?, ?)`,
		id, ts, ts,
	); err != nil {
		t.Fatalf("insert the extracted-set fixture: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO zone_set_overrides (set_id, created_at, updated_at) VALUES (?, ?, ?)`,
		id, ts, ts,
	); err != nil {
		t.Fatalf("insert the override fixture: %v", err)
	}
}

// ---- the per-kind tables (consulted by crash_test.go's cross-check
// and exactly-once count) ----

// tenantCountSQL is the exactly-once count for each converted tenant's
// kind: the table its apply writes, keyed by the column the manifest's
// Key holds — crashKeyField must extract that same value from the
// journal payload. A statement with no `?` counts whole-table for a
// keyless op.
var tenantCountSQL = map[string]string{
	// Query history.
	"append-query-history": `SELECT COUNT(*) FROM query_history WHERE sql = ?`,
	"delete-query-history": `SELECT COUNT(*) FROM query_history WHERE id = ?`,
	"clear-query-history":  `SELECT COUNT(*) FROM query_history`,
	// Saved queries.
	"save-query":   `SELECT COUNT(*) FROM saved_queries WHERE name = ?`,
	"update-query": `SELECT COUNT(*) FROM saved_queries WHERE name = ?`,
	"delete-query": `SELECT COUNT(*) FROM saved_queries WHERE id = ?`,
	// Layout.
	"set-placements":   `SELECT COUNT(*) FROM layout_placements WHERE surface = ?`,
	"reset-placements": `SELECT COUNT(*) FROM layout_placements WHERE surface = ?`,
	// Components and edited builtins.
	"save-component":          `SELECT COUNT(*) FROM components WHERE name = ?`,
	"delete-component":        `SELECT COUNT(*) FROM components WHERE name = ?`,
	"save-builtin-override":   `SELECT COUNT(*) FROM builtin_overrides WHERE id = ?`,
	"delete-builtin-override": `SELECT COUNT(*) FROM builtin_overrides WHERE id = ?`,
	// Report templates.
	"create-report-template": `SELECT COUNT(*) FROM report_templates WHERE id = ?`,
	"update-report-template": `SELECT COUNT(*) FROM report_templates WHERE id = ?`,
	"delete-report-template": `SELECT COUNT(*) FROM report_templates WHERE id = ?`,
	// Metric enable / hold (the scenarios only ever disable and hold,
	// so the count spells the state the target moves the row TO).
	"metric.enable":     `SELECT COUNT(*) FROM metrics WHERE id = ? AND enabled = 0`,
	"metric.hold.set":   `SELECT COUNT(*) FROM metrics WHERE id = ? AND held = 1`,
	"metric.hold.clear": `SELECT COUNT(*) FROM metrics WHERE id = ? AND held = 1`,
	// Metric save / delete.
	"metric.save":   `SELECT COUNT(*) FROM metrics WHERE name = ?`,
	"metric.delete": `SELECT COUNT(*) FROM metrics WHERE id = ?`,
	// Zone sets.
	"save-user-zone-set":         `SELECT COUNT(*) FROM zone_sets WHERE name = ?`,
	"delete-zone-set":            `SELECT COUNT(*) FROM zone_sets WHERE id = ?`,
	"set-active-zone-set":        `SELECT COUNT(*) FROM map_zone_selection WHERE map = ?`,
	"clear-active-zone-set":      `SELECT COUNT(*) FROM map_zone_selection WHERE map = ?`,
	"restore-extracted-zone-set": `SELECT COUNT(*) FROM zone_set_overrides WHERE set_id = ?`,
	// Plugins.
	"plugin.upsert":             `SELECT COUNT(*) FROM plugins WHERE id = ?`,
	"plugin.enable":             `SELECT COUNT(*) FROM plugins WHERE id = ? AND enabled = 1`,
	"plugin.delete":             `SELECT COUNT(*) FROM plugins WHERE id = ?`,
	"plugin.metrics.replace":    `SELECT COUNT(*) FROM metrics WHERE plugin_id = ?`,
	"plugin.metrics.delete":     `SELECT COUNT(*) FROM metrics WHERE plugin_id = ?`,
	"plugin.components.replace": `SELECT COUNT(*) FROM components WHERE plugin_id = ?`,
	"plugin.components.delete":  `SELECT COUNT(*) FROM components WHERE plugin_id = ?`,
	"plugin.components.refs":    `SELECT COUNT(*) FROM component_refs WHERE referrer IN (SELECT name FROM components WHERE plugin_id = ?)`,
	"plugin.zonesets.replace":   `SELECT COUNT(*) FROM zone_sets WHERE plugin_id = ?`,
	"plugin.zonesets.delete":    `SELECT COUNT(*) FROM zone_sets WHERE plugin_id = ?`,
	// Tenant 10 — analysis rules: set-config is keyless (its payload
	// carries no scalar key), so the count pins the VALUE the save
	// writes — trade_window_s = 13 is the target's, never the default's.
	"set-config": `SELECT COUNT(*) FROM analysis_config WHERE trade_window_s = 13`,
	// Tenant 11 — import facts and the extraction marker.
	"create-match-row":        `SELECT COUNT(*) FROM matches WHERE id = ?`,
	"save-extracted":          `SELECT COUNT(*) FROM warnings WHERE match_id = ?`,
	"apply-extraction":        `SELECT COUNT(*) FROM map_packs`,
	"mark-extraction-pending": `SELECT COUNT(*) FROM extraction_pending WHERE reason = ?`,
	"set-position-meta":       `SELECT COUNT(*) FROM matches WHERE position_frames = ?`,
	// Tenant 12 — jobs and the match lifecycle: each job op counts the
	// state its apply writes (done, cancelled, linked), never the row's
	// mere presence, so a lost apply reads as 0.
	"update-job":        `SELECT COUNT(*) FROM jobs WHERE id = ? AND status = 'done'`,
	"set-job-match":     `SELECT COUNT(*) FROM jobs WHERE id = ? AND match_id > 0`,
	"cancel-job":        `SELECT COUNT(*) FROM jobs WHERE id = ? AND status = 'cancelled'`,
	"set-match-status":  `SELECT COUNT(*) FROM matches WHERE status = ?`,
	"delete-match-data": `SELECT COUNT(*) FROM matches WHERE id = ?`,
}

// tenantKeyField is the payload field of each converted tenant's kind
// that carries the identifying key: a dotted path walks into nested
// payloads, "" marks a keyless payload (matched by kind alone), and a
// numeric id arrives from crashPayloadKey stringified — the manifest
// records it the same way.
var tenantKeyField = map[string]string{
	"append-query-history":       "E.sql",
	"delete-query-history":       "ID",
	"clear-query-history":        "",
	"save-query":                 "Name",
	"update-query":               "Q.name",
	"delete-query":               "ID",
	"set-placements":             "Surface",
	"reset-placements":           "Surface",
	"save-component":             "Name",
	"delete-component":           "Name",
	"save-builtin-override":      "ID",
	"delete-builtin-override":    "ID",
	"create-report-template":     "T.ID",
	"update-report-template":     "T.ID",
	"delete-report-template":     "ID",
	"metric.enable":              "ID",
	"metric.hold.set":            "ID",
	"metric.hold.clear":          "ID",
	"metric.save":                "M.name",
	"metric.delete":              "ID",
	"save-user-zone-set":         "Set.name",
	"delete-zone-set":            "ID",
	"set-active-zone-set":        "MapName",
	"clear-active-zone-set":      "MapName",
	"restore-extracted-zone-set": "ID",
	"plugin.upsert":              "Row.ID",
	"plugin.enable":              "ID",
	"plugin.delete":              "ID",
	"plugin.metrics.replace":     "PluginID",
	"plugin.metrics.delete":      "PluginID",
	"plugin.components.replace":  "PluginID",
	"plugin.components.delete":   "PluginID",
	"plugin.components.refs":     "PluginID",
	"plugin.zonesets.replace":    "PluginID",
	"plugin.zonesets.delete":     "PluginID",
	// Tenants 10–12: "" marks the two keyless payloads (set-config's
	// value is pinned by its count, apply-extraction's pack write
	// carries no scalar key); the rest name the payload field
	// crashPayloadKey must read back.
	"set-config":              "",
	"create-match-row":        "ID",
	"save-extracted":          "MatchID",
	"apply-extraction":        "",
	"mark-extraction-pending": "Reason",
	"set-position-meta":       "Frames",
	"update-job":              "ID",
	"set-job-match":           "JobID",
	"cancel-job":              "ID",
	"set-match-status":        "Status",
	"delete-match-data":       "ID",
}

// ---- the scenario table ----

// tenantCrashCase pairs a scenario's name (the subtest name and the
// child's SPECTRA_CRASH_SCENARIO value) with its spec.
type tenantCrashCase struct {
	name string
	spec *tenantScenario
}

// tenantCrashScenarios is the ordered table: one case per converted
// tenant covering both payload shapes where they exist (a
// create-shaped and a delete-shaped op per tenant), spread across the
// three injection points as the file comment describes.
var tenantCrashScenarios = []tenantCrashCase{
	// Tenant 1 — query history: append (replay), delete (replay),
	// clear (skip).
	{"query-history-append", &tenantScenario{
		point: writeback.CrashAfterJournal,
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "append-query-history", Key: crashHistSQL},
			enqueue: func(st *store.Store) error {
				return st.AppendQueryHistory(models.QueryHistoryRow{SQL: crashHistSQL, OK: true})
			},
		})),
	}},
	{"query-history-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedAppend(t, st, crashHistSQL, crashWant(0)) // the target deletes it
			return &crashState{histID: id}, []crashOp{entry}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "delete-query-history", Key: strconv.FormatInt(state.histID, 10), Want: crashWant(0)},
				enqueue: func(st *store.Store) error {
					return st.DeleteQueryHistory(state.histID)
				},
			}
		}),
	}},
	{"query-history-clear", &tenantScenario{
		point: writeback.CrashAfterCommit,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, _ := crashSeedAppend(t, st, crashHistSQL, crashWant(0)) // the target clears it
			return nil, []crashOp{entry}
		},
		build: crashAfterCommit(crashFixed(crashTarget{
			entry: crashOp{Kind: "clear-query-history", Want: crashWant(0)},
			enqueue: func(st *store.Store) error {
				return st.ClearHistory()
			},
		}), crashSettleHistory), // the fenced read that commits the batch
	}},

	// Tenant 2 — saved queries: save (replay), delete (replay), update
	// (skip; its own read-back drives the commit).
	{"saved-queries-save", &tenantScenario{
		point: writeback.CrashAfterJournal,
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "save-query", Key: "crash-saved-query"},
			enqueue: func(st *store.Store) error {
				_, err := st.SaveQuery("crash-saved-query", "SELECT 1", "crash")
				return err
			},
		})),
	}},
	{"saved-queries-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedQuery(t, st, "crash-del-query", crashWant(0))
			return &crashState{queryID: id}, []crashOp{entry}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "delete-query", Key: strconv.FormatInt(state.queryID, 10), Want: crashWant(0)},
				enqueue: func(st *store.Store) error {
					return st.DeleteQuery(state.queryID)
				},
			}
		}),
	}},
	{"saved-queries-update", &tenantScenario{
		point: writeback.CrashAfterCommit,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedQuery(t, st, "crash-orig-query", crashWant(0)) // renamed away by the target
			return &crashState{queryID: id}, []crashOp{entry}
		},
		build: crashAfterCommit(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "update-query", Key: "crash-renamed-query"},
				enqueue: func(st *store.Store) error {
					_, err := st.UpdateQuery(models.SavedQueryRow{
						ID: state.queryID, Name: "crash-renamed-query",
						Description: "renamed", SQL: "SELECT 2",
					})
					return err // read-back drives the commit
				},
			}
		}, nil),
	}},

	// Tenant 3 — layout: set (skip, drive read), reset (replay).
	{"layout-set", &tenantScenario{
		point: writeback.CrashAfterCommit,
		build: crashAfterCommit(crashFixed(crashTarget{
			entry: crashOp{Kind: "set-placements", Key: "crash-surface"},
			enqueue: func(st *store.Store) error {
				return st.SetPlacements("crash-surface", []store.PlacementRow{{Component: "crash-panel"}})
			},
		}), crashSettlePlacements("crash-surface")),
	}},
	{"layout-reset", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedPlacements(t, st, "crash-reset-surface", crashWant(0))}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "reset-placements", Key: "crash-reset-surface", Want: crashWant(0)},
			enqueue: func(st *store.Store) error {
				return st.ResetPlacements("crash-reset-surface")
			},
		})),
	}},

	// Tenant 4 — components and edited builtins: save, delete,
	// override save, override delete (all replay).
	{"component-save", &tenantScenario{
		point: writeback.CrashAfterJournal,
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "save-component", Key: "crash-component"},
			enqueue: func(st *store.Store) error {
				_, err := st.SaveComponent("", "crash-component", "<p>crash</p>", store.ComponentRefs{})
				return err
			},
		})),
	}},
	{"component-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedComponent(t, st, "crash-del-component", crashWant(0))}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "delete-component", Key: "crash-del-component", Want: crashWant(0)},
			enqueue: func(st *store.Store) error {
				return st.DeleteComponent("crash-del-component")
			},
		})),
	}},
	{"builtin-override-save", &tenantScenario{
		point: writeback.CrashAfterJournal,
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "save-builtin-override", Key: "crash-override"},
			enqueue: func(st *store.Store) error {
				_, err := st.SaveBuiltinOverride("crash-override", "<p>crash edit</p>")
				return err
			},
		})),
	}},
	{"builtin-override-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedOverride(t, st, "crash-del-override", crashWant(0))}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "delete-builtin-override", Key: "crash-del-override", Want: crashWant(0)},
			enqueue: func(st *store.Store) error {
				return st.DeleteBuiltinOverride("crash-del-override")
			},
		})),
	}},

	// Tenant 5 — report templates: create (replay), delete (replay),
	// update (skip; read-back drives).
	{"report-template-create", &tenantScenario{
		point: writeback.CrashAfterJournal,
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "create-report-template", Key: "crash-report"},
			enqueue: func(st *store.Store) error {
				_, err := st.CreateReportTemplate(store.ReportTemplateRow{
					ID: "crash-report", Title: "Crash Report", Scope: "match", Body: "{}",
				})
				return err
			},
		})),
	}},
	{"report-template-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedReport(t, st, "crash-del-report", crashWant(0))}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "delete-report-template", Key: "crash-del-report", Want: crashWant(0)},
			enqueue: func(st *store.Store) error {
				return st.DeleteReportTemplate("crash-del-report")
			},
		})),
	}},
	{"report-template-update", &tenantScenario{
		point: writeback.CrashAfterCommit,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedReport(t, st, "crash-upd-report", nil)} // same id after the update
		},
		build: crashAfterCommit(crashFixed(crashTarget{
			entry: crashOp{Kind: "update-report-template", Key: "crash-upd-report"},
			enqueue: func(st *store.Store) error {
				_, err := st.UpdateReportTemplate(store.ReportTemplateRow{
					ID: "crash-upd-report", Title: "Renewed", Scope: "match", Body: "{}",
				})
				return err // read-back drives the commit
			},
		}), nil),
	}},

	// Tenant 6 — metric enable / hold: all three as replay targets off
	// one seeded metric each.
	{"metric-enable", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedMetric(t, st, "crash-enable-metric", nil)
			return &crashState{metricID: id}, []crashOp{entry}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "metric.enable", Key: strconv.FormatInt(state.metricID, 10)},
				enqueue: func(st *store.Store) error {
					return st.SetMetricEnabled(state.metricID, false)
				},
			}
		}),
	}},
	{"metric-hold-set", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedMetric(t, st, "crash-hold-metric", nil)
			return &crashState{metricID: id}, []crashOp{entry}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "metric.hold.set", Key: strconv.FormatInt(state.metricID, 10)},
				enqueue: func(st *store.Store) error {
					return st.HoldMetric(state.metricID)
				},
			}
		}),
	}},
	{"metric-hold-clear", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedMetric(t, st, "crash-release-metric", nil)
			hold := crashSeedHold(t, st, id, crashWant(0)) // the target releases it
			return &crashState{metricID: id}, []crashOp{entry, hold}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "metric.hold.clear", Key: strconv.FormatInt(state.metricID, 10), Want: crashWant(0)},
				enqueue: func(st *store.Store) error {
					_, err := st.ReleaseMetricHold(state.metricID)
					return err
				},
			}
		}),
	}},

	// Tenant 7 — metric save / delete: save as the skip path (its
	// read-back drives the commit), delete as the replay path.
	{"metric-save", &tenantScenario{
		point: writeback.CrashAfterCommit,
		build: crashAfterCommit(crashFixed(crashTarget{
			entry: crashOp{Kind: "metric.save", Key: "crash-saved-metric"},
			enqueue: func(st *store.Store) error {
				_, err := st.SaveMetricWithDeps(models.MetricRow{
					Name: "crash-saved-metric", Title: "crash-saved-metric", Origin: "user",
					Expr: `SELECT '' AS subject_key, '' AS dim, 0 AS value FROM events WHERE match_id = :match_id`,
				}, nil, false)
				return err // read-back drives the commit
			},
		}), nil),
	}},
	{"metric-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedMetric(t, st, "crash-del-metric", crashWant(0))
			return &crashState{metricID: id}, []crashOp{entry}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "metric.delete", Key: strconv.FormatInt(state.metricID, 10), Want: crashWant(0)},
				enqueue: func(st *store.Store) error {
					return st.DeleteMetric(state.metricID)
				},
			}
		}),
	}},

	// Tenant 8 — zone sets: save, delete, clear-active, restore
	// (replay), set-active (skip, drive read).
	{"zone-set-save", &tenantScenario{
		point: writeback.CrashAfterJournal,
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "save-user-zone-set", Key: "crash-zones"},
			enqueue: func(st *store.Store) error {
				_, err := st.SaveUserZoneSet(models.ZoneSet{Name: "crash-zones", Map: "de_mirage"})
				return err
			},
		})),
	}},
	{"zone-set-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedZoneSet(t, st, "crash-del-zones", crashWant(0))
			return &crashState{zoneSetID: id}, []crashOp{entry}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "delete-zone-set", Key: strconv.FormatInt(state.zoneSetID, 10), Want: crashWant(0)},
				enqueue: func(st *store.Store) error {
					return st.DeleteZoneSet(state.zoneSetID)
				},
			}
		}),
	}},
	{"zone-set-active", &tenantScenario{
		point: writeback.CrashAfterCommit,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedZoneSet(t, st, "crash-active-zones", nil)
			return &crashState{zoneSetID: id}, []crashOp{entry}
		},
		build: crashAfterCommit(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "set-active-zone-set", Key: "de_mirage"},
				enqueue: func(st *store.Store) error {
					return st.SetActiveZoneSet("de_mirage", state.zoneSetID)
				},
			}
		}, crashSettleActive("de_mirage")), // the fenced read that commits the batch
	}},
	{"zone-set-clear-active", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedZoneSet(t, st, "crash-clear-zones", nil)
			active := crashSeedActive(t, st, "de_mirage", id, crashWant(0)) // the target clears it
			return nil, []crashOp{entry, active}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "clear-active-zone-set", Key: "de_mirage", Want: crashWant(0)},
			enqueue: func(st *store.Store) error {
				return st.ClearActiveZoneSet("de_mirage")
			},
		})),
	}},
	{"zone-set-restore", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, dbPath string) (*crashState, []crashOp) {
			crashRawExtractedSet(t, dbPath, crashExtractedZoneID)
			return &crashState{zoneSetID: crashExtractedZoneID}, nil // a fixture row, not an op
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{
					Kind: "restore-extracted-zone-set",
					Key:  strconv.FormatInt(state.zoneSetID, 10),
					Want: crashWant(0), // the override the restore drops
				},
				enqueue: func(st *store.Store) error {
					return st.RestoreExtractedZoneSet(state.zoneSetID)
				},
			}
		}),
	}},

	// Tenant 9 — plugins: upsert (skip, drive read), then enable,
	// delete and the replace/delete pairs as replay targets
	// (plugin.metrics.replace has no target case — see the file
	// comment; it is the seed of plugin-metrics-delete).
	{"plugin-upsert", &tenantScenario{
		point: writeback.CrashAfterCommit,
		build: crashAfterCommit(crashFixed(crashTarget{
			entry: crashOp{Kind: "plugin.upsert", Key: "crash-plugin"},
			enqueue: func(st *store.Store) error {
				return st.UpsertPlugin(store.PluginRow{
					ID: "crash-plugin", Name: "Crash Plugin", Version: "1.0.0", Enabled: true,
				})
			},
		}), crashSettlePlugins),
	}},
	{"plugin-enable", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedPlugin(t, st, "crash-enable-plugin", false, nil)}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "plugin.enable", Key: "crash-enable-plugin"},
			enqueue: func(st *store.Store) error {
				return st.SetPluginEnabledRow("crash-enable-plugin", true)
			},
		})),
	}},
	{"plugin-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedPlugin(t, st, "crash-del-plugin", true, crashWant(0))}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "plugin.delete", Key: "crash-del-plugin", Want: crashWant(0)},
			enqueue: func(st *store.Store) error {
				return st.DeletePluginRow("crash-del-plugin")
			},
		})),
	}},
	{"plugin-metrics-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedPluginMetrics(t, st, "crash-del-metrics-plugin", crashWant(0))}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "plugin.metrics.delete", Key: "crash-del-metrics-plugin", Want: crashWant(0)},
			enqueue: func(st *store.Store) error {
				return st.DeletePluginMetrics("crash-del-metrics-plugin")
			},
		})),
	}},
	{"plugin-components-replace", &tenantScenario{
		point: writeback.CrashAfterJournal,
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "plugin.components.replace", Key: "crash-comp-plugin"},
			enqueue: func(st *store.Store) error {
				return st.ReplacePluginComponents("crash-comp-plugin", []store.PluginComponentDef{
					{Name: "crash-comp-plugin-comp", Source: "<p>crash</p>"},
				})
			},
		})),
	}},
	{"plugin-components-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedPluginComponents(t, st, "crash-del-comp-plugin", crashWant(0))}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "plugin.components.delete", Key: "crash-del-comp-plugin", Want: crashWant(0)},
			enqueue: func(st *store.Store) error {
				return st.DeletePluginComponents("crash-del-comp-plugin")
			},
		})),
	}},
	{"plugin-component-refs", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedPluginComponents(t, st, "crash-refs-plugin", nil)}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "plugin.components.refs", Key: "crash-refs-plugin"},
			enqueue: func(st *store.Store) error {
				return st.SetPluginComponentRefs("crash-refs-plugin", []store.PluginComponentRefRow{{
					Name: "crash-refs-plugin-comp",
					Refs: store.ComponentRefs{Metrics: []string{"crash-refs-target-metric"}},
				}})
			},
		})),
	}},
	{"plugin-zonesets-replace", &tenantScenario{
		point: writeback.CrashAfterJournal,
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "plugin.zonesets.replace", Key: "crash-zones-plugin"},
			enqueue: func(st *store.Store) error {
				return st.ReplacePluginZoneSets("crash-zones-plugin", []models.ZoneSet{
					{Name: "crash-zones-plugin-zones", Map: "de_mirage"},
				})
			},
		})),
	}},
	{"plugin-zonesets-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			return nil, []crashOp{crashSeedPluginZoneSets(t, st, "crash-del-zones-plugin", crashWant(0))}
		},
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "plugin.zonesets.delete", Key: "crash-del-zones-plugin", Want: crashWant(0)},
			enqueue: func(st *store.Store) error {
				return st.DeletePluginZoneSets("crash-del-zones-plugin")
			},
		})),
	}},

	// Tenant 10 — analysis rules: set-config as the SKIP path. SetConfig
	// reads its own answer back (GetConfig's ticket wait), so the call
	// itself asks Manual mode to apply and commit the batch — drive is
	// nil, the metric-save pattern — and the reopen must skip the
	// committed record via durable_seq. The count pins the value the
	// save writes (trade_window_s = 13), because the payload is keyless
	// and an upsert's row would exist under the default anyway.
	{"config-set", &tenantScenario{
		point: writeback.CrashAfterCommit,
		setup: crashDrainSetup,
		build: crashAfterCommit(crashFixed(crashTarget{
			entry: crashOp{Kind: "set-config"}, // keyless: Key stays ""
			enqueue: func(st *store.Store) error {
				c := store.DefaultConfig
				c.TradeWindowS = 13
				_, _, err := st.SetConfig(c, models.DefaultBuyLoadouts(), map[float64]map[string]string{})
				return err // the read-back inside the call drives the commit
			},
		}), nil),
	}},

	// Tenant 11 — import facts and the extraction marker: the match
	// header create and the extracted save (both replay; the save's
	// payload SPILLS, see crashSpilledExtract), the pending marker
	// (replay), the pack apply (skip, drive read) and the position
	// mirror (skip, drive read). set-equipment-prices is skipped — see
	// the file comment.
	{"match-row-create", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: crashDrainSetup,
		build: crashAfterJournal(crashFixed(crashTarget{
			// The allocator hands out id 1 in a fresh library: nothing
			// writes matches before this target (no seeds in this
			// scenario, no repair row on an empty directory), so the
			// payload ID the record carries — and crashPayloadKey reads
			// back — is 1, and the manifest spells the same value.
			entry: crashOp{Kind: "create-match-row", Key: "1"},
			enqueue: func(st *store.Store) error {
				_, err := st.CreateMatchRow("/crash/tenant11/new.dem", "crash-new-sha", 4096)
				return err
			},
		})),
	}},
	{"match-extract-save", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedMatch(t, st, "/crash/tenant11/save.dem", "crash-save-sha", nil)
			return &crashState{matchID: id}, []crashOp{entry}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			em := crashSpilledExtract(t) // > SpillThreshold: the record spills
			return crashTarget{
				entry: crashOp{
					Kind: "save-extracted",
					Key:  strconv.FormatInt(state.matchID, 10),
					Want: crashWant(len(em.Warnings)), // an exact row count, not just presence
				},
				enqueue: func(st *store.Store) error {
					return st.SaveExtracted(state.matchID, em)
				},
			}
		}),
	}},
	{"extraction-apply", &tenantScenario{
		point: writeback.CrashAfterCommit,
		setup: crashDrainSetup,
		build: crashAfterCommit(crashFixed(crashTarget{
			entry: crashOp{Kind: "apply-extraction"}, // keyless: Key stays ""
			enqueue: func(st *store.Store) error {
				_, err := st.ApplyExtraction(store.ExtractionWrite{
					Packs: []store.MapPackWrite{{
						Pack:  models.MapPack{Map: "de_dust2", Radar: "overview"},
						Zones: []models.Zone{{Name: "crash-a", Label: "A", Polygon: [][2]float64{{0, 0}, {1024, 1024}}}},
					}},
				})
				return err
			},
		}), crashSettleExtractionPending), // the fenced read that commits the batch
	}},
	{"extraction-pending-mark", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: crashDrainSetup,
		build: crashAfterJournal(crashFixed(crashTarget{
			entry: crashOp{Kind: "mark-extraction-pending", Key: "crash pending weapons"},
			enqueue: func(st *store.Store) error {
				return st.MarkExtractionPending("crash pending weapons")
			},
		})),
	}},
	{"position-meta-set", &tenantScenario{
		point: writeback.CrashAfterCommit,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedMatch(t, st, "/crash/tenant11/meta.dem", "crash-meta-sha", nil)
			return &crashState{matchID: id}, []crashOp{entry}
		},
		build: crashAfterCommit(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "set-position-meta", Key: "128"}, // the Frames the payload carries
				enqueue: func(st *store.Store) error {
					return st.SetPositionMeta(state.matchID, 64, 128, "quantized")
				},
			}
		}, crashSettleMatchSHA("crash-meta-sha")), // the fenced read that commits the batch
	}},

	// Tenant 12 — jobs and the match lifecycle: set-job-match and
	// update-job (replay), cancel-job (skip, drive read),
	// set-match-status (replay) and delete-match-data (replay — the
	// delete-shaped payload whose decoder and apply must run from the
	// record alone). create-job is not a target here: crash_test.go's
	// original scenarios carry it, and these five reuse it as the
	// settled seed instead.
	{"job-set-match", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			job, jobID := crashSeedJob(t, st, "/crash/tenant12/link-job.dem", nil)
			match, matchID := crashSeedMatch(t, st, "/crash/tenant12/link-match.dem", "crash-link-sha", nil)
			return &crashState{jobID: jobID, matchID: matchID}, []crashOp{job, match}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "set-job-match", Key: strconv.FormatInt(state.jobID, 10)},
				enqueue: func(st *store.Store) error {
					return st.SetJobMatch(state.jobID, state.matchID)
				},
			}
		}),
	}},
	{"job-update", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedJob(t, st, "/crash/tenant12/update.dem", nil)
			return &crashState{jobID: id}, []crashOp{entry}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "update-job", Key: strconv.FormatInt(state.jobID, 10)},
				enqueue: func(st *store.Store) error {
					return st.UpdateJob(state.jobID, models.JobDone, "parse", 1.0, "")
				},
			}
		}),
	}},
	{"job-cancel", &tenantScenario{
		point: writeback.CrashAfterCommit,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedJob(t, st, "/crash/tenant12/cancel.dem", nil)
			return &crashState{jobID: id}, []crashOp{entry}
		},
		build: crashAfterCommit(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "cancel-job", Key: strconv.FormatInt(state.jobID, 10)},
				enqueue: func(st *store.Store) error {
					return st.CancelJob(state.jobID)
				},
			}
		}, crashSettleJobs), // the fenced read that commits the batch
	}},
	{"match-status-set", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedMatch(t, st, "/crash/tenant12/status.dem", "crash-status-sha", nil)
			return &crashState{matchID: id}, []crashOp{entry}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{Kind: "set-match-status", Key: models.StatusReady}, // the Status the payload carries
				enqueue: func(st *store.Store) error {
					return st.SetMatchStatus(state.matchID, models.StatusReady, "")
				},
			}
		}),
	}},
	{"match-data-delete", &tenantScenario{
		point: writeback.CrashAfterJournal,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			// want 0: the target's delete removes this row, so the seed's
			// effect present exactly once reads as the row's absence too.
			entry, id := crashSeedMatch(t, st, "/crash/tenant12/delete.dem", "crash-delete-sha", crashWant(0))
			return &crashState{matchID: id}, []crashOp{entry}
		},
		build: crashAfterJournal(func(t *testing.T, st *store.Store, state *crashState) crashTarget {
			return crashTarget{
				entry: crashOp{
					Kind: "delete-match-data",
					Key:  strconv.FormatInt(state.matchID, 10),
					Want: crashWant(0),
				},
				enqueue: func(st *store.Store) error {
					return st.DeleteMatchData(state.matchID)
				},
			}
		}),
	}},

	// Batch replay: three concurrent targets per case on distinct
	// tables, ≥2 of them asking Manual mode to apply, so the kill
	// lands inside a batch that holds several of them.
	{"batch-create", &tenantScenario{
		point: writeback.CrashMidBatch,
		build: crashMidBatch(
			crashFixed(crashTarget{
				entry: crashOp{Kind: "save-query", Key: "batch-create-query"},
				enqueue: func(st *store.Store) error {
					_, err := st.SaveQuery("batch-create-query", "SELECT 1", "crash batch")
					return err
				},
			}),
			crashFixed(crashTarget{
				entry: crashOp{Kind: "save-component", Key: "batch-create-component"},
				enqueue: func(st *store.Store) error {
					_, err := st.SaveComponent("", "batch-create-component", "<p>crash</p>", store.ComponentRefs{})
					return err
				},
			}),
			crashFixed(crashTarget{
				entry: crashOp{Kind: "create-report-template", Key: "batch-create-report"},
				enqueue: func(st *store.Store) error {
					_, err := st.CreateReportTemplate(store.ReportTemplateRow{
						ID: "batch-create-report", Title: "Crash Batch", Scope: "match", Body: "{}",
					})
					return err
				},
			}),
		),
	}},
	{"batch-delete", &tenantScenario{
		point: writeback.CrashMidBatch,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			query, id := crashSeedQuery(t, st, "batch-del-query", crashWant(0))
			component := crashSeedComponent(t, st, "batch-del-component", crashWant(0))
			report := crashSeedReport(t, st, "batch-del-report", crashWant(0))
			return &crashState{queryID: id}, []crashOp{query, component, report}
		},
		// The five targets' admission fence table sets (their write
		// and read tables, admit.go) are pairwise disjoint —
		// {saved_queries}, {components, component_refs,
		// layout_placements}, {report_templates},
		// {builtin_overrides}, the zone-set set — so no target can
		// block behind a peer's pending batch and miss the kill, which
		// is what a target sharing `metrics` with a peer did (every
		// zone-set write declares metrics in its write set). Two of
		// the five read back; those read-backs ask Manual mode to
		// apply.
		build: crashMidBatch(
			func(t *testing.T, st *store.Store, state *crashState) crashTarget {
				return crashTarget{
					entry: crashOp{Kind: "delete-query", Key: strconv.FormatInt(state.queryID, 10), Want: crashWant(0)},
					enqueue: func(st *store.Store) error {
						return st.DeleteQuery(state.queryID)
					},
				}
			},
			crashFixed(crashTarget{
				entry: crashOp{Kind: "delete-component", Key: "batch-del-component", Want: crashWant(0)},
				enqueue: func(st *store.Store) error {
					return st.DeleteComponent("batch-del-component")
				},
			}),
			crashFixed(crashTarget{
				entry: crashOp{Kind: "delete-report-template", Key: "batch-del-report", Want: crashWant(0)},
				enqueue: func(st *store.Store) error {
					return st.DeleteReportTemplate("batch-del-report")
				},
			}),
			crashFixed(crashTarget{ // an asker: its read-back pulls the batch through
				entry: crashOp{Kind: "save-builtin-override", Key: "batch-del-override"},
				enqueue: func(st *store.Store) error {
					_, err := st.SaveBuiltinOverride("batch-del-override", "<p>crash batch</p>")
					return err
				},
			}),
			crashFixed(crashTarget{ // a second asker
				entry: crashOp{Kind: "save-user-zone-set", Key: "batch-del-zones"},
				enqueue: func(st *store.Store) error {
					_, err := st.SaveUserZoneSet(models.ZoneSet{Name: "batch-del-zones", Map: "de_mirage"})
					return err
				},
			}),
		),
	}},
	{"batch-hold-append-override", &tenantScenario{
		point: writeback.CrashMidBatch,
		setup: func(t *testing.T, st *store.Store, _ string) (*crashState, []crashOp) {
			entry, id := crashSeedMetric(t, st, "batch-hold-metric", nil)
			return &crashState{metricID: id}, []crashOp{entry}
		},
		// Pairwise-disjoint fence table sets again ({metrics},
		// {query_history}, {builtin_overrides}, {report_templates}) —
		// deliberately no zone-set target here, because its write
		// set's `metrics` would fence it behind the hold. Two of the
		// four read back; the hold and the append enqueue on their
		// own.
		build: crashMidBatch(
			func(t *testing.T, st *store.Store, state *crashState) crashTarget {
				return crashTarget{
					entry: crashOp{Kind: "metric.hold.set", Key: strconv.FormatInt(state.metricID, 10)},
					enqueue: func(st *store.Store) error {
						return st.HoldMetric(state.metricID)
					},
				}
			},
			crashFixed(crashTarget{
				entry: crashOp{Kind: "append-query-history", Key: crashHistSQL},
				enqueue: func(st *store.Store) error {
					return st.AppendQueryHistory(models.QueryHistoryRow{SQL: crashHistSQL, OK: true})
				},
			}),
			crashFixed(crashTarget{ // an asker
				entry: crashOp{Kind: "save-builtin-override", Key: "batch-override"},
				enqueue: func(st *store.Store) error {
					_, err := st.SaveBuiltinOverride("batch-override", "<p>crash batch</p>")
					return err
				},
			}),
			crashFixed(crashTarget{ // a second asker
				entry: crashOp{Kind: "create-report-template", Key: "batch-override-report"},
				enqueue: func(st *store.Store) error {
					_, err := st.CreateReportTemplate(store.ReportTemplateRow{
						ID: "batch-override-report", Title: "Crash Batch", Scope: "match", Body: "{}",
					})
					return err
				},
			}),
		),
	}},
	{"batch-lifecycle", &tenantScenario{
		point: writeback.CrashMidBatch,
		setup: crashDrainSetup,
		// The tenants 10–12 kinds in one batch: three concurrent
		// targets whose admission fence table sets are pairwise
		// disjoint — {analysis_config, analysis_settings, buy_loadouts,
		// analysis_fingerprints, metrics}, {extraction_pending},
		// {builtin_overrides} — so no target can block behind a peer's
		// pending batch and miss the kill, and no zone-set or metric
		// target sits beside set-config's `metrics` write set. Two of
		// the three askers: SetConfig's own read-back and
		// SaveBuiltinOverride's, so whichever asker fires first, the
		// batch that dies holds at least two of them (the timing
		// assumption every batch case shares).
		build: crashMidBatch(
			crashFixed(crashTarget{ // an asker
				entry: crashOp{Kind: "set-config"}, // keyless: Key stays ""
				enqueue: func(st *store.Store) error {
					c := store.DefaultConfig
					c.TradeWindowS = 13
					_, _, err := st.SetConfig(c, models.DefaultBuyLoadouts(), map[float64]map[string]string{})
					return err
				},
			}),
			crashFixed(crashTarget{
				entry: crashOp{Kind: "mark-extraction-pending", Key: "crash batch marker"},
				enqueue: func(st *store.Store) error {
					return st.MarkExtractionPending("crash batch marker")
				},
			}),
			crashFixed(crashTarget{ // a second asker
				entry: crashOp{Kind: "save-builtin-override", Key: "batch-lifecycle-override"},
				enqueue: func(st *store.Store) error {
					_, err := st.SaveBuiltinOverride("batch-lifecycle-override", "<p>crash batch</p>")
					return err
				},
			}),
		),
	}},
}

// tenantScenarios is TestCrashChild's dispatch for the table above.
var tenantScenarios = func() map[string]*tenantScenario {
	m := make(map[string]*tenantScenario, len(tenantCrashScenarios))
	for _, c := range tenantCrashScenarios {
		m[c.name] = c.spec
	}
	return m
}()
