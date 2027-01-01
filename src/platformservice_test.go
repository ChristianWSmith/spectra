package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adrg/xdg"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/plugin"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// useTempXDG points the XDG data dir at a temp dir for one test (plugin
// dir + match sidecar dirs + DB path resolve there), restoring the cached
// xdg state afterwards.
func useTempXDG(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("XDG_DATA_HOME", tmp)
	xdg.Reload()
	t.Cleanup(xdg.Reload)
	return tmp
}

// seedPlatformMatch builds a store fixture with convar payload variants
// (the three shapes the extractor emits across game builds) and returns
// the match id.
func seedPlatformMatch(t *testing.T, st *store.Store) int64 {
	t.Helper()
	return seedPlatformMatchAs(t, st, "/demos/platform-fixture.dem", "sha-platform-fixture", "De_Inferno")
}

// seedPlatformMatchAs is seedPlatformMatch with its own identity and map: a
// test that needs MORE THAN ONE fixture match (a profile or map pool with
// several targets) seeds each with a distinct path and sha (matches.sha256
// is UNIQUE) and, when the map pool is what is under test, an official map
// name (mappack.IsMapName gates that pool, exactly as the metric read gate's
// does).
func seedPlatformMatchAs(t *testing.T, st *store.Store, path, sha, mapName string) int64 {
	t.Helper()
	id, err := st.CreateMatchRow(path, sha, 7)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{
		Match: models.Match{
			Map: mapName, TickRate: 64, DurationTicks: 1280, Frames: 1280,
			EntityClasses: 211, EndEntityCount: 77, ParserVersion: "vtest-1",
			ExtractedAt:   time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC),
			WarningsCount: 2, EncryptedMessages: 3, RealRounds: 1,
		},
		GenericEvents: []models.GenericEvent{
			{Name: "server_cvar", Tick: 10, Round: 1, PayloadJSON: `{"cvarname":"sv_alltalk","cvarvalue":"true"}`},
			{Name: "server_cvar", Tick: 20, Round: 1, PayloadJSON: `{"name":"mp_roundtime_defuse","value":"1.92"}`},
			{Name: "server_cvar", Tick: 30, Round: 1, PayloadJSON: `{"cvar":"fps_max","value":"400"}`},
			{Name: "server_cvar", Tick: 40, Round: 1, PayloadJSON: `{"convars":{"sv_cheats":"0","mp_freezetime":"15"}}`},
			{Name: "player_connect", Tick: 5, Round: 0, PayloadJSON: `{"name":"late"}`},
		},
	}
	for i := 0; i < 4; i++ {
		side := "ct"
		if i >= 2 {
			side = "t"
		}
		em.Players = append(em.Players, models.Player{
			SteamID: string(rune('1' + i)), Name: "p" + string(rune('0'+i)),
			Side: side, FinalStatePresent: true,
		})
		em.PlayerStats = append(em.PlayerStats, models.PlayerStats{
			SteamID: string(rune('1' + i)), Side: side, Name: "p" + string(rune('0'+i)),
		})
	}
	em.Rounds = []models.Round{{Number: 1, Winner: "ct", Reason: "CTWin", StartTick: 0, WinTick: 1279}}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	return id
}

const rootTestPlugin = `{
  "id": "root-plug",
  "name": "Root Plug",
  "version": "1.0.0",
  "capabilities": {"metrics": {}, "report_templates": {}},
  "metrics": [
    {"name": "root_count", "title": "Root count", "expr": "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"}
  ],
  "reportTpls": [
    {"id": "root-match", "title": "Root match", "scope": "match", "body": "root plugin: {{.Match.Map}}"}
  ]
}`

// writeRootPluginFile writes rootTestPlugin as a single-file bundle
// SOURCE (the only install source since w27 — folder sources are
// refused) to a temp dir and returns its path (the lifecycle test and the
// sweep-trigger tests share it — one spelling of the manifest-on-disk
// setup).
func writeRootPluginFile(t *testing.T) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), plugin.ManifestName)
	if err := os.WriteFile(f, []byte(rootTestPlugin), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return f
}

func TestPluginLifecycleViaService(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedPlatformMatch(t, st)
	// The refusal refuses an UNANALYZED ready match, so every render test
	// stamps its fixture first (storetest stamps the way analyze does).
	storetest.StampAnalyzed(t, st, id)
	svc := &PlatformService{st: st}

	src := writeRootPluginFile(t)

	got, err := svc.InstallPlugin(src)
	if err != nil {
		t.Fatalf("InstallPlugin: %v", err)
	}
	if got.Manifest.ID != "root-plug" || !got.Enabled || got.Error != "" {
		t.Fatalf("install state mismatch: %+v", got)
	}
	if n, err := pluginMetricCount(st, "root-plug"); err != nil || n != 1 {
		t.Fatalf("plugin metric rows = %d, %v, want 1", n, err)
	}

	list, err := svc.ListPlugins()
	if err != nil || len(list) != 1 {
		t.Fatalf("ListPlugins: %v, %+v", err, list)
	}
	tpls, err := svc.ListReportTemplates()
	if err != nil {
		t.Fatalf("ListReportTemplates: %v", err)
	}
	var found bool
	for _, tp := range tpls {
		if tp.ID == "root-match" && tp.Origin == "plugin" {
			found = true
		}
	}
	if !found {
		t.Fatalf("plugin template missing from ListReportTemplates: %+v", tpls)
	}

	// Render the plugin template against the seeded match.
	out, err := svc.RenderReport("root-match", id, "", "")
	if err != nil {
		t.Fatalf("RenderReport(plugin): %v", err)
	}
	if out != "root plugin: De_Inferno" {
		t.Fatalf("plugin render = %q", out)
	}
	// Builtin template renders through the same path.
	mout, err := svc.RenderReport("match.md", id, "", "")
	if err != nil {
		t.Fatalf("RenderReport(builtin): %v", err)
	}
	if !strings.Contains(mout, "De_Inferno") {
		t.Fatalf("builtin match.md missing map:\n%s", mout)
	}
	if _, err := svc.RenderReport("nope.md", id, "", ""); err == nil {
		t.Fatal("RenderReport(missing template) succeeded")
	}

	// Disable: metrics rows gone, template gone from list; enable: back.
	if _, err := svc.SetPluginEnabled("root-plug", false); err != nil {
		t.Fatalf("SetPluginEnabled(false): %v", err)
	}
	if n, err := pluginMetricCount(st, "root-plug"); err != nil || n != 0 {
		t.Fatalf("metric rows after disable = %d, %v, want 0", n, err)
	}
	tpls, err = svc.ListReportTemplates()
	if err != nil {
		t.Fatalf("ListReportTemplates: %v", err)
	}
	for _, tp := range tpls {
		if tp.ID == "root-match" {
			t.Fatal("disabled plugin template still listed")
		}
	}
	if _, err := svc.SetPluginEnabled("root-plug", true); err != nil {
		t.Fatalf("SetPluginEnabled(true): %v", err)
	}
	if n, err := pluginMetricCount(st, "root-plug"); err != nil || n != 1 {
		t.Fatalf("metric rows after enable = %d, %v, want 1", n, err)
	}

	if err := svc.RemovePlugin("root-plug"); err != nil {
		t.Fatalf("RemovePlugin: %v", err)
	}
	if n, err := pluginMetricCount(st, "root-plug"); err != nil || n != 0 {
		t.Fatalf("metric rows after remove = %d, %v, want 0", n, err)
	}
	if list, err := svc.ListPlugins(); err != nil || len(list) != 0 {
		t.Fatalf("ListPlugins after remove: %v, %+v", err, list)
	}
}

// --- The owner ruling (2026-11-16): plugin ops trigger the metric sweep ---

// --- Plugin ops and lazy metric values (LAZY-METRICS-PLAN.md) ---

// TestPluginOpsComputeNothing (was TestPluginOpsTriggerTheMetricSweep): the
// sweep-era trigger is gone. A plugin op writes its metric rows and marks
// dependents behind in the store, and computes no value: after install,
// enable, disable and remove, the plugin's metric has no stored rows, and a
// failed op changes nothing. A nil-plugin-hook service is the only shape now.
func TestPluginOpsComputeNothing(t *testing.T) {
	useTempXDG(t)
	f := newSeededFixture(t)
	svc := &PlatformService{st: f.st}
	src := writeRootPluginFile(t)

	if _, err := svc.InstallPlugin(src); err != nil {
		t.Fatalf("InstallPlugin: %v", err)
	}
	upID := mustID(t, f.st, "root_count")
	if n := storedRows(t, f.st, upID); n != 0 {
		t.Fatalf("stored rows after install = %d, want 0 (no compute on a plugin op)", n)
	}
	if _, err := svc.SetPluginEnabled("root-plug", false); err != nil {
		t.Fatalf("SetPluginEnabled(false): %v", err)
	}
	if _, err := svc.SetPluginEnabled("root-plug", true); err != nil {
		t.Fatalf("SetPluginEnabled(true): %v", err)
	}
	upID = mustID(t, f.st, "root_count")
	if n := storedRows(t, f.st, upID); n != 0 {
		t.Fatalf("stored rows after re-enable = %d, want 0 (no compute on a plugin op)", n)
	}
	if err := svc.RemovePlugin("root-plug"); err != nil {
		t.Fatalf("RemovePlugin: %v", err)
	}

	// A failed attempt is an error and changes nothing further.
	if _, err := svc.SetPluginEnabled("root-plug", true); err == nil {
		t.Fatal("SetPluginEnabled on a removed plugin succeeded")
	}
	if err := svc.RemovePlugin("root-plug"); err == nil {
		t.Fatal("RemovePlugin on a removed plugin succeeded")
	}
	if _, err := svc.InstallPlugin(filepath.Join(t.TempDir(), "no-such-bundle")); err == nil {
		t.Fatal("InstallPlugin of a missing bundle succeeded")
	}
}

// TestPluginEnableRecomputesPluginMetrics pins owner outcome (a) on the lazy
// path: after a re-enable the plugin's metric row comes back WITHOUT stored
// values (the old rows cascade-died with the deleted metric), it is behind
// until a read asks for it, and the first read computes it to FRESH — not
// stuck behind for the session. (Was: the enable's sweep computed it.)
func TestPluginEnableRecomputesPluginMetrics(t *testing.T) {
	useTempXDG(t)
	f := newSeededFixture(t)
	metrics.InstallReadGate(f.st)
	svc := &PlatformService{st: f.st}
	src := writeRootPluginFile(t)

	// Install (enabled by default), then the first read computes it.
	if _, err := svc.InstallPlugin(src); err != nil {
		t.Fatalf("InstallPlugin: %v", err)
	}
	upID := mustID(t, f.st, "root_count")
	readAllMatches(t, f, upID)
	if got := stateOf(t, f.svc, upID).State; got != MetricStateFresh {
		t.Fatalf("installed plugin metric state after the first read = %q, want %q", got, MetricStateFresh)
	}
	if n := storedRows(t, f.st, upID); n == 0 {
		t.Fatal("installed plugin metric has no stored rows after the first read")
	}

	// Disable → the row and its values are gone entirely.
	if _, err := svc.SetPluginEnabled("root-plug", false); err != nil {
		t.Fatalf("SetPluginEnabled(false): %v", err)
	}
	if n, err := pluginMetricCount(f.st, "root-plug"); err != nil || n != 0 {
		t.Fatalf("plugin metric rows after disable = %d, %v, want 0", n, err)
	}

	// Re-enable → a NEW row (re-resolved by name — the id churns) with no
	// values, behind; the next read computes it to fresh.
	if _, err := svc.SetPluginEnabled("root-plug", true); err != nil {
		t.Fatalf("SetPluginEnabled(true): %v", err)
	}
	upID = mustID(t, f.st, "root_count") // delete + re-insert churns the id
	if n := storedRows(t, f.st, upID); n != 0 {
		t.Fatalf("re-enabled plugin metric has %d stored rows before any read, want 0", n)
	}
	readAllMatches(t, f, upID)
	if got := stateOf(t, f.svc, upID).State; got != MetricStateFresh {
		t.Fatalf("re-enabled plugin metric state after the read = %q, want %q", got, MetricStateFresh)
	}
	if n := storedRows(t, f.st, upID); n == 0 {
		t.Fatal("re-enabled plugin metric has no stored rows after the read")
	}
}

// readAllMatches reads one metric for every ready match: the lazy path's
// equivalent of "every unit computed" (the read gate computes the unit).
func readAllMatches(t *testing.T, f *depsFixture, metricID int64) {
	t.Helper()
	for _, id := range readyMatchIDs(t, f.st) {
		if _, err := f.st.GetMetricValuesForMatch(id, []int64{metricID}); err != nil {
			t.Fatalf("read of match %d: %v", id, err)
		}
	}
}

func TestHandleExportRoutes(t *testing.T) {
	useTempXDG(t)
	// The library.db route streams data.DBPath() — open the store there so
	// the file exists.
	if err := data.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	st, err := store.Open(data.DBPath())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedPlatformMatch(t, st)
	storetest.StampAnalyzed(t, st, id)

	// Report attachment: template id with extension.
	req := httptest.NewRequest("GET", "/api/export/1/report?template=match.md", nil)
	rec := httptest.NewRecorder()
	handleExport(st, rec, req, "1/report")
	if rec.Code != 200 {
		t.Fatalf("report route code = %d, body %s", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="Spectra-1-match.md"` {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "markdown") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "De_Inferno") {
		t.Fatalf("report body missing map:\n%s", rec.Body.String())
	}

	// The player and round scopes are retired (owner ruling, 2026-12-03):
	// their builtins are gone, so the route answers them 404.
	for _, retired := range []string{"player.md", "round.md"} {
		req = httptest.NewRequest("GET", "/api/export/1/report?template="+retired+"&steamId=1&round=1", nil)
		rec = httptest.NewRecorder()
		handleExport(st, rec, req, "1/report")
		if rec.Code != 404 {
			t.Fatalf("retired template %s code = %d, want 404", retired, rec.Code)
		}
	}

	// Missing template → 404; missing param → 400; missing match → 404.
	req = httptest.NewRequest("GET", "/api/export/1/report?template=nope.md", nil)
	rec = httptest.NewRecorder()
	handleExport(st, rec, req, "1/report")
	if rec.Code != 404 {
		t.Fatalf("missing template code = %d, want 404", rec.Code)
	}
	req = httptest.NewRequest("GET", "/api/export/1/report", nil)
	rec = httptest.NewRecorder()
	handleExport(st, rec, req, "1/report")
	if rec.Code != 400 {
		t.Fatalf("missing template param code = %d, want 400", rec.Code)
	}
	req = httptest.NewRequest("GET", "/api/export/999/report?template=match.md", nil)
	rec = httptest.NewRecorder()
	handleExport(st, rec, req, "999/report")
	if rec.Code != 404 {
		t.Fatalf("missing match code = %d, want 404", rec.Code)
	}

	// library.db streams the SQLite file.
	req = httptest.NewRequest("GET", "/api/export/library.db", nil)
	rec = httptest.NewRecorder()
	handleExport(st, rec, req, "library.db")
	if rec.Code != 200 {
		t.Fatalf("library.db code = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/vnd.sqlite3" {
		t.Fatalf("library.db Content-Type = %q", ct)
	}
	if rec.Body.Len() == 0 {
		t.Fatal("library.db body empty")
	}
	_ = id
}

// TestReportTemplateLifecycleViaService pins the Reports Builder's
// storage contract at the SERVICE layer: the server-side shape gates (the
// frontend never decides what is stored), the slug mint (the plugin
// manifest's id contract, de-duped), the three-origin list composition,
// one render path shared by a stored template and a draft preview, and
// the read-only rule for built-in/plugin sources (fork on save — the
// metric editor's rule, Builder.svelte's `id: 0` payload).
func TestReportTemplateLifecycleViaService(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	matchID := seedPlatformMatch(t, st)
	storetest.StampAnalyzed(t, st, matchID)
	svc := &PlatformService{st: st}

	// Server-side validation: scope, title and body are all required,
	// and the vocabulary is the manifest's own.
	for _, bad := range []ReportTemplate{
		{Title: "T", Scope: "career", Body: "x"},
		{Title: "", Scope: "match", Body: "x"},
		{Title: "T", Scope: "match", Body: "   "},
	} {
		if _, err := svc.SaveReportTemplate(bad); err == nil {
			t.Errorf("SaveReportTemplate(%+v) succeeded, want a validation error", bad)
		}
	}

	// The map scope is part of the same vocabulary: a map report template
	// saves exactly like a match or profile one (and is removed again, so
	// the lifecycle below still owns the whole stored catalog).
	mt, err := svc.SaveReportTemplate(ReportTemplate{Title: "Map Summary", Scope: "map", Body: "m={{.MapName}}"})
	if err != nil {
		t.Fatalf("SaveReportTemplate(map scope): %v", err)
	}
	if err := svc.DeleteReportTemplate(mt.ID); err != nil {
		t.Fatalf("DeleteReportTemplate(map scope): %v", err)
	}

	// Create: the id is minted from the title, in the manifest's slug
	// shape, with origin "user" whatever the caller claimed.
	created, err := svc.SaveReportTemplate(ReportTemplate{
		Title: "Match Summary!", Scope: "match", Body: "map={{.Match.Map}}",
		Origin: "builtin", // ignored — the stored row is always the user's
	})
	if err != nil {
		t.Fatalf("SaveReportTemplate(create): %v", err)
	}
	if created.ID != "match-summary" {
		t.Fatalf("minted id = %q, want match-summary", created.ID)
	}
	if !plugin.ValidSlug(created.ID) {
		t.Fatalf("minted id %q is not a plugin-manifest slug", created.ID)
	}
	if created.Origin != "user" {
		t.Fatalf("created origin = %q, want user", created.Origin)
	}

	// De-dupe: the same title mints a distinct id instead of colliding.
	two, err := svc.SaveReportTemplate(ReportTemplate{
		Title: "Match Summary!", Scope: "match", Body: "second",
	})
	if err != nil {
		t.Fatalf("SaveReportTemplate(dup): %v", err)
	}
	if two.ID != "match-summary-2" || !plugin.ValidSlug(two.ID) {
		t.Fatalf("de-duped id = %q, want match-summary-2", two.ID)
	}

	// The list composes all three origins (builtin → user → plugin) and
	// both stored rows ride with their origin attribute.
	list, err := svc.ListReportTemplates()
	if err != nil {
		t.Fatalf("ListReportTemplates: %v", err)
	}
	seen := map[string]string{}
	for _, tp := range list {
		seen[tp.ID] = tp.Origin
	}
	if o := seen["match.md"]; o != "builtin" {
		t.Fatalf("builtin origin = %q, want builtin", o)
	}
	if o := seen["match-summary"]; o != "user" {
		t.Fatalf("user origin = %q, want user", o)
	}
	if o := seen["match-summary-2"]; o != "user" {
		t.Fatalf("second user origin = %q, want user", o)
	}

	// A stored user template renders through the SAME path as a builtin.
	out, err := svc.RenderReport("match-summary", matchID, "", "")
	if err != nil {
		t.Fatalf("RenderReport(user): %v", err)
	}
	if out != "map=De_Inferno" {
		t.Fatalf("user render = %q, want map=De_Inferno", out)
	}

	// Read-only sources never write through: a builtin's dotted id fails
	// the slug shape, an unknown slug names no stored row — and the
	// builtin itself still renders afterwards.
	if _, err := svc.SaveReportTemplate(ReportTemplate{
		ID: "match.md", Title: "x", Scope: "match", Body: "x",
	}); err == nil {
		t.Fatal("saving against a builtin id succeeded")
	}
	if _, err := svc.SaveReportTemplate(ReportTemplate{
		ID: "no-such-template", Title: "x", Scope: "match", Body: "x",
	}); err == nil {
		t.Fatal("saving against an unknown id succeeded")
	}
	if _, err := svc.RenderReport("match.md", matchID, "", ""); err != nil {
		t.Fatalf("builtin render after rejected saves: %v", err)
	}

	// Delete: a user row goes, a builtin id touches nothing.
	if err := svc.DeleteReportTemplate("match-summary"); err != nil {
		t.Fatalf("DeleteReportTemplate: %v", err)
	}
	if err := svc.DeleteReportTemplate("match.md"); err == nil {
		t.Fatal("deleting a builtin id succeeded")
	}
	if _, err := svc.RenderReport("match-summary", matchID, "", ""); err == nil {
		t.Fatal("deleted template still renders")
	}
	rows, err := st.ListReportTemplates()
	if err != nil || len(rows) != 1 || rows[0].ID != "match-summary-2" {
		t.Fatalf("stored rows after delete = %+v, %v, want only match-summary-2", rows, err)
	}

	// The draft preview runs the SAME render path against a target and
	// stores NOTHING (its scope is validated like a stored row's).
	draft, err := svc.RenderReportDraft("match", "draft map={{.Match.Map}}", matchID, "", "")
	if err != nil {
		t.Fatalf("RenderReportDraft: %v", err)
	}
	if draft != "draft map=De_Inferno" {
		t.Fatalf("draft render = %q, want draft map=De_Inferno", draft)
	}
	if _, err := svc.RenderReportDraft("career", "x", matchID, "", ""); err == nil {
		t.Fatal("draft with an unknown scope succeeded")
	}
	if _, err := svc.RenderReportDraft("match", "   ", matchID, "", ""); err == nil {
		t.Fatal("draft with an empty body succeeded")
	}
	rows, err = st.ListReportTemplates()
	if err != nil || len(rows) != 1 || rows[0].ID != "match-summary-2" {
		t.Fatalf("stored rows after a draft = %+v, %v, want exactly one", rows, err)
	}
}

// TestBuildPluginBundle pins the Settings "Build plugin…" save-time
// contract (w23): the picked ids are re-resolved SERVER-side against
// stored rows (user-origin metrics only — a builtin id is refused, an
// unknown id is refused), the single-file manifest comes back with its
// metrics + reportTpls inlined and hash EMPTY, the id auto-derives as a
// slug of the name, version defaults to 1.0.0, and every expression
// passes the metrics engine before any text is returned. The composed
// file is then installed back through the ordinary InstallPlugin path —
// what we hand the save dialog must be installable by construction.
func TestBuildPluginBundle(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	svc := &PlatformService{st: st}

	// Fixtures: one user metric, one user template (through the service,
	// so the stored row carries the shape a real save writes).
	m, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: "my_count", Title: "My count", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id",
		Origin: "user",
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	tpl, err := svc.SaveReportTemplate(ReportTemplate{
		Title: "My report", Scope: "match", Body: "map={{.Match.Map}}",
	})
	if err != nil {
		t.Fatalf("SaveReportTemplate: %v", err)
	}

	// Happy path: an empty version lands on the default, the id derives
	// from the name, both selections are inlined, and hash stays empty.
	out, err := svc.BuildPluginBundle("My Plugin", "", []int64{m.ID}, []string{tpl.ID}, nil, nil)
	if err != nil {
		t.Fatalf("BuildPluginBundle: %v", err)
	}
	man, err := plugin.ValidateManifest([]byte(out))
	if err != nil {
		t.Fatalf("composed output fails the manifest validator: %v", err)
	}
	if man.ID != "my-plugin" {
		t.Errorf("derived id = %q, want my-plugin (the name's slug)", man.ID)
	}
	if man.Version != "1.0.0" {
		t.Errorf("version = %q, want the 1.0.0 default", man.Version)
	}
	if man.FormatVersion != 1 || !strings.Contains(out, `"formatVersion": 1`) {
		t.Errorf("formatVersion = %d (written: %v), want 1 written in the bundle", man.FormatVersion, strings.Contains(out, `"formatVersion": 1`))
	}
	if man.Hash != "" {
		t.Errorf("hash = %q, want empty (a single-file manifest can never pin its own hash)", man.Hash)
	}
	if !strings.Contains(out, `"reportTpls"`) || !strings.Contains(out, `"metrics"`) {
		t.Errorf("composed JSON missing the inlined sections:\n%s", out)
	}
	if len(man.Metrics) != 1 || man.Metrics[0].Name != "my_count" ||
		man.Metrics[0].Expr != "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id" {
		t.Errorf("inlined metrics = %+v, want the one stored user metric", man.Metrics)
	}
	if len(man.ReportTpls) != 1 || man.ReportTpls[0].ID != tpl.ID ||
		man.ReportTpls[0].Body != "map={{.Match.Map}}" || man.ReportTpls[0].Scope != "match" {
		t.Errorf("inlined templates = %+v, want the one stored user template", man.ReportTpls)
	}
	if _, err := plugin.CheckMetrics(man, metrics.BuiltinLookup(st)); err != nil {
		t.Errorf("inlined expression fails the metric gate: %v", err)
	}

	// The composed file installs back cleanly (the save dialog's payload
	// is a valid single-file bundle end to end).
	mp := filepath.Join(t.TempDir(), plugin.ManifestName)
	if err := os.WriteFile(mp, []byte(out), 0o644); err != nil {
		t.Fatalf("write composed manifest: %v", err)
	}
	got, err := svc.InstallPlugin(mp)
	if err != nil {
		t.Fatalf("InstallPlugin(composed): %v", err)
	}
	if got.Manifest.ID != "my-plugin" {
		t.Fatalf("installed id = %q, want my-plugin", got.Manifest.ID)
	}
	if n, err := pluginMetricCount(st, "my-plugin"); err != nil || n != 1 {
		t.Fatalf("installed metric rows = %d, %v, want 1", n, err)
	}

	// Validation failures, all server-side:
	//   a name that folds to a slug shorter than the 2-char floor,
	//   a name with no letters or digits at all,
	//   an id naming no stored metric,
	//   a BUILTIN metric id (eligibility: built-ins are immutable and a
	//   bundled builtin name would replace the recipient's row),
	//   an expression the metrics engine rejects.
	for _, bad := range []struct {
		name, version string
		metricIDs     []int64
		templateIDs   []string
		want          string
	}{
		{"A", "", nil, nil, "letters or digits"},
		{"!!!", "", nil, nil, "letters or digits"},
		{"Fine", "", []int64{999999}, nil, "no metric with that id"},
		{"Fine", "", []int64{firstBuiltinMetricID(t, st)}, nil, "only your own metrics"},
	} {
		if _, err := svc.BuildPluginBundle(bad.name, bad.version, bad.metricIDs, bad.templateIDs, nil, nil); err == nil {
			t.Errorf("BuildPluginBundle(%q, %v) succeeded, want %q", bad.name, bad.metricIDs, bad.want)
		} else if !strings.Contains(err.Error(), bad.want) {
			t.Errorf("BuildPluginBundle(%q) error = %q, want it to mention %q", bad.name, err, bad.want)
		}
	}
	// A broken expression reaches the engine's own validation, named with
	// the metric (the stored row carries it — nothing validates exprs at
	// the raw store write).
	badRow, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: "bad_expr", Title: "Bad", Expr: "nonsense", Origin: "user",
	}, nil, false)

	if err != nil {
		t.Fatalf("SaveMetricWithDeps(bad expr): %v", err)
	}
	if _, err := svc.BuildPluginBundle("Fine", "", []int64{badRow.ID}, nil, nil, nil); err == nil {
		t.Fatal("a bundle with an engine-invalid expression succeeded")
	}
	// An unknown template id is refused the same way.
	if _, err := svc.BuildPluginBundle("Fine", "", nil, []string{"no-such-template"}, nil, nil); err == nil {
		t.Fatal("a bundle naming no stored template succeeded")
	}
	// The unknown-scope gate: stored rows are CHECK-constrained to their
	// vocabularies, so no stored row can carry a bad scope — the negative
	// lives at the SAME ValidateManifest call this method round-trips its
	// output through (plugin_test.go pins the gate itself; this documents
	// it as THIS method's chain).
	if _, err := plugin.ValidateManifest([]byte(
		`{"id":"scope-plug","name":"S","version":"1","reportTpls":[{"id":"tpl-x","title":"t","scope":"career","body":"x"}]}`,
	)); err == nil || !strings.Contains(err.Error(), "match|profile|map") {
		t.Errorf("manifest gate let an unknown template scope through: %v", err)
	}
}

// firstBuiltinMetricID returns the id of any schema-seeded builtin metric
// (the eligibility fixture above — every fresh store carries them).
func firstBuiltinMetricID(t *testing.T, st *store.Store) int64 {
	t.Helper()
	rows, err := st.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	for _, r := range rows {
		if r.Origin == "builtin" {
			return r.ID
		}
	}
	t.Fatal("no builtin metric in the fixture store")
	return 0
}

// TestInstallRefusesBuiltinMetricCollision pins the install-side refusal
// end to end (w23): a bundle whose metric names a built-in fails the
// install with the store's clear error and mutates NOTHING — no registry
// row, no bundle copy, the built-in row untouched.
func TestInstallRefusesBuiltinMetricCollision(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	svc := &PlatformService{st: st}

	const hijack = `{
  "id": "hijack-plug",
  "name": "Hijack",
  "version": "1.0.0",
  "metrics": [
    {"name": "match_trade_rate", "title": "Not really", "expr": "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"}
  ]
}`
	// w27: the source is the manifest FILE itself.
	src := filepath.Join(t.TempDir(), plugin.ManifestName)
	if err := os.WriteFile(src, []byte(hijack), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	if _, err := svc.InstallPlugin(src); err == nil {
		t.Fatal("installing a builtin-colliding bundle succeeded")
	} else if !strings.Contains(err.Error(), "built-in") {
		t.Errorf("install error = %q, want the built-in collision refusal", err)
	}
	// Nothing landed: no registry row …
	if list, err := svc.ListPlugins(); err != nil || len(list) != 0 {
		t.Fatalf("ListPlugins after refusal = %+v, %v, want empty", list, err)
	}
	// … and the built-in row keeps its origin and its expression.
	row, err := st.GetMetricByName("match_trade_rate")
	if err != nil {
		t.Fatalf("GetMetricByName(match_trade_rate): %v", err)
	}
	if row.Origin != "builtin" {
		t.Fatalf("match_trade_rate origin after refusal = %q, want builtin", row.Origin)
	}
}

// pluginMetricCount counts the metrics rows one plugin owns, through the live
// metric list (ListMetrics carries each row's plugin id).
func pluginMetricCount(st *store.Store, pluginID string) (int, error) {
	rows, err := st.ListMetrics()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rows {
		if r.PluginID == pluginID {
			n++
		}
	}
	return n, nil
}

// TestBundleSharedGate pins that a bundle validates what save accepts: a user copy of a built-in
// saves, bundles and installs (its metric() reads a built-in, which ships with the app); a macro
// metric bundles and installs with its expanded run form stored; a metric that reads a metric the
// bundle carries bundles and installs, with the dependency edge; a metric that reads an unbundled
// user metric is refused with the message that names the fix.
func TestBundleSharedGate(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	svc := &PlatformService{st: st}
	msvc := &MetricsService{st: st}

	// installComposed writes a composed bundle to disk and installs it through the service.
	installComposed := func(t *testing.T, out string) {
		t.Helper()
		mp := filepath.Join(t.TempDir(), plugin.ManifestName)
		if err := os.WriteFile(mp, []byte(out), 0o644); err != nil {
			t.Fatalf("write composed manifest: %v", err)
		}
		if _, err := svc.InstallPlugin(mp); err != nil {
			t.Fatalf("InstallPlugin(composed): %v", err)
		}
	}

	// (a) A user copy of the built-in career_adr: the same statement, a new name.
	builtin, err := st.GetMetricByName("career_adr")
	if err != nil {
		t.Fatalf("GetMetricByName(career_adr): %v", err)
	}
	copyRow, err := msvc.SaveMetric(models.MetricRow{
		Name: "career_adr_2", Title: "Career ADR 2", Expr: builtin.Expr, Format: builtin.Format, Origin: "user",
	})
	if err != nil {
		t.Fatalf("SaveMetric(user copy of career_adr): %v", err)
	}
	out, err := svc.BuildPluginBundle("Career Copy", "", []int64{copyRow.ID}, nil, nil, nil)
	if err != nil {
		t.Fatalf("BuildPluginBundle(user copy of career_adr): %v", err)
	}
	installComposed(t, out)
	if n, err := pluginMetricCount(st, "career-copy"); err != nil || n != 1 {
		t.Fatalf("installed metric rows = %d, %v, want 1", n, err)
	}
	installed, err := st.GetMetricByName("career_adr_2")
	if err != nil {
		t.Fatalf("GetMetricByName(career_adr_2): %v", err)
	}
	if installed.Origin != "plugin" || installed.RunExpr == "" || strings.Contains(installed.RunExpr, "{{") {
		t.Errorf("installed career_adr_2 = origin %q, run form %q; want a plugin row carrying the expanded statement",
			installed.Origin, installed.RunExpr)
	}

	// (b) A user metric using a macro bundles and installs; its run form is the expansion.
	macro, err := msvc.SaveMetric(models.MetricRow{
		Name: "kills_macro", Title: "Kills", Expr: "WITH {{KILLS_CTE}} SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM k WHERE match_id = :match_id",
		Format: "int", Origin: "user",
	})
	if err != nil {
		t.Fatalf("SaveMetric(macro): %v", err)
	}
	out, err = svc.BuildPluginBundle("Macro Plugin", "", []int64{macro.ID}, nil, nil, nil)
	if err != nil {
		t.Fatalf("BuildPluginBundle(macro metric): %v", err)
	}
	installComposed(t, out)
	if got, err := st.GetMetricByName("kills_macro"); err != nil || strings.Contains(got.RunExpr, "{{") || got.RunExpr == "" {
		t.Errorf("installed kills_macro run form = %q, %v; want the expanded statement", got.RunExpr, err)
	}

	// (c) A metric reading a metric the bundle carries bundles and installs; reading an unbundled
	// user metric is refused, and the message names the fix.
	base, err := msvc.SaveMetric(models.MetricRow{
		Name: "chain_base", Title: "Chain base", Format: "int", Origin: "user",
		Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id",
	})
	if err != nil {
		t.Fatalf("SaveMetric(chain_base): %v", err)
	}
	top, err := msvc.SaveMetric(models.MetricRow{
		Name: "chain_top", Title: "Chain top", Format: "int", Origin: "user",
		Expr: "SELECT subject_key, dim, value + 1 AS value FROM metric('chain_base') WHERE :match_id > 0",
	})
	if err != nil {
		t.Fatalf("SaveMetric(chain_top): %v", err)
	}
	_, err = svc.BuildPluginBundle("Chain", "", []int64{top.ID}, nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), `reads metric "chain_base"`) ||
		!strings.Contains(err.Error(), "include that metric in the plugin") {
		t.Fatalf("BuildPluginBundle(top without base) = %v, want the include-that-metric message", err)
	}
	out, err = svc.BuildPluginBundle("Chain", "", []int64{top.ID, base.ID}, nil, nil, nil)
	if err != nil {
		t.Fatalf("BuildPluginBundle(top with base): %v", err)
	}
	installComposed(t, out)
	if n, err := pluginMetricCount(st, "chain"); err != nil || n != 2 {
		t.Fatalf("installed chain rows = %d, %v, want 2", n, err)
	}
	deps, err := st.MetricDependents("chain_base")
	if err != nil {
		t.Fatalf("MetricDependents: %v", err)
	}
	var reads bool
	for _, d := range deps {
		reads = reads || d.Name == "chain_top"
	}
	if !reads {
		t.Errorf("chain_top is not a dependent of chain_base after install (deps = %+v)", deps)
	}
}

// moveRulesFP is the rules-save seam a refusal test needs: it saves the
// analysis rules with one value changed, publishing the fingerprints that
// value implies — exactly the move that leaves every stamped match behind.
func moveRulesFP(t *testing.T, st *store.Store) {
	t.Helper()
	in, err := st.GetAnalysisInput()
	if err != nil {
		t.Fatalf("GetAnalysisInput: %v", err)
	}
	moved := in.Config
	moved.TradeWindowS = in.Config.TradeWindowS + 1
	if _, _, err := setConfigFP(st, moved, in.Loadouts); err != nil {
		t.Fatalf("SetConfig(moved rules): %v", err)
	}
}

// TestReportRefusesWhileBehind pins the refusal at the render funnel's
// entry: while the target match's stamps are not current for the published
// rules, the stored render AND the draft preview answer the one out-of-date
// copy (they can never disagree — the funnel's invariant), a target the
// library does not know still reports its own missing-target error, and
// both render again once the match is re-analyzed under the new rules.
func TestReportRefusesWhileBehind(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedPlatformMatch(t, st)
	svc := &PlatformService{st: st}
	if err := stampMatchLive(st, id); err != nil {
		t.Fatalf("stampMatchLive: %v", err)
	}

	if _, err := svc.RenderReport("match.md", id, "", ""); err != nil {
		t.Fatalf("RenderReport(current): %v", err)
	}
	if _, err := svc.RenderReportDraft("match", "draft map={{.Match.Map}}", id, "", ""); err != nil {
		t.Fatalf("RenderReportDraft(current): %v", err)
	}

	// The rules move: the match's stamps are no longer current.
	moveRulesFP(t, st)
	if _, err := svc.RenderReport("match.md", id, "", ""); err == nil || err.Error() != errReportOutOfDate.Error() {
		t.Fatalf("RenderReport(behind) = %v, want the refusal copy %q", err, errReportOutOfDate.Error())
	}
	if _, err := svc.RenderReportDraft("match", "draft", id, "", ""); err == nil || err.Error() != errReportOutOfDate.Error() {
		t.Fatalf("RenderReportDraft(behind) = %v, want the refusal copy %q", err, errReportOutOfDate.Error())
	}
	// An unknown target is still the missing-target error: the refusal is
	// about staleness, never about a match the library does not hold.
	if _, err := svc.RenderReportDraft("match", "draft", 999999, "", ""); err == nil || err.Error() == errReportOutOfDate.Error() {
		t.Fatalf("RenderReportDraft(unknown match) = %v, want a missing-target error", err)
	}

	// The recompute lands (the match is stamped under the new rules): both
	// funnels render again.
	if err := stampMatchLive(st, id); err != nil {
		t.Fatalf("stampMatchLive(after rules move): %v", err)
	}
	if _, err := svc.RenderReport("match.md", id, "", ""); err != nil {
		t.Fatalf("RenderReport(after recompute): %v", err)
	}
	if _, err := svc.RenderReportDraft("match", "draft", id, "", ""); err != nil {
		t.Fatalf("RenderReportDraft(after recompute): %v", err)
	}
}

// TestReportRefusesOnFailedMatch is the failed sibling of
// TestReportRefusesWhileBehind (owner ruling, 2026-12-14): a match whose
// analysis FAILED is never "behind" (behindCond's ready arm), so without a
// second arm at the same funnel entry its stored render and its draft
// preview would read the rows its last successful analysis left behind —
// the same rows the in-app cells report as failed. Both funnels refuse
// with the failed copy (they can never disagree), a target the library does
// not know still reports its own missing-target error, and a reprocess that
// returns the match to ready renders again.
// DATA-BOUNDARY-EXCEPTION-1 — non-current analysis is refused or worded failed+reason, never rendered stale; declared in PRODUCT.md Constitution·Freshness.
func TestReportRefusesOnFailedMatch(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	id := seedPlatformMatch(t, st)
	svc := &PlatformService{st: st}
	if err := stampMatchLive(st, id); err != nil {
		t.Fatalf("stampMatchLive: %v", err)
	}

	if _, err := svc.RenderReport("match.md", id, "", ""); err != nil {
		t.Fatalf("RenderReport(ready): %v", err)
	}
	if _, err := svc.RenderReportDraft("match", "draft map={{.Match.Map}}", id, "", ""); err != nil {
		t.Fatalf("RenderReportDraft(ready): %v", err)
	}

	// The analysis fails: the match leaves the ready pool for the terminal
	// failed state (a failed pass deletes no stored row, so the render would
	// otherwise read them — and the match is not "behind", so the out-of-date
	// refusal never fires for it).
	if err := st.SetMatchStatus(id, models.StatusFailed, "analysis blew up"); err != nil {
		t.Fatalf("SetMatchStatus(failed): %v", err)
	}
	if _, err := svc.RenderReport("match.md", id, "", ""); err == nil || err.Error() != errReportAnalysisFailed.Error() {
		t.Fatalf("RenderReport(failed) = %v, want the refusal copy %q", err, errReportAnalysisFailed.Error())
	}
	if _, err := svc.RenderReportDraft("match", "draft", id, "", ""); err == nil || err.Error() != errReportAnalysisFailed.Error() {
		t.Fatalf("RenderReportDraft(failed) = %v, want the refusal copy %q", err, errReportAnalysisFailed.Error())
	}
	// An unknown target is still the missing-target error: the refusal is
	// about this match's failure, never about a match the library does not
	// hold.
	if _, err := svc.RenderReportDraft("match", "draft", 999999, "", ""); err == nil || err.Error() == errReportAnalysisFailed.Error() {
		t.Fatalf("RenderReportDraft(unknown match) = %v, want a missing-target error", err)
	}

	// The reprocess succeeds (the match is ready again): both funnels render.
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready): %v", err)
	}
	if _, err := svc.RenderReport("match.md", id, "", ""); err != nil {
		t.Fatalf("RenderReport(after reprocess): %v", err)
	}
	if _, err := svc.RenderReportDraft("match", "draft", id, "", ""); err != nil {
		t.Fatalf("RenderReportDraft(after reprocess): %v", err)
	}
}

// TestReportRendersPoolsWithFailedMatch pins the pool side of the same
// ruling: a profile or map report aggregates many matches, so ONE failed
// member must NOT refuse it — the pools keep rendering the rest, where a
// BEHIND member refuses the whole pool (owner ruling 12,
// TestReportRefusalCoversProfilePool, re-pinned here as the contrast). The
// failed member's analysis numbers never leak either: the profile's
// per-match cells read FRESH stored rows only, so once its stamps stop
// being current its last analysis's K/D drops to the honest dash — the same
// match the in-app cells report as failed. The map report pools over ready
// matches only, so the failed member is outside its pool entirely.
func TestReportRendersPoolsWithFailedMatch(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	healthy := seedPlatformMatchAs(t, st, "/demos/pool-healthy.dem", "sha-pool-healthy", "de_inferno")
	doomed := seedPlatformMatchAs(t, st, "/demos/pool-doomed.dem", "sha-pool-doomed", "de_inferno")
	svc := &PlatformService{st: st}
	if err := stampMatchLive(st, healthy); err != nil {
		t.Fatalf("stampMatchLive(healthy): %v", err)
	}
	if err := stampMatchLive(st, doomed); err != nil {
		t.Fatalf("stampMatchLive(doomed): %v", err)
	}
	// Both matches hold a FRESH match_kd row (what a successful analysis
	// leaves), so the profile history shows each one's number.
	kd, err := st.GetMetricByName("match_kd")
	if err != nil {
		t.Fatalf("GetMetricByName(match_kd): %v", err)
	}
	seedK := func(matchID int64, v float64) {
		t.Helper()
		if err := st.ReplaceRawMetricValues(kd.ID, kd.Version, store.RawScope{MatchID: matchID},
			[]store.RawMetricRow{{SubjectKey: "1", Value: &v}}); err != nil {
			t.Fatalf("ReplaceRawMetricValues(match %d): %v", matchID, err)
		}
	}
	seedK(healthy, 2.5)
	seedK(doomed, 9.9)
	profile := func() string {
		t.Helper()
		out, err := svc.RenderReport("profile.md", 0, "1", "")
		if err != nil {
			t.Fatalf("RenderReport(profile): %v", err)
		}
		return out
	}
	if out := profile(); !strings.Contains(out, "2.50") || !strings.Contains(out, "9.90") {
		t.Fatalf("profile before the failure lost a seeded history cell:\n%s", out)
	}

	// The doomed match's stamps stop being current while it is still READY:
	// it is behind, and the pool refuses — the existing rule, unchanged.
	if err := stampMatchStale(st, doomed); err != nil {
		t.Fatalf("stampMatchStale(doomed): %v", err)
	}
	if _, err := svc.RenderReport("profile.md", 0, "1", ""); err == nil || err.Error() != errReportOutOfDate.Error() {
		t.Fatalf("RenderReport(profile, behind pool) = %v, want the out-of-date copy", err)
	}
	if _, err := svc.RenderReport("map.md", 0, "", "de_inferno"); err == nil || err.Error() != errReportOutOfDate.Error() {
		t.Fatalf("RenderReport(map, behind pool) = %v, want the out-of-date copy", err)
	}

	// The doomed match's reprocess FAILS: it leaves the ready pool, so the
	// behind arm skips it and the pools render the rest — no refusal — while
	// its own stale K/D drops to the dash (fresh rows only).
	if err := st.SetMatchStatus(doomed, models.StatusFailed, "reprocess blew up"); err != nil {
		t.Fatalf("SetMatchStatus(failed): %v", err)
	}
	out := profile()
	if strings.Contains(out, "9.90") {
		t.Errorf("the failed match's last analysis's K/D leaked into the profile report:\n%s", out)
	}
	if !strings.Contains(out, "2.50") {
		t.Errorf("the healthy match's history cell is gone from the profile report:\n%s", out)
	}
	if _, err := svc.RenderReport("map.md", 0, "", "de_inferno"); err != nil {
		t.Errorf("RenderReport(map, one failed member) = %v, want the pool to render the rest", err)
	}
	// The single-match scope still refuses the same failed match — the pools
	// are the ONLY exemption (the ruling's scope).
	if _, err := svc.RenderReportDraft("match", "draft", doomed, "", ""); err == nil || err.Error() != errReportAnalysisFailed.Error() {
		t.Errorf("RenderReportDraft(match, failed target) = %v, want the failed-match refusal copy", err)
	}
}

// TestReportRefusalCoversProfilePool pins the profile scope's pool rule
// (owner ruling 12): ONE behind ready match in the player's history refuses
// the whole profile report, a player in no behind match is not refused, and
// analyzing the outstanding match clears it.
func TestReportRefusalCoversProfilePool(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	first := seedPlatformMatchAs(t, st, "/demos/profile-a.dem", "sha-profile-a", "De_Inferno")
	second := seedPlatformMatchAs(t, st, "/demos/profile-b.dem", "sha-profile-b", "De_Inferno")
	svc := &PlatformService{st: st}
	// The player appears in both fixture matches; only the first was ever
	// analyzed, so the pool holds a behind ready match.
	if err := stampMatchLive(st, first); err != nil {
		t.Fatalf("stampMatchLive(first): %v", err)
	}
	if _, err := svc.RenderReportDraft("profile", "profile report", first, "1", ""); err == nil || err.Error() != errReportOutOfDate.Error() {
		t.Fatalf("RenderReportDraft(profile, behind pool) = %v, want the refusal copy", err)
	}
	// A player the behind match does not contain shares no pool with it and
	// renders (the seeded fixture roster is 1-4, so use a stranger id).
	if _, err := svc.RenderReportDraft("profile", "profile report", first, "76561198000000000", ""); err != nil {
		t.Fatalf("RenderReportDraft(profile, uninvolved player): %v", err)
	}
	// The outstanding match is analyzed: the pool is current and the report
	// renders.
	if err := stampMatchLive(st, second); err != nil {
		t.Fatalf("stampMatchLive(second): %v", err)
	}
	if out, err := svc.RenderReportDraft("profile", "profile report", first, "1", ""); err != nil || out != "profile report" {
		t.Fatalf("RenderReportDraft(profile, current pool) = %q, %v", out, err)
	}
}

// TestReportRefusalCoversMapPool pins the map scope's pool rule the same
// way: one behind ready match ON the named official map refuses that map's
// report, another map's pool is judged on its own members, and analyzing
// the outstanding match clears it.
func TestReportRefusalCoversMapPool(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	first := seedPlatformMatchAs(t, st, "/demos/map-a.dem", "sha-map-a", "de_inferno")
	second := seedPlatformMatchAs(t, st, "/demos/map-b.dem", "sha-map-b", "de_inferno")
	other := seedPlatformMatchAs(t, st, "/demos/map-c.dem", "sha-map-c", "de_dust2")
	svc := &PlatformService{st: st}
	if err := stampMatchLive(st, first); err != nil {
		t.Fatalf("stampMatchLive(first): %v", err)
	}
	if err := stampMatchLive(st, other); err != nil {
		t.Fatalf("stampMatchLive(other): %v", err)
	}
	// de_inferno holds one analyzed and one never-analyzed match → refused.
	if _, err := svc.RenderReportDraft("map", "map report", 0, "", "de_inferno"); err == nil || err.Error() != errReportOutOfDate.Error() {
		t.Fatalf("RenderReportDraft(map, behind pool) = %v, want the refusal copy", err)
	}
	// de_dust2's only match is current → renders.
	if out, err := svc.RenderReportDraft("map", "map report", 0, "", "de_dust2"); err != nil || out != "map report" {
		t.Fatalf("RenderReportDraft(map, current pool) = %q, %v", out, err)
	}
	// The outstanding de_inferno match is analyzed: the pool is current.
	if err := stampMatchLive(st, second); err != nil {
		t.Fatalf("stampMatchLive(second): %v", err)
	}
	if out, err := svc.RenderReportDraft("map", "map report", 0, "", "de_inferno"); err != nil || out != "map report" {
		t.Fatalf("RenderReportDraft(map, current pool) = %q, %v", out, err)
	}
}
