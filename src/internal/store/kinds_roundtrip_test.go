package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The payload round-trip (plan 3.3): only Durable payloads are
// journaled, so their inputs must survive JSON. Each fixture below is
// the enqueue-time state — inputs set, outputs zero, out-slots allocated
// the way the call site builds them — and every registered kind must
// have one. The test encodes it exactly as Enqueue does, decodes it
// through the registry, requires the decoded payload to DeepEqual the
// original, and then applies BOTH to the same fresh schema (each in its
// own transaction, rolled back) so the write each produces is compared
// row for row.
var durablePayloads = map[string]any{
	// Lifecycle and the Open-time repairs.
	"create-match-row":        &createMatchRowPayload{Path: "/demos/game.dem.zst", SHA: "abc123", Size: 4096},
	"set-match-status":        &setMatchStatusPayload{ID: 3, Status: "ready", ErrMsg: "boom"},
	"create-job":              &createJobPayload{Kind: "import", Path: "/demos/game.dem.zst"},
	"set-job-match":           &setJobMatchPayload{JobID: 2, MatchID: 3},
	"update-job":              &updateJobPayload{ID: 2, Status: "running", Stage: "parse", Progress: 0.5, ErrMsg: "e"},
	"cancel-job":              &cancelJobPayload{ID: 2},
	"save-extracted":          &saveExtractedPayload{MatchID: 7, EM: &models.ExtractedMatch{Match: models.Match{ID: 7, Path: "/demos/game.dem.zst", SHA256: "abc123", Map: "de_dust2"}}},
	"set-position-meta":       &setPositionMetaPayload{MatchID: 7, SampleRate: 64, Frames: 128, Encoding: "quantized"},
	"delete-match-data":       &deleteMatchDataPayload{ID: 5},
	"repair-jobs":             struct{}{},
	"repair-matches":          &repairMatchesPayload{},
	"mark-extraction-pending": &markExtractionPendingPayload{Reason: "weapon data"},
	"apply-extraction":        &extractionPayload{Write: ExtractionWrite{Packs: []MapPackWrite{{Pack: models.MapPack{Map: "de_dust2", Radar: "overhead"}, Zones: []models.Zone{{Name: "a", Label: "A", Polygon: [][2]float64{{0, 0}, {1, 1}}}}}}, WeaponsSet: true, Weapons: []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215}}}, PricesChanged: true},
	// User edits.
	"set-config":                 &setConfigPayload{C: models.AnalysisConfig{TradeWindowS: 5, TradeOppDistance: 1000, BlindFloorMS: 300}, Loadouts: models.DefaultBuyLoadouts(), FPSByRate: map[float64]map[string]string{64: {"KillCredit": "kc-v1"}}},
	"save-component":             &saveComponentPayload{Original: "old", Name: "new", Source: "<div/>", Refs: ComponentRefs{Components: []string{"a"}, Metrics: []string{"m"}}},
	"delete-component":           &deleteComponentPayload{Name: "comp"},
	"set-placements":             &setPlacementsPayload{Surface: "match-view", Rows: []PlacementRow{{Component: "builtin-rounds", Props: "{}", Hidden: true}}},
	"reset-placements":           &resetPlacementsPayload{Surface: "profile-view"},
	"append-query-history":       &appendQueryHistoryPayload{E: models.QueryHistoryRow{SQL: "SELECT 1", MS: 12, Rows: 1, OK: true, RanAt: time.Unix(1700000000, 0).UTC()}},
	"delete-query-history":       &deleteQueryHistoryPayload{ID: 2},
	"clear-query-history":        struct{}{},
	"save-query":                 &saveQueryPayload{Name: "q", Query: "SELECT 1", Description: "d"},
	"update-query":               &updateQueryPayload{Q: models.SavedQueryRow{ID: 1, Name: "q", SQL: "SELECT 1", Description: "d", CreatedAt: time.Unix(1700000000, 0).UTC()}},
	"delete-query":               &deleteQueryPayload{ID: 1},
	"create-report-template":     &createReportTemplatePayload{T: ReportTemplateRow{ID: "rt1", Title: "t", Scope: "career", Body: "b", Origin: "user", CreatedAt: time.Unix(1700000000, 0).UTC(), UpdatedAt: time.Unix(1700000001, 0).UTC()}},
	"update-report-template":     &updateReportTemplatePayload{T: ReportTemplateRow{ID: "rt1", Title: "t2", Scope: "match", Body: "b2", Origin: "user", CreatedAt: time.Unix(1700000000, 0).UTC(), UpdatedAt: time.Unix(1700000001, 0).UTC()}},
	"delete-report-template":     &deleteReportTemplatePayload{ID: "rt1"},
	"save-user-zone-set":         &saveUserZoneSetPayload{Set: models.ZoneSet{Name: "z", Map: "de_dust2", Zones: []models.Zone{{Label: "a", Polygon: [][2]float64{{0, 0}, {1, 1}}}}}},
	"restore-extracted-zone-set": &restoreExtractedZoneSetPayload{ID: 2},
	"delete-zone-set":            &deleteZoneSetPayload{ID: 2},
	"upsert-extracted-zone-set":  &upsertExtractedZoneSetPayload{MapName: "de_dust2", Zones: []models.Zone{{Name: "a", Label: "A", Polygon: [][2]float64{}}}},
	"set-active-zone-set":        &setActiveZoneSetPayload{MapName: "de_dust2", ID: 2},
	"clear-active-zone-set":      &clearActiveZoneSetPayload{MapName: "de_dust2"},
	"set-equipment-prices":       &setEquipmentPricesPayload{Prices: map[string]int{"weapon_ak47": 2700}},
	"save-builtin-override":      &saveBuiltinOverridePayload{ID: "metric:seed", Source: "SELECT 1"},
	"delete-builtin-override":    &deleteBuiltinOverridePayload{ID: "metric:seed"},
	// Metrics and plugins (payload values carrying out-slots).
	"metric.enable":             metricEnableOp{ID: 4, Enabled: true, out: &metricEnableResult{}},
	"metric.hold.set":           metricHoldOp{ID: 4, out: &metricHoldResult{}},
	"metric.hold.clear":         metricReleaseOp{ID: 4, out: &metricReleaseResult{}},
	"metric.delete":             metricDeleteOp{ID: 4, out: &metricDeleteResult{}},
	"metric.save":               metricSaveOp{M: models.MetricRow{ID: 4, Name: "m", Title: "T", Expr: "SELECT 1", RunExpr: "SELECT 1", Touched: []string{"matches"}, Format: "0.0"}, Deps: []string{"other"}, SemanticBump: true, Ov: &MetricOverrideWrite{Shipped: "s"}, RunExpr: "SELECT 1", Touched: []string{"matches"}, out: &metricSaveResult{}},
	"metrics.ensure-table":      metricsEnsureOp{out: &metricsEnsureResult{}},
	"plugin.upsert":             pluginUpsertOp{Row: PluginRow{ID: "p1", Name: "plug", Version: "1.0", Path: "/p", Hash: "h", Enabled: true}, out: &pluginUpsertResult{}},
	"plugin.enable":             pluginEnableOp{ID: "p1", Enabled: true, out: &pluginRowResult{}},
	"plugin.delete":             pluginDeleteOp{ID: "p1", out: &pluginRowResult{}},
	"plugin.metrics.replace":    pluginMetricsReplaceOp{PluginID: "p1", Defs: []PluginMetricDef{{Name: "pm", Title: "T", Expr: "SELECT 1", Format: "0.0", Deps: []string{"m"}}}, Runs: []string{"m1"}, out: &pluginMetricsResult{}},
	"plugin.metrics.delete":     pluginMetricsDeleteOp{PluginID: "p1", out: &pluginMetricsResult{}},
	"plugin.components.replace": pluginComponentsOp{PluginID: "p1", Defs: []PluginComponentDef{{Name: "pc", Source: "<div/>"}}, out: &pluginComponentsResult{}},
	"plugin.components.delete":  pluginComponentsDeleteOp{PluginID: "p1", out: &pluginComponentsResult{}},
	"plugin.components.refs":    pluginComponentRefsOp{PluginID: "p1", Rows: []PluginComponentRefRow{{Name: "pc", Refs: ComponentRefs{Metrics: []string{"m"}}}}, out: &pluginComponentRefsResult{}},
	"plugin.zonesets.replace":   pluginZoneSetsOp{PluginID: "p1", Sets: []models.ZoneSet{{Name: "z", Map: "de_dust2"}}, out: &pluginZoneSetsResult{}},
	"plugin.zonesets.delete":    pluginZoneSetsDeleteOp{PluginID: "p1", out: &pluginZoneSetsResult{}},
}

// timestampish matches the formats an apply's time.Now() can land in a
// stored column; the two runs of one fixture differ only there.
var timestampish = regexp.MustCompile(`\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:?\d{2})?`)

// TestDurablePayloadsRoundTripThroughTheJournal pins plan 3.3's payload
// rule end to end: every registered kind's enqueue-state payload
// survives encode → decode unchanged, and the decoded op applies the
// same write the original would have.
func TestDurablePayloadsRoundTripThroughTheJournal(t *testing.T) {
	// The fixture table is the kind list: every entry must be
	// registered — Enqueue refuses a kind nothing could replay — and
	// decodes through its registered version.
	for kind := range durablePayloads {
		if _, ok := writeback.KindVersion(kind); !ok {
			t.Errorf("fixture kind %q is not registered", kind)
		}
	}
	s := openMem(t)
	for kind := range durablePayloads {
		t.Run(kind, func(t *testing.T) {
			fixture := durablePayloads[kind]
			// Encode exactly as Enqueue does at the acknowledgement
			// point (json.Marshal of the payload).
			b, err := json.Marshal(fixture)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			version, _ := writeback.KindVersion(kind)
			op, err := writeback.DecodeRecord(writeback.JournalRecord{
				Seq: 1, Tenant: "test", Kind: kind, Version: version, Payload: b,
			})
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if !reflect.DeepEqual(fixture, op.Payload) {
				t.Errorf("payload changed across the round trip:\n original: %#v\n decoded:  %#v", fixture, op.Payload)
			}
			// The same op, applied for each payload in its own
			// rolled-back transaction: the write must be identical.
			wantErr, wantDump := applyAndDump(t, s, op, fixture)
			gotErr, gotDump := applyAndDump(t, s, op, op.Payload)
			if wantErr != gotErr {
				t.Errorf("apply errors differ:\n original: %s\n decoded:  %s", wantErr, gotErr)
			}
			if wantDump != gotDump {
				t.Errorf("applied writes differ:\n--- original ---\n%s\n--- decoded ---\n%s", wantDump, gotDump)
			}
		})
	}
}

// applyAndDump runs op's apply for payload inside one transaction on the
// fresh schema and rolls it back, returning the apply's error ("" when
// it succeeded) and every table's rows. Timestamps an apply stamps with
// time.Now() are normalized: they differ by microseconds between runs
// and carry no payload information.
func applyAndDump(t *testing.T, s *Store, op writeback.Op, payload any) (string, string) {
	t.Helper()
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := op.Apply(tx, payload); err != nil {
		return err.Error(), ""
	}
	return "", dumpTables(t, tx)
}

// dumpTables selects every schema table's rows in rowid order, one line
// per row, with timestamps normalized.
func dumpTables(t *testing.T, tx *sql.Tx) string {
	t.Helper()
	rows, err := tx.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			t.Fatalf("scan table name: %v", err)
		}
		tables = append(tables, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("list tables: %v", err)
	}
	var sb strings.Builder
	for _, table := range tables {
		rs, err := tx.Query(`SELECT * FROM ` + table + ` ORDER BY rowid`)
		if err != nil {
			t.Fatalf("dump %s: %v", table, err)
		}
		cols, err := rs.Columns()
		if err != nil {
			rs.Close()
			t.Fatalf("dump %s: %v", table, err)
		}
		for rs.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rs.Scan(ptrs...); err != nil {
				rs.Close()
				t.Fatalf("dump %s: %v", table, err)
			}
			parts := make([]string, len(vals))
			for i, v := range vals {
				parts[i] = fmt.Sprintf("%s=%s", cols[i], timestampish.ReplaceAllString(fmt.Sprint(v), "TS"))
			}
			fmt.Fprintf(&sb, "%s %s\n", table, strings.Join(parts, " "))
		}
		if err := rs.Err(); err != nil {
			rs.Close()
			t.Fatalf("dump %s: %v", table, err)
		}
		rs.Close()
	}
	return sb.String()
}
