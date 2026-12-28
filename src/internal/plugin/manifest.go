// Package plugin implements the M5 §2.7 declarative plugin model v1: a
// bundle is spectra-plugin.json (optionally alongside data files) that
// registers metric definitions and report templates — NO scripting (the
// goja/gopher-lua sandbox and loopback API are descoped by the M5 status
// note). Trust model: capability whitelist + hash pinning for shared
// bundles; installs are user-driven, never auto-updated.
//
// Manifest metrics get only a structural sanity check here (name + expr
// non-empty). The full expression gate is metrics.CheckBundle, run by
// CheckMetrics at bundle composition and at install/enable: the same gate a
// save passes, so a bundle refuses exactly what a save refuses.
package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// ManifestName is the bundle manifest file name.
const ManifestName = "spectra-plugin.json"

// ErrManifestVersion refuses a bundle of another manifest format. The
// sentence is shown to the user as written.
var ErrManifestVersion = errors.New("this plugin was made by a different version of Spectra. Update Spectra to use it.") //nolint:staticcheck // ST1005: user-facing sentence

// ManifestFormatVersion is the spectra-plugin.json format, the manifest's
// "formatVersion" key. It is 1 at the baseline. Raise it only AFTER the
// first release, when the manifest's layout changes in a way an older
// Spectra must refuse. A manifest without the key reads as 1; any other
// number is refused at install and when an installed bundle is read.
const ManifestFormatVersion = 1

// slugRe is the plugin-id/title-slug contract (2–40 chars, lowercase
// letters/digits/hyphen).
var slugRe = regexp.MustCompile(`^[a-z0-9-]{2,40}$`)

// ValidSlug reports whether s satisfies the plugin-id / report-template-id
// slug contract (slugRe). It is THE shared shape check for any id that
// must stay bundle-able as a plugin manifest entry: manifests validate
// with it, and platformservice.go mints user report-template ids against
// it so a saved template never needs re-shaping to be bundled later.
func ValidSlug(s string) bool { return slugRe.MatchString(s) }

// MaxComponentName is the longest component name in characters (runes). A user save
// (componentservice) and a bundle's manifest check both read it, so the two cannot disagree.
const MaxComponentName = 60

// allowedCapabilities is the v1 capability whitelist (metrics + report
// templates only). Manifests parsed into a raw map must
// not name any other capability — unknown keys are a hard install error,
// not a warning.
var allowedCapabilities = map[string]bool{
	"metrics":          true,
	"report_templates": true,
	"zone_sets":        true,
}

// MetricDef is one manifest metric definition (JSON shape is the shared
// metric-definition contract — models.MetricRow minus createdAt/id
// stamps; id/origin/pluginId are loader-assigned). A plugin declares no
// scope: it is derived from the statement's binds like any metric's
// (ruling 51).
type MetricDef struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	Expr     string `json:"expr"`
	Format   string `json:"format"`
	Doc      string `json:"doc"`
	Origin   string `json:"origin"`
	PluginID string `json:"pluginId"`
}

// ReportTemplate is one manifest report template (JSON shape matches the
// frontend ReportTemplate contract; Origin is set by the loader).
type ReportTemplate struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Scope  string `json:"scope"` // match|profile
	Origin string `json:"origin"`
	Body   string `json:"body"`
}

// Manifest is the spectra-plugin.json contract.
// ComponentAPIVersion is the version of the functions Spectra offers to
// component code (the spectra prop's read API). It is 1 at the baseline and
// the frontend's COMPONENT_API_VERSION (componentruntime/apiversion.js)
// must equal it (a test pins that). Raise it only AFTER the first release,
// and both sides together. A component without "apiVersion" reads as 1;
// any other number is refused at install, naming the component.
const ComponentAPIVersion = 1

// ComponentDef is one component a plugin supplies: a name the rest of the app references it by, and its
// Svelte source (checked in the frontend when it is used, not at install).
type ComponentDef struct {
	Name       string `json:"name"`
	Source     string `json:"source"`
	APIVersion int    `json:"apiVersion"`
}

// ZoneSetDef is one zone set a plugin supplies: a name (unique across every zone set in the app), the
// official map it is for, and its zones inlined in full. The zone shape is models.Zone. Validated with
// the store's own rules (store.ValidateZoneSet), so a bundle refuses exactly what a save refuses.
type ZoneSetDef struct {
	Name  string        `json:"name"`
	Map   string        `json:"map"`
	Zones []models.Zone `json:"zones"`
}

type Manifest struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	FormatVersion int               `json:"formatVersion"`
	Author        string            `json:"author,omitempty"`
	Description   string            `json:"description,omitempty"`
	Hash          string            `json:"hash,omitempty"`
	Metrics       []MetricDef       `json:"metrics,omitempty"`
	ReportTpls    []ReportTemplate  `json:"reportTpls,omitempty"`
	Components    []ComponentDef    `json:"components,omitempty"`
	ZoneSets      []ZoneSetDef      `json:"zoneSets,omitempty"`
	Extra         map[string]string `json:"extra,omitempty"`
}

// checkComponentAPIVersions reads each component's "apiVersion" from the
// raw manifest. A missing key is ComponentAPIVersion; any other value, or one
// that is not a whole number, is refused naming the component.
func checkComponentAPIVersions(data []byte, raw map[string]json.RawMessage) ([]int, error) {
	compRaw, ok := raw["components"]
	if !ok {
		return nil, nil
	}
	var comps []map[string]json.RawMessage
	if err := json.Unmarshal(compRaw, &comps); err != nil {
		return nil, nil // the typed decode reports the shape error
	}
	out := make([]int, len(comps))
	for i, c := range comps {
		out[i] = ComponentAPIVersion
		if rv, ok := c["apiVersion"]; ok {
			if err := json.Unmarshal(rv, &out[i]); err != nil {
				out[i] = -1
			}
		}
		if out[i] != ComponentAPIVersion {
			var name string
			_ = json.Unmarshal(c["name"], &name)
			var id struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(data, &id)
			return nil, fmt.Errorf("plugin %q: component %q was made for a different version of Spectra; update Spectra to install it", id.ID, strings.TrimSpace(name))
		}
	}
	return out, nil
}

// ValidateManifest parses + validates one spectra-plugin.json payload.
// Errors are user-facing install failures.
func ValidateManifest(data []byte) (Manifest, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Manifest{}, fmt.Errorf("plugin manifest is not valid JSON: %w", err)
	}
	// Capability validation (§2.7): the optional "capabilities" object may
	// only name whitelisted keys. Parsed as a raw map first so unknown
	// keys are diffed, not silently dropped by struct decoding.
	if capRaw, ok := raw["capabilities"]; ok {
		var caps map[string]json.RawMessage
		if err := json.Unmarshal(capRaw, &caps); err != nil {
			return Manifest{}, fmt.Errorf("plugin capabilities must be an object: %w", err)
		}
		for k := range caps {
			if !allowedCapabilities[k] {
				return Manifest{}, fmt.Errorf("unknown capability %q (only metrics, report templates and zone sets are supported)", k)
			}
		}
	}
	// The component API version is read from the raw manifest before the
	// typed decode, so a refusal can name the component whatever its type.
	componentAPIVersions, err := checkComponentAPIVersions(data, raw)
	if err != nil {
		return Manifest{}, err
	}
	// The format version is checked before any other field: another
	// number is a bundle this Spectra does not read, refused here, never
	// misread and never deleted (the installed copy is kept as it is).
	formatVersion := ManifestFormatVersion
	if rawFV, ok := raw["formatVersion"]; ok {
		if err := json.Unmarshal(rawFV, &formatVersion); err != nil || formatVersion != ManifestFormatVersion {
			return Manifest{}, ErrManifestVersion
		}
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("couldn't read the plugin manifest: %w", err)
	}
	m.FormatVersion = formatVersion
	for i := range m.Components {
		m.Components[i].APIVersion = componentAPIVersions[i]
	}
	if !slugRe.MatchString(m.ID) {
		return Manifest{}, fmt.Errorf("plugin id %q must match %s", m.ID, slugRe.String())
	}
	if strings.TrimSpace(m.Name) == "" {
		return Manifest{}, fmt.Errorf("plugin %q: name is required", m.ID)
	}
	if strings.TrimSpace(m.Version) == "" {
		return Manifest{}, fmt.Errorf("plugin %q: version is required", m.ID)
	}
	for i, d := range m.Metrics {
		if !metrics.ValidMetricName(d.Name) {
			return Manifest{}, fmt.Errorf("plugin %q: metrics[%d] name %q must match %s", m.ID, i, d.Name, metrics.MetricNamePattern)
		}
		// Structural sanity only — the metrics engine fully validates the
		// expression when the metric is previewed/used (documented above).
		if strings.TrimSpace(d.Expr) == "" {
			return Manifest{}, fmt.Errorf("plugin %q: metric %q has an empty expr", m.ID, d.Name)
		}
	}
	for i, r := range m.ReportTpls {
		if !slugRe.MatchString(r.ID) {
			return Manifest{}, fmt.Errorf("plugin %q: reportTpls[%d] id %q must match %s", m.ID, i, r.ID, slugRe.String())
		}
		if r.Scope != "match" && r.Scope != "profile" && r.Scope != "map" {
			return Manifest{}, fmt.Errorf("plugin %q: reportTpls[%d] scope %q must be match|profile|map", m.ID, i, r.Scope)
		}
		if strings.TrimSpace(r.Body) == "" {
			return Manifest{}, fmt.Errorf("plugin %q: reportTpls[%d] has an empty body", m.ID, i)
		}
	}
	seen := map[string]bool{}
	for i, c := range m.Components {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			return Manifest{}, fmt.Errorf("plugin %q: components[%d] has no name", m.ID, i)
		}
		if len([]rune(name)) > MaxComponentName {
			return Manifest{}, fmt.Errorf("plugin %q: components[%d] name %q is longer than %d characters", m.ID, i, name, MaxComponentName)
		}
		if seen[name] {
			return Manifest{}, fmt.Errorf("plugin %q: component %q is listed twice", m.ID, name)
		}
		seen[name] = true
		if strings.TrimSpace(c.Source) == "" {
			return Manifest{}, fmt.Errorf("plugin %q: component %q has an empty source", m.ID, name)
		}
	}
	zoneNames := map[string]bool{}
	for i, zs := range m.ZoneSets {
		set, err := store.ValidateZoneSet(models.ZoneSet{Name: zs.Name, Map: zs.Map, Zones: zs.Zones})
		if err != nil {
			return Manifest{}, fmt.Errorf("plugin %q: zoneSets[%d]: %w", m.ID, i, err)
		}
		if zoneNames[set.Name] {
			return Manifest{}, fmt.Errorf("plugin %q: zone set %q is listed twice", m.ID, set.Name)
		}
		zoneNames[set.Name] = true
		// A plugin zone is named by its label: a legacy "name" key is accepted and ignored.
		for j := range set.Zones {
			set.Zones[j].Name = set.Zones[j].Label
		}
		m.ZoneSets[i] = ZoneSetDef{Name: set.Name, Map: set.Map, Zones: set.Zones}
	}
	return m, nil
}

// ComputeBundleHash returns the sha256 hex digest of a bundle manifest
// FILE — the file's bytes as-is (the install source is file-only since
// w27). This is the share/pin format recorded in manifest.hash and the
// registry; a single file cannot pin its OWN digest (the digest covers
// the pin field), so a manifest carrying a pin can never verify and is
// refused on install — BuildPluginBundle therefore ships hash empty.
func ComputeBundleHash(sourcePath string) (string, error) {
	h := sha256.New()
	f, err := os.Open(sourcePath)
	if err != nil {
		return "", fmt.Errorf("couldn't open %s: %w", sourcePath, err)
	}
	defer func() { _ = f.Close() }()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("couldn't read %s: %w", sourcePath, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// LoadManifest reads + validates the manifest at sourcePath: an installed
// bundle FOLDER (the registry's stored path — the installed layout is
// always a folder holding spectra-plugin.json) or a single manifest JSON
// file (the install source, which Install refuses to take as a folder).
func LoadManifest(sourcePath string) (Manifest, error) {
	st, err := os.Stat(sourcePath)
	if err != nil {
		return Manifest{}, fmt.Errorf("couldn't read %s: %w", sourcePath, err)
	}
	mp := sourcePath
	if st.IsDir() {
		mp = filepath.Join(sourcePath, ManifestName)
	}
	data, err := os.ReadFile(mp)
	if err != nil {
		return Manifest{}, fmt.Errorf("couldn't read the plugin manifest: %w", err)
	}
	return ValidateManifest(data)
}
