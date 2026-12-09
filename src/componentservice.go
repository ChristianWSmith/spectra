package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/plugin"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// ComponentService is the Component Builder's frontend-callable surface
// list, save and delete USER components.
// Builtin components are frontend source and never pass through here.
//
// The save-time syntax check: Go has no Svelte compiler, so the compile
// check runs in the webview (componentruntime/compile.js
// checkComponentSource). The frontend save wrapper (services.js
// saveComponent) is the only caller of SaveComponent and runs that check
// first, refusing a broken source with its line before this method is
// reached. This service refuses what Go can decide: an empty name or
// source, a name in the builtin namespace, a duplicate name, and a delete
// or rename while a placement references the component.
type ComponentService struct {
	st *store.Store
}

// Component is one stored user component (the frontend contract).
type Component struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	// Origin is 'user' or 'plugin'; PluginID names the plugin a plugin component comes from.
	Origin   string `json:"origin"`
	PluginID string `json:"pluginId"`
}

// ListComponents returns every user component, name order.
func (s *ComponentService) ListComponents() ([]Component, error) {
	rows, err := s.st.ListComponents()
	if err != nil {
		return nil, err
	}
	out := make([]Component, 0, len(rows))
	for _, r := range rows {
		out = append(out, Component{Name: r.Name, Source: r.Source, Origin: r.Origin, PluginID: r.PluginID})
	}
	return out, nil
}

// validComponentName trims and checks a component name.
func validComponentName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("a component needs a name")
	}
	if len([]rune(name)) > plugin.MaxComponentName {
		return "", fmt.Errorf("a component name can be at most %d characters", plugin.MaxComponentName)
	}
	return name, nil
}

// ComponentRefs is what a component's source references, as the save gate parsed it (the
// frontend reads the Svelte AST; Go cannot). The store keeps them to guard renames and deletes.
type ComponentRefs struct {
	Components []string `json:"components"`
	Metrics    []string `json:"metrics"`
}

// SaveComponent writes one user component: an empty `original` creates
// `name`, otherwise the component named `original` is replaced (a rename
// when `name` differs). The source must have passed the frontend compile
// check (see the type comment); this method refuses empty source.
func (s *ComponentService) SaveComponent(original, name, source string, refs ComponentRefs) (Component, error) {
	name, err := validComponentName(name)
	if err != nil {
		return Component{}, err
	}
	if strings.TrimSpace(source) == "" {
		return Component{}, fmt.Errorf("a component needs source")
	}
	row, err := s.st.SaveComponent(strings.TrimSpace(original), name, source, store.ComponentRefs{Components: refs.Components, Metrics: refs.Metrics})
	if err != nil {
		var inUse *store.ComponentInUseError
		if errors.As(err, &inUse) {
			return Component{}, fmt.Errorf("can't rename %q while it is placed on %s", inUse.Name, placementList(inUse.Placements))
		}
		if errors.Is(err, store.ErrNotFound) {
			return Component{}, fmt.Errorf("no component named %q", strings.TrimSpace(original))
		}
		return Component{}, err
	}
	return Component{Name: row.Name, Source: row.Source}, nil
}

// DeleteComponent removes one user component. Refused while a placement
// references it, naming every placement.
func (s *ComponentService) DeleteComponent(name string) error {
	name = strings.TrimSpace(name)
	err := s.st.DeleteComponent(name)
	if err == nil {
		return nil
	}
	var inUse *store.ComponentInUseError
	if errors.As(err, &inUse) {
		return fmt.Errorf("can't delete %q while it is placed on %s", inUse.Name, placementList(inUse.Placements))
	}
	var referenced *store.ComponentReferencedError
	if errors.As(err, &referenced) {
		return referenced
	}
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("no component named %q", name)
	}
	return err
}

// surfaceLabel names a placement surface in the user's words. The
// surfaces are the ones the component registry lists; an unknown surface is shown
// as stored rather than guessed.
func surfaceLabel(surface string) string {
	switch {
	case surface == "match-view":
		return "the Match view"
	case surface == "profile-view" || strings.HasPrefix(surface, "profile-view:"):
		return "a Profile view"
	case surface == "maps-view":
		return "the Maps view"
	case surface == "reports-appendix":
		return "the Reports appendix"
	}
	return surface
}

// placementList names every placement once per surface, in order.
func placementList(ps []store.Placement) string {
	seen := map[string]bool{}
	var names []string
	for _, p := range ps {
		l := surfaceLabel(p.Surface)
		if !seen[l] {
			seen[l] = true
			names = append(names, l)
		}
	}
	return strings.Join(names, ", ")
}

// Placement is one layout_placements row (the frontend contract). Its
// position is its index in the list a surface is read or written as.
// Component is a builtin id or a user component name; the frontend decides
// which builtins exist, so ListPlacements does not flag a missing one.
type Placement struct {
	Component string `json:"component"`
	Props     string `json:"props"`
	Hidden    bool   `json:"hidden"`
}

// ListPlacements returns one surface's rows in position order. An empty
// list means the surface renders its builtin (absence means the builtin).
func (s *ComponentService) ListPlacements(surface string) ([]Placement, error) {
	rows, err := s.st.ListPlacements(strings.TrimSpace(surface), nil)
	if err != nil {
		return nil, err
	}
	out := make([]Placement, 0, len(rows))
	for _, r := range rows {
		out = append(out, Placement{Component: r.Component, Props: r.Props, Hidden: r.Hidden})
	}
	return out, nil
}

// SetPlacements replaces one surface's layout with rows, in order. The
// store refuses an empty list (use ResetPlacements), a row with no
// component, and props that are not a JSON object.
func (s *ComponentService) SetPlacements(surface string, rows []Placement) error {
	in := make([]store.PlacementRow, 0, len(rows))
	for _, r := range rows {
		in = append(in, store.PlacementRow{Component: strings.TrimSpace(r.Component), Props: r.Props, Hidden: r.Hidden})
	}
	return s.st.SetPlacements(strings.TrimSpace(surface), in)
}

// ResetPlacements deletes one surface's layout, restoring its builtin.
func (s *ComponentService) ResetPlacements(surface string) error {
	return s.st.ResetPlacements(strings.TrimSpace(surface))
}

// BuiltinOverride is one in-place edit of a builtin component (owner ruling
// 43): the builtin's id and the source that replaces its shipped source.
type BuiltinOverride struct {
	ID     string `json:"id"`
	Source string `json:"source"`
}

// ListBuiltinOverrides returns every edited builtin. A builtin absent from
// the list renders its shipped source.
func (s *ComponentService) ListBuiltinOverrides() ([]BuiltinOverride, error) {
	rows, err := s.st.ListBuiltinOverrides()
	if err != nil {
		return nil, err
	}
	names, err := s.st.BuiltinComponentNames()
	if err != nil {
		return nil, err
	}
	builtin := make(map[string]bool, len(names))
	for _, n := range names {
		builtin[n] = true
	}
	out := make([]BuiltinOverride, 0, len(rows))
	for _, r := range rows {
		// The table also holds the report and metric overrides (their keys
		// are kind-prefixed); a component reader sees only the builtins' own.
		if !builtin[r.ID] {
			continue
		}
		out = append(out, BuiltinOverride{ID: r.ID, Source: r.Source})
	}
	return out, nil
}

// checkBuiltinID refuses an id that is not a seeded builtin component: an
// override names a builtin, never a user component.
func (s *ComponentService) checkBuiltinID(id string) (string, error) {
	id = strings.TrimSpace(id)
	ok, err := s.st.IsBuiltinComponent(id)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("only built-in components can be edited, and %q is not one", id)
	}
	return id, nil
}

// SaveBuiltinOverride stores the edited source of one builtin. The source
// must have passed the frontend save gate (services.js saveBuiltinOverride
// runs it first); this method refuses an empty source.
func (s *ComponentService) SaveBuiltinOverride(id, source string) (BuiltinOverride, error) {
	id, err := s.checkBuiltinID(id)
	if err != nil {
		return BuiltinOverride{}, err
	}
	if strings.TrimSpace(source) == "" {
		return BuiltinOverride{}, fmt.Errorf("a built-in component needs source")
	}
	row, err := s.st.SaveBuiltinOverride(id, source)
	if err != nil {
		return BuiltinOverride{}, err
	}
	return BuiltinOverride{ID: row.ID, Source: row.Source}, nil
}

// DeleteBuiltinOverride restores one builtin to its shipped source.
func (s *ComponentService) DeleteBuiltinOverride(id string) error {
	id, err := s.checkBuiltinID(id)
	if err != nil {
		return err
	}
	return s.st.DeleteBuiltinOverride(id)
}

// PluginComponentRefs is the references one plugin component's source makes, as the frontend's save gate
// read them when the plugin was installed or enabled.
type PluginComponentRefs struct {
	Name       string   `json:"name"`
	Components []string `json:"components"`
	Metrics    []string `json:"metrics"`
}

// RecordPluginComponentRefs stores the references of a plugin's components, so a metric or a component they
// use cannot be deleted or renamed out from under them (the same check your own components get).
func (s *ComponentService) RecordPluginComponentRefs(pluginID string, refs []PluginComponentRefs) error {
	rows := make([]store.PluginComponentRefRow, 0, len(refs))
	for _, r := range refs {
		rows = append(rows, store.PluginComponentRefRow{
			Name: r.Name,
			Refs: store.ComponentRefs{Components: r.Components, Metrics: r.Metrics},
		})
	}
	return s.st.SetPluginComponentRefs(pluginID, rows)
}
