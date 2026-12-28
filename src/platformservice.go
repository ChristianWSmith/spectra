package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/plugin"
	"github.com/ChristianWSmith/spectra/internal/report"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// PlatformService is M5 §2.3–2.5 + §2.7: data-explorer reads, spatial
// series (sidecar-derived), declarative plugins, and report rendering.
// Heavy outputs (report files, DB copy) download over HTTP routes under
// /api/export/… in main.go — this service returns small JSON/strings only.

// PluginManifest is the spectra-plugin.json contract (M5 §2.7 v1:
// declarative — metric expressions + report templates only, no scripts).
// Metrics are models.MetricRow with loader-assigned id/origin/pluginId
// (id stays 0 here — manifest rows are pre-persistence).
type PluginManifest struct {
	Components  []PluginComponent  `json:"components,omitempty"` // origin=plugin rows, from the bundle
	ID          string             `json:"id"`                   // slug, unique
	Name        string             `json:"name"`
	Version     string             `json:"version"`
	Author      string             `json:"author,omitempty"`
	Description string             `json:"description,omitempty"`
	Hash        string             `json:"hash,omitempty"`    // sha256 of bundle (share format)
	Metrics     []models.MetricRow `json:"metrics,omitempty"` // origin=plugin filled by loader
	ReportTpls  []ReportTemplate   `json:"reportTpls,omitempty"`
	Extra       map[string]string  `json:"extra,omitempty"`
}

// PluginComponent is one component a plugin supplies: its name and its Svelte source.
type PluginComponent struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

// PluginState is one installed plugin (registry row + manifest).
type PluginState struct {
	Manifest PluginManifest `json:"manifest"`
	Path     string         `json:"path"`
	Enabled  bool           `json:"enabled"`
	Error    string         `json:"error,omitempty"` // validation error if any
}

// ReportTemplate is a report definition (builtin or plugin).
type ReportTemplate struct {
	ID     string `json:"id"` // slug
	Title  string `json:"title"`
	Scope  string `json:"scope"`  // match|profile
	Origin string `json:"origin"` // builtin|plugin
	Body   string `json:"body"`   // template source (text/template)
	// Edited is set on a builtin whose body the user has edited in place
	// (owner ruling 44); restore to default brings the shipped body back.
	Edited bool `json:"edited"`
}

// PlatformService — see doc comment above.
type PlatformService struct {
	st  *store.Store
	app *application.App
	// zoneEmit is the spectra:zone-sets-changed emitter (see appEmit); main
	// wires it in like every other service dependency. nil (package tests)
	// = no announcement, the same handle-less rule ZoneService has.
	zoneEmit func(name string, payload any)
}

// --- Data explorer -----------------------------------------------------------

// --- Plugins -----------------------------------------------------------------

// pluginManager returns the XDG-rooted plugin manager (manifest/loader in
// internal/plugin; registry rows in the store).
func (s *PlatformService) pluginManager() *plugin.Manager {
	return plugin.NewManager(s.st, plugin.DefaultDir())
}

// ListPlugins scans the plugin directory + registry (invalid manifests listed
// with Error set, never silently dropped).
func (s *PlatformService) ListPlugins() ([]PluginState, error) {
	states, err := s.pluginManager().List()
	if err != nil {
		return nil, err
	}
	out := make([]PluginState, len(states))
	for i, st := range states {
		out[i] = PluginState{
			Manifest: manifestFromPlugin(st.Manifest),
			Path:     st.Path,
			Enabled:  st.Enabled,
			Error:    st.Error,
		}
	}
	return out, nil
}

// InstallPlugin validates + copies the single manifest JSON at
// sourcePath (a folder source is refused — see plugin.Manager.Install).
// Rejects: unknown capability keys, missing id/name/version, hash
// mismatch when provided (M5 §7.5 trust model).
// Metric expressions get a structural check here; the metrics engine
// validates them fully on preview/use.
//
// Metric rows changed by a plugin op mark their dependents behind inside the
// store's own transaction (ReplacePluginMetrics, DeletePluginMetrics), so a
// later read recomputes or fails them; nothing is computed here.
func (s *PlatformService) InstallPlugin(sourcePath string) (PluginState, error) {
	st, err := s.pluginManager().Install(sourcePath)
	if err != nil {
		return PluginState{}, err
	}
	// A bundle may carry zone sets (store.ReplacePluginZoneSets, committed inside
	// Install): announce the change now that the write is back, so the frontend
	// drops its active-zone caches (see eventZoneSetsChanged).
	announceZoneSetsChanged(s.zoneEmit)
	return PluginState{
		Manifest: manifestFromPlugin(st.Manifest),
		Path:     st.Path,
		Enabled:  st.Enabled,
		Error:    st.Error,
	}, nil
}

// ChoosePluginFile opens the native MANIFEST-FILE picker — THE plugin
// source picker (w27: install takes a manifest FILE, never a folder) —
// and returns the chosen path; "" means cancel or dialog failure.
func (s *PlatformService) ChoosePluginFile() string {
	path, err := chooseFile(s.app, "Choose a plugin manifest file")
	if err != nil || path == "" {
		return ""
	}
	return path
}

// SetPluginEnabled toggles a plugin (metrics/templates appear/disappear on
// the next list — no restart, acceptance walkthrough 6). SetEnabled re-inserts
// or deletes the metric rows; the store marks their dependents behind.
func (s *PlatformService) SetPluginEnabled(id string, enabled bool) (PluginState, error) {
	st, err := s.pluginManager().SetEnabled(id, enabled)
	if err != nil {
		return PluginState{}, err
	}
	// Enabling writes the plugin's zone sets, disabling deletes them (both committed
	// inside SetEnabled): announce the change post-commit, like InstallPlugin.
	announceZoneSetsChanged(s.zoneEmit)
	return PluginState{
		Manifest: manifestFromPlugin(st.Manifest),
		Path:     st.Path,
		Enabled:  st.Enabled,
		Error:    st.Error,
	}, nil
}

// RemovePlugin deletes an installed plugin (metrics rows, registry row and
// bundle directory). The metric-row delete runs first inside the manager and
// marks the metric's dependents behind in the store.
func (s *PlatformService) RemovePlugin(id string) error {
	err := s.pluginManager().Remove(id)
	if err != nil {
		return err
	}
	// Remove deletes the plugin's zone sets (committed inside Remove): announce
	// the change post-commit, like InstallPlugin.
	announceZoneSetsChanged(s.zoneEmit)
	return nil
}

// manifestFromPlugin converts the loader's manifest to the service type.
func manifestFromPlugin(m plugin.Manifest) PluginManifest {
	out := PluginManifest{
		ID: m.ID, Name: m.Name, Version: m.Version, Author: m.Author,
		Description: m.Description, Hash: m.Hash, Extra: m.Extra,
	}
	for _, c := range m.Components {
		out.Components = append(out.Components, PluginComponent{Name: c.Name, Source: c.Source})
	}
	for _, d := range m.Metrics {
		out.Metrics = append(out.Metrics, models.MetricRow{
			Name: d.Name, Title: d.Title, Expr: d.Expr,
			Format: d.Format, Doc: d.Doc, Origin: "plugin", PluginID: m.ID,
		})
	}
	for _, r := range m.ReportTpls {
		out.ReportTpls = append(out.ReportTpls, reportTplFromPlugin(r))
	}
	return out
}

// reportTplFromPlugin converts one plugin template to the service type.
// Attribution rides Origin ("plugin") — the ONE field every template
// list and chip reads (platformservice.go ListReportTemplates), never a
// prefix on the id: ids are plain slugs the manifest owns.
func reportTplFromPlugin(r plugin.ReportTemplate) ReportTemplate {
	return ReportTemplate{
		ID: r.ID, Title: r.Title, Scope: r.Scope,
		Origin: "plugin", Body: r.Body,
	}
}

// --- Reports -----------------------------------------------------------------

// ReportFields lists the fields a template of the scope can reference, for the
// Report builder's completions.
func (s *PlatformService) ReportFields(scope string) []report.TemplateField {
	return report.TemplateFields(scope)
}

// ListReportTemplates returns builtin + stored user + enabled-plugin
// templates, in the store's canonical origin rank (builtin → user →
// plugin — store.metricOrder's order, so every origin-partitioned list in
// the app reads the same way). Attribution rides each row's Origin field;
// ids are plain slugs the manifest (builtins, plugins) or the mint
// (user rows) owns.
func (s *PlatformService) ListReportTemplates() ([]ReportTemplate, error) {
	out := []ReportTemplate{}
	builtins, edits, err := builtinReportsWithEdits(s.st)
	if err != nil {
		return out, err
	}
	for _, t := range builtins {
		_, edited := edits[t.ID]
		out = append(out, ReportTemplate{
			ID: t.ID, Title: t.Title, Scope: t.Scope,
			Origin: t.Origin, Body: t.Body, Edited: edited,
		})
	}
	rows, err := s.st.ListReportTemplates()
	if err != nil {
		return out, fmt.Errorf("couldn't load the report templates: %w", err)
	}
	for _, r := range rows {
		out = append(out, reportTemplateFromRow(r))
	}
	states, err := s.pluginManager().List()
	if err != nil {
		return out, fmt.Errorf("couldn't load the report templates: %w", err)
	}
	for _, st := range states {
		if !st.Enabled || st.Error != "" {
			continue
		}
		for _, r := range st.Manifest.ReportTpls {
			out = append(out, reportTplFromPlugin(r))
		}
	}
	return out, nil
}

// reportTemplateFromRow maps a stored row to the service DTO (the
// frontend contract — the store row itself never leaves this layer).
func reportTemplateFromRow(r store.ReportTemplateRow) ReportTemplate {
	return ReportTemplate{
		ID: r.ID, Title: r.Title, Scope: r.Scope,
		Origin: r.Origin, Body: r.Body,
	}
}

// RenderReport renders templateID for a target (matchID/steamID/mapName as
// applicable to scope) → document text (md or html).
func (s *PlatformService) RenderReport(templateID string, matchID int64, steamID string, mapName string) (string, error) {
	out, err := renderReportDoc(s.st, templateID, matchID, steamID, mapName)
	return out, err
}

// RenderReportDraft renders a DRAFT template body — the Reports Builder's
// Preview of unsaved edits — against a target. It runs the SAME render
// path a stored template takes (renderTemplateDoc below), so a preview
// can never disagree with what Save + RenderReport would produce. scope
// is validated here exactly like SaveReportTemplate (the frontend never
// decides what the renderer accepts) and NOTHING is stored: the body
// reaches the template engine and nowhere else.
func (s *PlatformService) RenderReportDraft(scope, body string, matchID int64, steamID string, mapName string) (string, error) {
	scope = strings.TrimSpace(scope)
	if err := validateReportScope(scope); err != nil {
		return "", err
	}
	if err := validateReportBody(body); err != nil {
		return "", err
	}
	return renderTemplateDoc(s.st, report.Template{ID: "draft", Title: "draft", Scope: scope, Body: body}, matchID, steamID, mapName)
}

// validateReportScope / validateReportBody are the closed vocabularies a
// report template is stored and rendered under —
// the SAME ones the plugin manifest validates its reportTpls against
// (internal/plugin/manifest.go), so a stored row can never hold a value
// the renderer's switch or a later bundle would reject. SaveReportTemplate
// runs all three, RenderReportDraft the scope and body it actually reads.
// Errors are plain user copy: they reach errText verbatim (no package
// prefix, no implementation nouns).
func validateReportScope(scope string) error {
	switch scope {
	case "match", "profile", "map":
		return nil
	}
	return fmt.Errorf("a report template's scope must be match, profile or map")
}

func validateReportBody(body string) error {
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("a report template needs a body")
	}
	return nil
}

// SaveReportTemplate persists ONE user template: an empty id CREATES a
// new row (minting the id from the title — see mintReportTemplateID), a
// non-empty id REPLACES the stored row carrying it. Built-in and plugin
// templates are read-only, so the frontend never addresses them here: a
// save aimed at one of theirs sends the FORK shape (an empty id) the
// metric editor uses for the same rule (Builder.svelte's `id: 0` payload
// — saving a read-only source stores a copy as your own).
//
// The row's origin is always "user" regardless of what the caller sent —
// the stored table holds one origin and the read path above composes
// attribution from the column, never from the request.
func (s *PlatformService) SaveReportTemplate(t ReportTemplate) (ReportTemplate, error) {
	scope := strings.TrimSpace(t.Scope)
	title := strings.TrimSpace(t.Title)
	if title == "" {
		return ReportTemplate{}, fmt.Errorf("a report template needs a title")
	}
	if err := validateReportScope(scope); err != nil {
		return ReportTemplate{}, err
	}
	if err := validateReportBody(t.Body); err != nil {
		return ReportTemplate{}, err
	}
	body := t.Body
	id := strings.TrimSpace(t.ID)
	if id == "" {
		taken, err := s.reportTemplateIDsInUse()
		if err != nil {
			return ReportTemplate{}, err
		}
		row, err := s.st.CreateReportTemplate(store.ReportTemplateRow{
			ID: mintReportTemplateID(title, taken), Title: title,
			Scope: scope, Body: body, Origin: "user",
		})
		if err != nil {
			return ReportTemplate{}, err
		}
		return reportTemplateFromRow(row), nil
	}
	// Replace path. The id must be slug-shaped (the same contract
	// plugin.ValidSlug applies to manifest ids, so a stored id stays
	// bundle-able) and must name a stored row: every other id either
	// fails the shape (a builtin's dotted id) or matches nothing (a
	// plugin's id has no row here), so a read-only source can never be
	// written through this path.
	if !plugin.ValidSlug(id) {
		return ReportTemplate{}, fmt.Errorf("a report template's id must be 2-40 characters of lowercase letters, digits and hyphens")
	}
	row, err := s.st.UpdateReportTemplate(store.ReportTemplateRow{
		ID: id, Title: title, Scope: scope, Body: body, Origin: "user",
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ReportTemplate{}, fmt.Errorf("no report template with that id")
		}
		return ReportTemplate{}, err
	}
	return reportTemplateFromRow(row), nil
}

// DeleteReportTemplate removes ONE stored user template. Only user rows
// exist in report_templates, so there is no builtin/plugin guard to
// mirror from DeleteMetric: an id that names no stored row (a builtin's,
// a plugin's, a typo) yields "no report template with that id" and
// touches nothing.
func (s *PlatformService) DeleteReportTemplate(id string) error {
	if err := s.st.DeleteReportTemplate(strings.TrimSpace(id)); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("no report template with that id")
		}
		return err
	}
	return nil
}

// reportTemplateIDsInUse is every template id already spoken for — the
// builtins, the enabled plugins' templates and the stored user rows — so
// a minted id can never shadow one of them (report.Find resolves the
// FIRST match in the builtin → user → plugin order, so a collision would
// silently hide a template from rendering). The map is built once per
// save; the mint only ever reads it.
func (s *PlatformService) reportTemplateIDsInUse() (func(string) bool, error) {
	taken := map[string]bool{}
	for _, t := range report.Builtins() {
		taken[t.ID] = true
	}
	rows, err := s.st.ListReportTemplates()
	if err != nil {
		return nil, fmt.Errorf("couldn't load the report templates: %w", err)
	}
	for _, r := range rows {
		taken[r.ID] = true
	}
	states, err := s.pluginManager().List()
	if err != nil {
		return nil, fmt.Errorf("couldn't load the report templates: %w", err)
	}
	for _, st := range states {
		if !st.Enabled || st.Error != "" {
			continue
		}
		for _, r := range st.Manifest.ReportTpls {
			taken[r.ID] = true
		}
	}
	return func(id string) bool { return taken[id] }, nil
}

// reportTemplateSlugMax is the plugin manifest's slug ceiling (slugRe's
// {2,40}) spelled here because the mint has to ENFORCE it rather than
// merely check it.
const reportTemplateSlugMax = 40

// slugFold lowercases title and folds every separator (space, punctuation,
// any non-ASCII rune) to ONE hyphen, never leading with one — the fold half
// of the plugin manifest's `^[a-z0-9-]{2,40}$` contract (plugin.ValidSlug),
// shared by the report-template id mint below and BuildPluginBundle's
// name→id derivation. The result may be empty (a title with no letters or
// digits); callers apply their own fallback and the slug ceiling.
func slugFold(title string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(title) {
		alnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if alnum {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		// Fold every separator (space, punctuation, any non-ASCII rune)
		// to ONE hyphen, and never lead with one.
		if b.Len() > 0 && !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// mintReportTemplateID turns a title into the id a new user template is
// stored under: slugFold (see above) plus a fallback base and the slug
// ceiling — the plugin manifest's `^[a-z0-9-]{2,40}$` contract
// (plugin.ValidSlug), so a saved template is bundle-able later without
// re-shaping its id. `taken` reports the ids
// already in use; the first free one wins, suffixing -2, -3, … (the base
// is truncated to keep the suffixed id inside the ceiling). A title that
// folds to nothing ("!!!") falls back to a fixed base, which the same
// de-dupe then numbers. The loop terminates: the taken set is finite and
// every iteration mints a distinct id.
func mintReportTemplateID(title string, taken func(string) bool) string {
	base := slugFold(title)
	if base == "" {
		base = "report"
	}
	if len(base) > reportTemplateSlugMax {
		base = strings.TrimRight(base[:reportTemplateSlugMax], "-")
	}
	id := base
	for n := 2; taken(id); n++ {
		suffix := "-" + strconv.Itoa(n)
		head := base
		if cut := reportTemplateSlugMax - len(suffix); len(head) > cut {
			head = strings.TrimRight(head[:cut], "-")
		}
		id = head + suffix
	}
	return id
}

// renderReportDoc resolves templateID against builtins, stored user
// templates and enabled plugin templates, then renders it for the
// target. Shared by PlatformService.RenderReport and the
// /api/export/<id>/report HTTP route.
func renderReportDoc(st *store.Store, templateID string, matchID int64, steamID string, mapName string) (string, error) {
	tpls, err := reportTemplatesFor(st)
	if err != nil {
		return "", err
	}
	tpl, err := report.Find(tpls, templateID)
	if err != nil {
		return "", err
	}
	return renderTemplateDoc(st, tpl, matchID, steamID, mapName)
}

// builtinReportsWithEdits returns the embedded builtin templates with each
// one's edited body applied (owner ruling 44: an override stores the body
// under report:<id> in builtin_overrides). The second value is the set of
// edited ids, so a list can mark them. Title and scope stay shipped.
func builtinReportsWithEdits(st *store.Store) ([]report.Template, map[string]string, error) {
	rows, err := st.ListBuiltinOverrides()
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't load the report templates: %w", err)
	}
	edits := map[string]string{}
	for _, r := range rows {
		if id, ok := strings.CutPrefix(r.ID, store.ReportOverridePrefix); ok {
			edits[id] = r.Source
		}
	}
	tpls := report.Builtins()
	for i := range tpls {
		if body, ok := edits[tpls[i].ID]; ok {
			tpls[i].Body = body
		}
	}
	return tpls, edits, nil
}

// builtinReportByID finds one embedded builtin by id (its shipped fields).
func builtinReportByID(id string) (report.Template, error) {
	for _, t := range report.Builtins() {
		if t.ID == id {
			return t, nil
		}
	}
	return report.Template{}, fmt.Errorf("%q is not a built-in report template", id)
}

// SaveBuiltinReport stores an edit of one builtin report's body as its
// override (owner ruling 44). Title and scope are the shipped ones:
// only the text and layout change. The body is validated as a user template's
// is (a non-empty body); the override then applies wherever the template is
// listed or rendered.
func (s *PlatformService) SaveBuiltinReport(id, body string) (ReportTemplate, error) {
	shipped, err := builtinReportByID(strings.TrimSpace(id))
	if err != nil {
		return ReportTemplate{}, err
	}
	if err := validateReportBody(body); err != nil {
		return ReportTemplate{}, err
	}
	if _, err := s.st.SaveBuiltinOverride(store.ReportOverridePrefix+shipped.ID, body); err != nil {
		return ReportTemplate{}, err
	}
	return builtinReportDTO(shipped, body, true), nil
}

// RestoreBuiltinReport deletes a builtin report's override and returns the
// shipped template. A builtin with no override is returned as shipped.
func (s *PlatformService) RestoreBuiltinReport(id string) (ReportTemplate, error) {
	shipped, err := builtinReportByID(strings.TrimSpace(id))
	if err != nil {
		return ReportTemplate{}, err
	}
	if err := s.st.DeleteBuiltinOverride(store.ReportOverridePrefix + shipped.ID); err != nil {
		return ReportTemplate{}, err
	}
	return builtinReportDTO(shipped, shipped.Body, false), nil
}

// builtinReportDTO maps a builtin (shipped fields) with the body it carries
// now to the service DTO.
func builtinReportDTO(t report.Template, body string, edited bool) ReportTemplate {
	return ReportTemplate{
		ID: t.ID, Title: t.Title, Scope: t.Scope,
		Origin: t.Origin, Body: body, Edited: edited,
	}
}

// reportTemplatesFor is THE resolution list every template read shares:
// builtins, then the stored user templates, then the enabled plugins'
// (the builtin → user → plugin origin rank). ListReportTemplates maps the
// same three sources into the service DTO, and renderReportDoc and
// RenderReportDraft resolve through it, so what the list shows and what
// a render finds can never diverge.
func reportTemplatesFor(st *store.Store) ([]report.Template, error) {
	tpls, _, err := builtinReportsWithEdits(st)
	if err != nil {
		return nil, err
	}
	rows, err := st.ListReportTemplates()
	if err != nil {
		return nil, fmt.Errorf("couldn't load the report templates: %w", err)
	}
	for _, r := range rows {
		tpls = append(tpls, report.Template{
			ID: r.ID, Title: r.Title, Scope: r.Scope,
			Origin: r.Origin, Body: r.Body,
		})
	}
	mgr := plugin.NewManager(st, plugin.DefaultDir())
	states, err := mgr.List()
	if err != nil {
		return nil, fmt.Errorf("couldn't load the report templates: %w", err)
	}
	for _, ps := range states {
		if !ps.Enabled || ps.Error != "" {
			continue
		}
		for _, r := range ps.Manifest.ReportTpls {
			tpls = append(tpls, report.Template{
				ID: r.ID, Title: r.Title, Scope: r.Scope,
				Origin: "plugin", Body: r.Body,
			})
		}
	}
	return tpls, nil
}

// errReportOutOfDate is the refusal a render answers with while the scope's
// matches are behind the analysis rules: the render path refuses BEFORE it
// reads, so a stored render and a draft preview can never disagree about
// staleness (renderTemplateDoc's own invariant). Plain user copy — it reaches
// errText verbatim into the Reports view's error banner and the Builder's
// draft-preview error slot (no implementation nouns, tier-2 length).
// DATA-BOUNDARY-EXCEPTION-1 — non-current analysis is refused or worded failed+reason, never rendered stale; declared in PRODUCT.md Constitution·Freshness.
var errReportOutOfDate = errors.New("this report's data is out of date — the analysis for it is still updating. Try again once it's ready")

// errReportAnalysisFailed is the refusal a MATCH-scope render answers with
// when the target match's analysis failed (store.MatchAnalysisFailed): the
// rows such a render would read belong to the match's last successful
// analysis, so it refuses instead of rendering them — the same family as
// errReportOutOfDate (analysis not current), naming the one action that
// clears it. Plain user copy, the same tier and funnel position (both
// callers, ahead of the scope switch). It fires ONLY for the match scope: a
// profile or map report aggregates many matches — its metric cells read
// fresh stored rows (a failed match's stale rows are already filtered to a
// dash) and its pool reads are ready-pooled — so one failed match keeps
// rendering the rest rather than refusing the whole report (see
// renderTemplateDoc).
// DATA-BOUNDARY-EXCEPTION-1 — non-current analysis is refused or worded failed+reason, never rendered stale; declared in PRODUCT.md Constitution·Freshness.
var errReportAnalysisFailed = errors.New("this match's analysis failed — reprocess it, then try again")

// reportScopeBehind resolves a template's scope to the target the behind-set
// is probed with (store.ScopeBehind): the match scope is that one match, the
// profile and map scopes their whole ready pool (one behind match refuses
// both — owner ruling 12). A target that names no scope (no match id, steam
// id or map name, an unknown scope) probes nothing: the build below reports
// the missing or unknown target with its own copy, never the staleness
// refusal.
func reportScopeBehind(st *store.Store, scope string, matchID int64, steamID string, mapName string) (bool, error) {
	var rs store.RawScope
	switch scope {
	case "match":
		rs.MatchID = matchID
	case "profile":
		rs.SteamID = steamID
	case "map":
		rs.Map = mapName
	default:
		return false, nil
	}
	if rs.MatchID <= 0 && rs.SteamID == "" && rs.Map == "" {
		return false, nil
	}
	return st.ScopeBehind(rs)
}

// renderTemplateDoc validates tpl's scope against the target, refuses while
// the scope's analysis is behind, refuses a MATCH-scope target whose analysis
// failed, builds that scope's data map and renders
// tpl's body — THE render path: the
// id-addressed render (renderReportDoc) and the Builder's draft preview
// (RenderReportDraft) both land here, so a preview and a stored render
// can never disagree about how a scope resolves — nor about staleness: both
// refusals sit at this entry, ahead of the scope switch, for both callers.
// Each scope reads only
// its own target argument: a scope whose target is missing reports that,
// never a fallback.
// DATA-BOUNDARY-EXCEPTION-1 — non-current analysis is refused or worded failed+reason, never rendered stale; declared in PRODUCT.md Constitution·Freshness.
func renderTemplateDoc(st *store.Store, tpl report.Template, matchID int64, steamID string, mapName string) (string, error) {
	behind, err := reportScopeBehind(st, tpl.Scope, matchID, steamID, mapName)
	if err != nil {
		return "", err
	}
	if behind {
		return "", errReportOutOfDate
	}
	// The match scope also refuses a FAILED target (errReportAnalysisFailed):
	// a failed match is never behind (behindCond's ready arm), so without
	// this arm its stored render would read the rows of its last successful
	// analysis. A multi-match scope never asks — one failed member must not
	// refuse the whole profile/map report.
	if tpl.Scope == "match" && matchID > 0 {
		failed, err := st.MatchAnalysisFailed(matchID)
		if err != nil {
			return "", err
		}
		if failed {
			return "", errReportAnalysisFailed
		}
	}
	switch tpl.Scope {
	case "match":
		data, err := report.BuildMatchData(st, matchID)
		if err != nil {
			return "", err
		}
		return report.Render(tpl.ID, tpl.Body, data)
	case "profile":
		data, err := report.BuildProfileData(st, steamID)
		if err != nil {
			return "", err
		}
		return report.Render(tpl.ID, tpl.Body, data)
	case "map":
		data, err := report.BuildMapData(st, mapName)
		if err != nil {
			return "", err
		}
		return report.Render(tpl.ID, tpl.Body, data)
	default:
		return "", fmt.Errorf("template %q has an unknown scope %q", tpl.ID, tpl.Scope)
	}
}

// --- Build plugin (the Settings "Build plugin…" dialog) ----------------------

// BuildPluginBundle composes the single-file spectra-plugin.json a shared
// plugin ships as, from the ids the Build-plugin dialog picked, and returns
// the exact text to hand to the native save dialog. The selection is
// re-resolved server-side against STORED rows — only user-origin metrics
// and the stored user report templates qualify (built-ins are immutable and
// a bundled built-in name would replace the recipient's built-in row on
// install; plugin rows belong to their own bundle), so the frontend never
// decides what goes in. The composed bytes are validated exactly like an
// incoming bundle: plugin.ValidateManifest (id slug, name, version, metric
// names/exprs/scopes, template ids/scope/format/body) plus the shared metric
// gate on every expression — a failure is returned verbatim
// through errText. version defaults to 1.0.0. hash stays EMPTY on purpose:
// a single file hashes to its own bytes, so a pin it carried could never
// match ComputeBundleHash and every install would fail on a mismatch.
func (s *PlatformService) BuildPluginBundle(name, version string, metricIDs []int64, templateIDs []string, componentNames []string, zoneSetNames []string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("a plugin needs a name")
	}
	version = strings.TrimSpace(version)
	if version == "" {
		version = "1.0.0"
	}
	// The id auto-derives from the name through the SAME slug contract the
	// manifest enforces (slugFold above): clamped to the ceiling, then
	// checked against plugin.ValidSlug so a name that folds to fewer than
	// two characters fails here with friendly copy instead of the raw
	// regexp the manifest would quote.
	id := slugFold(name)
	if len(id) > reportTemplateSlugMax {
		id = strings.TrimRight(id[:reportTemplateSlugMax], "-")
	}
	if !plugin.ValidSlug(id) {
		return "", fmt.Errorf("a plugin name needs at least 2 letters or digits")
	}

	man := plugin.Manifest{ID: id, Name: name, Version: version, FormatVersion: plugin.ManifestFormatVersion}
	seenMetrics := map[int64]bool{}
	for _, mid := range metricIDs {
		if seenMetrics[mid] {
			continue // TokenSelect already de-dupes; belt for a repeated id
		}
		seenMetrics[mid] = true
		row, err := s.st.GetMetric(mid)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return "", fmt.Errorf("no metric with that id in your library")
			}
			return "", fmt.Errorf("couldn't load the metrics: %w", err)
		}
		// The eligibility rule: a bundled builtin name would UPSERT over
		// the recipient's immutable built-in row on install, and a plugin
		// row belongs to its own bundle — only yours go in.
		if row.Origin != "user" {
			return "", fmt.Errorf("only your own metrics can go into a plugin (built-in and plugin metrics stay with their source)")
		}
		man.Metrics = append(man.Metrics, plugin.MetricDef{
			Name: row.Name, Title: row.Title, Expr: row.Expr,
			Format: row.Format, Doc: row.Doc,
		})
	}
	// The stored report_templates table holds ONE origin's rows (every
	// insert writes origin 'user'), so a found row is user-origin by
	// construction — no second origin gate to re-check (the store's own
	// report-template contract).
	rows, err := s.st.ListReportTemplates()
	if err != nil {
		return "", fmt.Errorf("couldn't load the report templates: %w", err)
	}
	seenTpls := map[string]bool{}
	for _, tid := range templateIDs {
		if seenTpls[tid] {
			continue
		}
		seenTpls[tid] = true
		var found bool
		for _, r := range rows {
			if r.ID != tid {
				continue
			}
			found = true
			man.ReportTpls = append(man.ReportTpls, plugin.ReportTemplate{
				ID: r.ID, Title: r.Title, Scope: r.Scope, Body: r.Body,
			})
		}
		if !found {
			return "", fmt.Errorf("no report template with that id")
		}
	}

	seenComps := map[string]bool{}
	for _, cn := range componentNames {
		cn = strings.TrimSpace(cn)
		if cn == "" || seenComps[cn] {
			continue
		}
		seenComps[cn] = true
		row, err := s.st.GetComponent(cn)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return "", fmt.Errorf("no component named %q in your library", cn)
			}
			return "", fmt.Errorf("couldn't load the components: %w", err)
		}
		// Only your own components go in: a plugin's component belongs to the plugin that supplies it,
		// and a built-in ships with the app.
		if row.Origin != "user" {
			return "", fmt.Errorf("only your own components can go into a plugin (built-in and plugin components stay with their source)")
		}
		man.Components = append(man.Components, plugin.ComponentDef{Name: row.Name, Source: row.Source, APIVersion: plugin.ComponentAPIVersion})
	}

	// Zone sets are chosen by name (names are unique across every set). Only your own user sets go in:
	// an extracted set ships with the game's data and a plugin set belongs to the plugin that supplies it.
	if len(zoneSetNames) > 0 {
		userSets, err := s.st.ListZoneSets("", []string{"user"})
		if err != nil {
			return "", fmt.Errorf("couldn't load the zone sets: %w", err)
		}
		seenSets := map[string]bool{}
		for _, zn := range zoneSetNames {
			zn = strings.TrimSpace(zn)
			if zn == "" || seenSets[zn] {
				continue
			}
			seenSets[zn] = true
			var id int64
			var found bool
			for _, us := range userSets {
				if us.Name == zn {
					id, found = us.ID, true
					break
				}
			}
			if !found {
				return "", fmt.Errorf("no zone set named %q in your library (only your own zone sets can go into a plugin)", zn)
			}
			set, err := s.st.GetZoneSet(id)
			if err != nil {
				return "", fmt.Errorf("couldn't load the zone set %q: %w", zn, err)
			}
			// A bundle carries each zone by its label alone (the place key is not part of a plugin's zone).
			zones := make([]models.Zone, len(set.Zones))
			for j, z := range set.Zones {
				z.Name = ""
				zones[j] = z
			}
			man.ZoneSets = append(man.ZoneSets, plugin.ZoneSetDef{Name: set.Name, Map: set.Map, Zones: zones})
		}
	}

	// The metrics gate — the same pass plugin.Manager.Install runs on an
	// incoming bundle, so a plugin that would fail to install can never be
	// written out.
	if _, err := plugin.CheckMetrics(man, metrics.BuiltinLookup(s.st)); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return "", fmt.Errorf("couldn't compose the plugin file: %w", err)
	}
	// Round-trip the composed bytes through the SAME validator an incoming
	// bundle faces — the output is installable by construction.
	if _, err := plugin.ValidateManifest(data); err != nil {
		return "", err
	}
	return string(data), nil
}
