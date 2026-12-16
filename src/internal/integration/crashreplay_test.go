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
// durable_seq), and every kind × point combination outside the table
// (the covered combinations already run each decoder and apply from a
// record).

import (
	"database/sql"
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
}

// tenantScenarios is TestCrashChild's dispatch for the table above.
var tenantScenarios = func() map[string]*tenantScenario {
	m := make(map[string]*tenantScenario, len(tenantCrashScenarios))
	for _, c := range tenantCrashScenarios {
		m[c.name] = c.spec
	}
	return m
}()
