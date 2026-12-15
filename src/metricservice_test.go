package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestSaveMetricScope pins W2's SaveMetric contract: scope is a REAL
// field — validated ∈ {match, profile} with a friendly service error
// (the Format pattern), written through (the W1 forced scope 'match' is
// retired) — and every compile path enforces the player anchor, so a
// round-grain definition never lands. PreviewMetric and ValidateExpr
// carry the W2 signatures (the groupBy argument is gone with the wave).
func TestSaveMetricScopeFromBinds(t *testing.T) {
	// File-backed: PreviewMetric runs on the read-only session, which
	// requires a file-backed database.
	st, err := store.Open(filepath.Join(t.TempDir(), "metricservice.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MetricsService{st: st}

	// Scope is derived from the binds (ruling 51): a :steam_id statement
	// reads profile on create and keeps it on update.
	saved, err := svc.SaveMetric(models.MetricRow{
		Name: "w2_rate", Title: "W2 rate", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE :steam_id <> ''",
		Format: "int", Origin: "user",
	})
	if err != nil {
		t.Fatalf("SaveMetric(create): %v", err)
	}
	if saved.Scope != "profile" {
		t.Errorf("saved scope = %q, want profile (derived from :steam_id)", saved.Scope)
	}
	if saved.Version != 1 {
		t.Errorf("saved version = %d, want 1 (INSERT default — a create never bumps; W3 bumps semantic EDITS only)", saved.Version)
	}
	if saved.Origin != "user" || saved.Doc == "" {
		t.Errorf("saved row = %+v, want origin user + formula doc", saved)
	}

	// Update keeps the scope it was given.
	saved.Title = "W2 rate renamed"
	updated, err := svc.SaveMetric(saved)
	if err != nil {
		t.Fatalf("SaveMetric(update): %v", err)
	}
	if updated.Title != "W2 rate renamed" || updated.Scope != "profile" {
		t.Errorf("updated = %+v, want renamed title + scope profile", updated)
	}

	// ValidateExpr takes the statement alone — the anchor reports on the
	// live check too, identically to a save.
	ok, ee, err := svc.ValidateExpr("SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id")
	if err != nil || !ok || ee.Message != "" {
		t.Errorf("ValidateExpr = (%v, %+v, %v), want ok", ok, ee, err)
	}
}

// TestValidateExprAndPreviewRunTheSaveGate pins the "one gate" claim on the
// REFUSAL half (TestSaveMetricScopeFromBinds pins the accept half):
// ValidateExpr reports a statement reading a non-allowlisted table with the
// save gate's OWN message and position — not a paraphrase — and
// PreviewMetric runs that same gate first, returning the gate's refusal for
// the same bad input and the save-first error for a good statement that has
// nothing saved behind it.
func TestValidateExprAndPreviewRunTheSaveGate(t *testing.T) {
	// File-backed: PreviewMetric runs on the read-only session, which
	// requires a file-backed database.
	st, err := store.Open(filepath.Join(t.TempDir(), "gate-refusal.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MetricsService{st: st}

	const bad = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM jobs"
	const good = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE :steam_id <> ''"

	// The gate's own verdict, read directly: the service must return THIS
	// refusal, so the assertion compares against the gate rather than a
	// second copy of its wording.
	_, perr, gerr := metrics.CheckRawSave(st, bad)
	if gerr != nil || perr == nil {
		t.Fatalf("CheckRawSave(bad) = (%v, %v); want a positioned refusal", gerr, perr)
	}

	ok, ee, err := svc.ValidateExpr(bad)
	if err != nil {
		t.Fatalf("ValidateExpr(bad): %v", err)
	}
	if ok {
		t.Errorf("ValidateExpr accepted a statement reading a non-allowlisted table: %s", bad)
	}
	if ee.Message != perr.Message || ee.Pos != perr.Pos {
		t.Errorf("ValidateExpr refusal = %+v, want the gate's own %+v", ee, *perr)
	}

	// PreviewMetric runs the same gate first: the identical input reports
	// the gate's refusal, wrapped in the service's error text.
	if _, err := svc.PreviewMetric(0, bad, 10); err == nil || err.Error() != "invalid metric expression: "+perr.Message {
		t.Errorf("PreviewMetric(bad) = %v, want %q", err, "invalid metric expression: "+perr.Message)
	}

	// A good statement with nothing saved behind it: the save-first error,
	// exact text.
	if _, err := svc.PreviewMetric(0, good, 10); err == nil ||
		err.Error() != "previewing raw SQL isn't available yet; save the metric and its values appear once it has run" {
		t.Errorf("PreviewMetric(good, unsaved) = %v, want the save-first error", err)
	}
}

// TestSaveMetricStoresBothMacroAndExpandedForms pins the save path's
// two-form contract (saveMetric: "Both forms are stored: Expr (the macro
// form the editor shows) and RunExpr (the expanded statement that runs)"):
// a user statement carrying a documented macro saves with Expr still
// holding the macro text and RunExpr fully expanded — the row read back
// from the store carries both, and no {{…}} survives into the form every
// read and dependency uses.
func TestSaveMetricStoresBothMacroAndExpandedForms(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "macro-expansion.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MetricsService{st: st}

	const macroExpr = "SELECT ps.steam_id AS subject_key, '' AS dim, COUNT(*) AS value" +
		" FROM player_stats ps WHERE ps.steam_id = :steam_id AND {{HUMAN:ps.steam_id}}"
	saved, err := svc.SaveMetric(models.MetricRow{
		Name: "macro_roundtrip", Title: "Macro roundtrip", Expr: macroExpr, Format: "int", Origin: "user",
	})
	if err != nil {
		t.Fatalf("SaveMetric: %v", err)
	}
	if !strings.Contains(saved.Expr, "{{HUMAN:") {
		t.Errorf("saved.Expr = %q, want the macro form the editor shows", saved.Expr)
	}
	if strings.Contains(saved.RunExpr, "{{") {
		t.Errorf("saved.RunExpr still carries a macro: %q", saved.RunExpr)
	}
	// The expansion is the humans-only guard the HUMAN macro writes, so the
	// run form must hold real SQL — not merely a macro-free copy.
	if !strings.Contains(saved.RunExpr, "is_bot_key") {
		t.Errorf("saved.RunExpr = %q, want the HUMAN macro's expansion", saved.RunExpr)
	}

	// Read the row back: both forms are what the store persisted.
	row, err := st.GetMetric(saved.ID)
	if err != nil {
		t.Fatalf("GetMetric: %v", err)
	}
	if row.Expr != macroExpr {
		t.Errorf("stored Expr = %q, want the macro form %q", row.Expr, macroExpr)
	}
	if strings.Contains(row.RunExpr, "{{") || !strings.Contains(row.RunExpr, "is_bot_key") {
		t.Errorf("stored RunExpr = %q, want the expanded statement", row.RunExpr)
	}
}

// TestSaveMetricFormatEnum pins the Format contract (the Format pattern
// TestSaveMetricScope cites): every tag the Builder select offers —
// including float2 (Q6, the K/D seeds' two-decimal tag) — round-trips
// through SaveMetric, and an unknown tag is the friendly pre-write
// rejection listing the valid set.
func TestSaveMetricFormatEnum(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "format-enum.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MetricsService{st: st}

	for _, format := range []string{"", "int", "float1", "float2", "percent", "currency", "identity"} {
		saved, err := svc.SaveMetric(models.MetricRow{
			Name: "fmt_" + orName(format), Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id",
			Format: format, Origin: "user",
		})
		if err != nil {
			t.Errorf("SaveMetric(format=%q): %v (every enum tag must save)", format, err)
			continue
		}
		if saved.Format != format {
			t.Errorf("format %q round-tripped as %q", format, saved.Format)
		}
	}
	if _, err := svc.SaveMetric(models.MetricRow{
		Name: "fmt_bad", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id", Format: "float3",
	}); err == nil || !strings.Contains(err.Error(), "unknown format") ||
		!strings.Contains(err.Error(), "float2") {
		t.Errorf("float3 err = %v, want the friendly unknown-format copy naming float2", err)
	}
}

// orName makes a stable metric name for an enum tag ("" → auto).
func orName(format string) string {
	if format == "" {
		return "auto"
	}
	return format
}

// TestSaveMetricShortNameCap pins the THIRTY-character short-name cap
// (N3, raised from six so every seeded built-in label fits — the longest
// is 27, schema.sql): it counts RUNES, never bytes (a short label is a
// width-constrained header — thirty 'σ' are thirty characters, not
// sixty), an empty one stays legal (the display fallback covers it), and
// an over-limit value is REJECTED with a friendly service error rather
// than silently truncated. The cap applies to all input, built-in or not.
func TestSaveMetricShortNameCap(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "short-name.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MetricsService{st: st}

	// The name is a fixed, rule-conforming one: the short label is the field under test.
	base := func(short string) models.MetricRow {
		return models.MetricRow{
			Name: "cap_short",
			Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id", Format: "int",
			Origin: "user", ShortName: short,
		}
	}

	// Empty (the fallback case), a short label, and exactly thirty
	// characters round-trip.
	for _, short := range []string{"", "Trade%", strings.Repeat("a", 30)} {
		m := base(short)
		m.Name = fmt.Sprintf("cap_short_%d", len(short))
		saved, err := svc.SaveMetric(m)
		if err != nil {
			t.Errorf("SaveMetric(short=%q): %v (empty and thirty characters must save)", short, err)
			continue
		}
		if saved.ShortName != short {
			t.Errorf("short name %q round-tripped as %q", short, saved.ShortName)
		}
	}

	// Rune count, not byte count: thirty multibyte characters pass (60
	// bytes), thirty-one fail — a byte cap would answer the opposite way.
	multi := base(strings.Repeat("σ", 30))
	multi.Name = "cap_thirty_multibyte"
	if _, err := svc.SaveMetric(multi); err != nil {
		t.Errorf("thirty multibyte characters rejected: %v (the cap counts runes)", err)
	}
	over := base(strings.Repeat("σ", 31))
	over.Name = "cap_thirtyone_multibyte"
	_, err = svc.SaveMetric(over)
	if err == nil {
		t.Fatal("thirty-one characters saved — the cap must reject")
	}
	if !strings.Contains(err.Error(), "short name") || !strings.Contains(err.Error(), "30") {
		t.Errorf("over-limit err = %v, want the friendly short-name copy naming the cap", err)
	}
	if strings.Contains(err.Error(), "metricservice") {
		t.Errorf("over-limit err = %v, must carry no package prefix (user-facing copy)", err)
	}
}

// TestSaveMetricDirection pins the Builder's Direction field on the save path:
// the three catalog words are the whole vocabulary (anything else is refused
// with friendly copy), an EMPTY direction keeps the stored side on an edit and
// lands neutral on a create — so a payload that never carried the field can
// never wipe a stored 'lower'. Direction is CATALOG metadata: the save gate
// never sees it, so changing it is a display-only edit (no version bump, so no
// value goes behind) and it moves no touched table.
func TestSaveMetricDirection(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "metric-direction.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MetricsService{st: st}

	const expr = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"
	saved, err := svc.SaveMetric(models.MetricRow{
		Name: "dir_rate", Title: "Dir rate", Expr: expr, Format: "int", Doc: "d",
		Origin: "user", Direction: "lower",
	})
	if err != nil {
		t.Fatalf("SaveMetric(create): %v", err)
	}
	if saved.Direction != "lower" {
		t.Fatalf("created direction = %q, want lower", saved.Direction)
	}

	// An edit with no direction keeps the stored side, and being a
	// display-only edit it bumps nothing.
	kept := saved
	kept.Direction = ""
	kept.Doc = "changed doc"
	updated, err := svc.SaveMetric(kept)
	if err != nil {
		t.Fatalf("SaveMetric(update): %v", err)
	}
	if updated.Direction != "lower" {
		t.Errorf("direction after an edit that sent none = %q, want the stored lower", updated.Direction)
	}
	if updated.Version != 1 {
		t.Errorf("version = %d, want 1 (a direction/doc edit is display-only — nothing goes behind)", updated.Version)
	}

	// An edit that carries the other side writes it.
	moved := updated
	moved.Direction = "higher"
	changed, err := svc.SaveMetric(moved)
	if err != nil {
		t.Fatalf("SaveMetric(direction change): %v", err)
	}
	if changed.Direction != "higher" {
		t.Errorf("direction = %q, want higher", changed.Direction)
	}

	// An unknown word is refused before anything is written, with copy a
	// user can read (no package prefix).
	bad := changed
	bad.Direction = "best"
	if _, err := svc.SaveMetric(bad); err == nil ||
		!strings.Contains(err.Error(), "direction") || !strings.Contains(err.Error(), "neutral, higher, lower") {
		t.Errorf("unknown-direction err = %v, want the friendly vocabulary copy", err)
	} else if strings.Contains(err.Error(), "metricservice") {
		t.Errorf("unknown-direction err = %q, must carry no package prefix (user-facing copy)", err)
	}
	after, err := svc.getMetric(changed.ID)
	if err != nil {
		t.Fatalf("getMetric: %v", err)
	}
	if after.Direction != "higher" {
		t.Errorf("stored direction = %q after the refused save, want higher (nothing written)", after.Direction)
	}

	// A BUILT-IN keeps the direction it ships with: the override write stores
	// only its expression (owner ruling 44 — name, title, format and
	// addressing stay shipped), so the stored side is forced back on whatever
	// the payload claims — the editor's Direction select is disabled for it.
	list, err := svc.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	var builtin models.MetricRow
	for _, m := range list {
		if m.Origin == "builtin" {
			builtin = m
			break
		}
	}
	if builtin.ID == 0 {
		t.Fatal("schema-seeded builtin missing from ListMetrics")
	}
	claimed := "higher"
	if builtin.Direction == "higher" {
		claimed = "lower"
	}
	forced := builtin
	forced.Direction = claimed
	savedB, err := svc.saveMetric(forced, &store.MetricOverrideWrite{Shipped: builtin.Expr})
	if err != nil {
		t.Fatalf("saveMetric(builtin override): %v", err)
	}
	if savedB.Direction != builtin.Direction {
		t.Errorf("builtin direction = %q after an edit claiming %q, want the shipped %q", savedB.Direction, claimed, builtin.Direction)
	}
}

// TestSaveMetricBuiltinGuards pins the service-level built-in
// immutability (owner wave): an EXISTING builtin row can be neither
// edited nor deleted through the API, judged by the STORED row's origin
// — a payload claiming origin "user" changes nothing — while the CREATE
// that merely COLLIDES with a builtin name keeps reporting the store's
// uniqueness error (the distinct path: the immutability copy there would
// mislabel a create as an edit). User rows stay fully writable, plugin
// rows keep their pre-existing behaviour (deletable; an edit attempt is
// the store's origin!=user rejection, never the builtin copy), and
// ReplacePluginMetrics — the loader's writer, internal/plugin/manager.go
// calls the STORE directly and never SaveMetric — bypasses these guards
// by construction.
func TestSaveMetricBuiltinGuards(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "builtin-guards.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MetricsService{st: st}

	list, err := svc.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	var builtin models.MetricRow
	for _, m := range list {
		if m.Origin == "builtin" {
			builtin = m
		}
	}
	if builtin.ID == 0 {
		t.Fatal("schema-seeded builtin missing from ListMetrics")
	}

	// (1) Edit rejected with the friendly service copy — even though the
	// payload claims origin "user" (the caller's origin is never the
	// judge), and even though this expression would NOT compile: the
	// guard sits BEFORE the compile (cheapest-first), which this pins.
	_, err = svc.SaveMetric(models.MetricRow{
		ID: builtin.ID, Name: builtin.Name, Title: "Hijacked", ShortName: "H",
		Expr: "not even an expression", Format: "int",
		Doc: "d", Origin: "user",
	})
	if err == nil || !strings.Contains(err.Error(), "built-in metrics can't be edited") {
		t.Errorf("builtin edit err = %v, want the friendly immutability copy", err)
	}
	after, err := svc.getMetric(builtin.ID)
	if err != nil {
		t.Fatalf("GetMetric: %v", err)
	}
	if after.Title != builtin.Title || after.Expr != builtin.Expr {
		t.Errorf("builtin row changed by the rejected edit: %+v", after)
	}

	// (2) Delete rejected with its own friendly copy.
	if err := svc.DeleteMetric(builtin.ID); err == nil ||
		!strings.Contains(err.Error(), "built-in metrics can't be deleted") {
		t.Errorf("builtin delete err = %v, want the friendly immutability copy", err)
	}
	// The unknown-id contract is untouched by the guard's up-front read:
	// still the store's ErrNotFound.
	if err := svc.DeleteMetric(999999); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("delete unknown id err = %v, want store.ErrNotFound", err)
	}

	// (3) The DISTINCT path: a NEW metric whose name collides with the
	// builtin still reports the uniqueness error — never the edit copy.
	_, err = svc.SaveMetric(models.MetricRow{
		Name: builtin.Name, Title: "Shadow", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id",
		Doc: "d", Origin: "user",
	})
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("builtin-name collision err = %v, want the uniqueness error", err)
	} else if strings.Contains(err.Error(), "built-in metrics can't") {
		t.Errorf("collision misreported as an edit: %v (a create must keep the uniqueness error)", err)
	}

	// (4) A user metric stays fully writable: create, edit, delete.
	user, err := svc.SaveMetric(models.MetricRow{
		Name: "my_rate", Title: "My rate", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id",
		Doc: "Formula: count()", Origin: "user",
	})
	if err != nil {
		t.Fatalf("SaveMetric(create user): %v", err)
	}
	user.Title = "My rate renamed"
	if edited, err := svc.SaveMetric(user); err != nil || edited.Title != "My rate renamed" {
		t.Errorf("user edit = (%+v, %v), want the rename to land", edited, err)
	}
	if err := svc.DeleteMetric(user.ID); err != nil {
		t.Errorf("user delete: %v", err)
	}

	// (5) Plugin rows: seeded by the loader (ReplacePluginMetrics talks
	// to the STORE directly — the guards above never gate it),
	// deletable through the API, and an edit attempt is NOT judged by the
	// builtin copy — the store's pre-existing origin!=user rejection
	// still owns that path (plugin rows are the loader's territory).
	if err := st.ReplacePluginMetrics("p1", []store.PluginMetricDef{
		{Name: "plug_x", Title: "Plugin X", Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"},
	}); err != nil {
		t.Fatalf("ReplacePluginMetrics: %v", err)
	}
	list, err = svc.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics(after plugin seed): %v", err)
	}
	var plugin models.MetricRow
	for _, m := range list {
		if m.Origin == "plugin" {
			plugin = m
		}
	}
	if plugin.ID == 0 {
		t.Fatal("plugin metric missing from ListMetrics")
	}
	plugin.Title = "Renamed through the API"
	if _, err := svc.SaveMetric(plugin); err == nil {
		t.Error("plugin edit through the API: want the store's rejection")
	} else {
		if strings.Contains(err.Error(), "built-in") {
			t.Errorf("plugin edit misjudged by the BUILTIN guard: %v", err)
		}
		if !strings.Contains(err.Error(), "cannot be modified") {
			t.Errorf("plugin edit err = %v, want the store's pre-existing origin rejection", err)
		}
	}
	if err := svc.DeleteMetric(plugin.ID); err != nil {
		t.Errorf("plugin delete: %v", err)
	}
}

// TestListMetricsPageArity pins the service passthrough: all EIGHT
// arguments reach the store in their positions — the five filter words
// (origin, scope, subject, format) included — since a dropped,
// defaulted or reordered arg would select a different window than the
// one asserted here. The filter vocabulary is the store's: each unknown
// word comes back as the store's own pre-SQL rejection (which is only
// reachable when the argument lands at all).
func TestListMetricsPageArity(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "list-page.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MetricsService{st: st}

	if _, err := svc.SaveMetric(models.MetricRow{
		Name: "per_round_rate", Title: "Per round rate", Expr: "SELECT '' AS subject_key, '' AS dim, 1.0*SUM(kills)/NULLIF(SUM(rounds_played), 0) AS value FROM player_stats WHERE match_id = :match_id",
		Format: "float1", Doc: "Formula: kills / rounds played",
		Origin: "user",
	}); err != nil {
		t.Fatalf("SaveMetric(match/rounds): %v", err)
	}
	if _, err := svc.SaveMetric(models.MetricRow{
		Name: "career_rate", Title: "Career rate", Expr: "SELECT '' AS subject_key, '' AS dim, AVG(adr) AS value FROM player_stats WHERE :steam_id <> ''",
		Format: "float1", Doc: "Formula: mean ADR", Origin: "user",
	}); err != nil {
		t.Fatalf("SaveMetric(profile): %v", err)
	}

	all, err := svc.ListMetrics()
	if err != nil {
		t.Fatalf("ListMetrics: %v", err)
	}
	if len(all) < 3 {
		t.Fatalf("catalog = %d rows, want the seeded builtins + 2 users", len(all))
	}

	// Every filter empty = the whole canonical list — the six filter
	// slots really are the filters (a stray value would narrow this).
	// The limit is explicit: the seed count now exceeds the store's
	// default window (the 2026-11-18 view-aggregate relocation re-pin,
	// ME8 audit — 109 rows > 100), so
	// limit 0's default window could no longer hold the whole list.
	page, err := svc.ListMetricsPage("", "", "", 0, len(all))
	if err != nil {
		t.Fatalf("ListMetricsPage(all empty): %v", err)
	}
	if len(page.Rows) != len(all) {
		t.Errorf("unfiltered window = %d rows, want the whole list (%d)", len(page.Rows), len(all))
	}
	for i, m := range page.Rows {
		if m.ID != all[i].ID {
			t.Fatalf("unfiltered window diverges from ListMetrics order at %d: %d vs %d", i, m.ID, all[i].ID)
		}
	}

	// Origin and format together select the user/plugin rows of that format:
	// the origin word and the format word land in their own slots (the
	// scope and subject slots are gone, ruling 51).
	page, err = svc.ListMetricsPage("", "user,plugin", "float1", 0, 0)
	if err != nil {
		t.Fatalf("ListMetricsPage(mine, float1): %v", err)
	}
	for _, m := range page.Rows {
		if m.Origin == "builtin" || m.Format != "float1" {
			t.Errorf("mine+float1 window carries %s (%s/%s), want only non-builtin float1 rows", m.Name, m.Origin, m.Format)
		}
	}

	// The format word answers in ITS position (arg 5): both seeded user
	// rows are float1, so float1 keeps every mine row while percent
	// narrows the same call to nothing — counts derived from the
	// catalog above, never pinned.
	var mineFloat1, minePercent int
	for _, m := range all {
		if m.Origin == "builtin" {
			continue
		}
		switch m.Format {
		case "float1":
			mineFloat1++
		case "percent":
			minePercent++
		}
	}
	if mineFloat1 == 0 {
		t.Fatalf("fixture has no float1 mine row — the format narrowing check would be vacuous")
	}
	f1, err := svc.ListMetricsPage("", "user,plugin", "float1", 0, 0)
	if err != nil {
		t.Fatalf("ListMetricsPage(mine, format=float1): %v", err)
	}
	if len(f1.Rows) != mineFloat1 {
		t.Errorf("mine+float1 = %d rows, want every float1 mine row (%d)", len(f1.Rows), mineFloat1)
	}
	pc, err := svc.ListMetricsPage("", "user,plugin", "percent", 0, 0)
	if err != nil {
		t.Fatalf("ListMetricsPage(mine, format=percent): %v", err)
	}
	if len(pc.Rows) != minePercent {
		t.Errorf("mine+percent = %d rows, want every percent mine row (%d)", len(pc.Rows), minePercent)
	}

	// The cursor (arg 6): the first row as afterID drops it and keeps
	// the rest, in order — the explicit limit again (the list outgrew
	// the store's default window with the partition addendum).
	cursored, err := svc.ListMetricsPage("", "", "", all[0].ID, len(all))
	if err != nil {
		t.Fatalf("ListMetricsPage(cursor): %v", err)
	}
	if len(cursored.Rows) != len(all)-1 || cursored.Rows[0].ID != all[1].ID {
		t.Errorf("cursor window = %d rows (first %d), want the %d rows after %d",
			len(cursored.Rows), cursored.Rows[0].ID, len(all)-1, all[0].ID)
	}

	// The limit (arg 8): 1 row + the has-next probe.
	limited, err := svc.ListMetricsPage("", "", "", 0, 1)
	if err != nil {
		t.Fatalf("ListMetricsPage(limit 1): %v", err)
	}
	if len(limited.Rows) != 1 || !limited.HasNext {
		t.Errorf("limit 1 → %d rows (HasNext=%v), want 1, true", len(limited.Rows), limited.HasNext)
	}

	// Each filter slot answers in ITS position: the store's pre-SQL
	// rejection names the argument that carried the bad word — an arg
	// dropped or shifted on the way down would surface as "" and pass.
	for _, tc := range []struct{ slot, word, want string }{
		{"origin", "everything", `unknown origin filter "everything"`},
		{"format", "huge", `unknown format filter "huge"`},
	} {
		var err error
		switch tc.slot {
		case "origin":
			_, err = svc.ListMetricsPage("", tc.word, "", 0, 100)
		case "format":
			_, err = svc.ListMetricsPage("", "", tc.word, 0, 100)
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s filter %q: err = %v, want the store's %s", tc.slot, tc.word, err, tc.want)
		}
	}
}

// TestSaveMetricNameRule pins that a save refuses a name the bundle would refuse: the one name
// rule (metrics.MetricNamePattern) is what a manifest checks too.
func TestSaveMetricNameRule(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "metricname.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MetricsService{st: st}
	expr := "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"
	for _, bad := range []string{"My Metric", "Caps_Name", "-leading", "has.dot", strings.Repeat("a", 65)} {
		if _, err := svc.SaveMetric(models.MetricRow{Name: bad, Title: "t", Expr: expr, Format: "int", Origin: "user"}); err == nil {
			t.Errorf("SaveMetric(%q) succeeded, want the name rule to refuse it", bad)
		}
	}
	if _, err := svc.SaveMetric(models.MetricRow{Name: "my_metric-2", Title: "t", Expr: expr, Format: "int", Origin: "user"}); err != nil {
		t.Errorf("SaveMetric(my_metric-2): %v", err)
	}
}
