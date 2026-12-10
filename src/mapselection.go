package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// mapSelectionFor resolves the map set of a run at cs2Dir from the saved
// deltas: the install's active-duty pool (read now), the maps on disk, and the
// user's on and off deltas (mappack.SelectMaps). An unreadable pool is nil, so
// the set is the maps on disk plus the maps turned on.
func mapSelectionFor(cs2Dir string, on, off []string) mapSelection {
	pool := mappack.ActiveDutyPool(cs2Dir)
	extracted := rememberedMaps(data.MapsDir(), data.RenderGeometryDir())
	return mapSelection{Pool: pool, Selected: mappack.SelectMaps(pool, extracted, on, off)}
}

// savedMapDeltas reads the user's map deltas from the prefs store. A nil store
// (tests, a service built without one) has no deltas.
func savedMapDeltas(kvs *kvstore.KVStoreService) (on, off []string) {
	if kvs == nil {
		return nil, nil
	}
	return stringListPref(kvs, prefsMapsOnKey), stringListPref(kvs, prefsMapsOffKey)
}

// stringListPref reads a string-list pref. The store hands back the []string
// it was given in this process, or the []any a JSON load decodes; each element
// is kept when it is a map name.
func stringListPref(kvs *kvstore.KVStoreService, key string) []string {
	var raw []any
	switch v := kvs.Get(key).(type) {
	case []string:
		for _, s := range v {
			raw = append(raw, s)
		}
	case []any:
		raw = v
	}
	var out []string
	for _, v := range raw {
		if s, ok := v.(string); ok && mappack.IsMapName(s) {
			out = append(out, s)
		}
	}
	return out
}

// parseMapList splits a comma-separated -maps value into map names, trimming
// blanks. An empty value is nil (the saved selection).
func parseMapList(list string) []string {
	var out []string
	for _, m := range strings.Split(list, ",") {
		if m = strings.TrimSpace(m); m != "" {
			out = append(out, m)
		}
	}
	return out
}

// MapChoice is one row of the map list Settings and the first-run prompt show.
// Offered is false for a map the install does not offer (no map VPK or no
// overview); Extracted is true when the map has data on disk; Selected is
// whether the next read extracts it.
type MapChoice struct {
	Name       string `json:"name"`
	ActiveDuty bool   `json:"activeDuty"`
	Group      string `json:"group"`
	GroupType  string `json:"groupType"`
	Offered    bool   `json:"offered"`
	Extracted  bool   `json:"extracted"`
	Selected   bool   `json:"selected"`
}

// MapChoices is the map probe for one install: the rows, how many are
// selected, and Err when the install's active-duty pool could not be read (the
// rows are then the maps on disk and turned on, and the UI says so).
type MapChoices struct {
	CS2Dir   string      `json:"cs2Dir"`
	Found    bool        `json:"found"`
	Err      string      `json:"err,omitempty"`
	Selected int         `json:"selected"`
	Maps     []MapChoice `json:"maps"`
}

// probeMapChoices builds the rows for the install at cs2Dir with the saved
// deltas applied. known are extra names to offer (maps the library has
// matches on); the maps on disk are always offered.
func probeMapChoices(cs2Dir string, known []string, kvs *kvstore.KVStoreService) MapChoices {
	extracted := rememberedMaps(data.MapsDir(), data.RenderGeometryDir())
	on, off := savedMapDeltas(kvs)
	probe := mappack.ProbeMaps(cs2Dir, append(append([]string{}, extracted...), known...))
	pool := probe.Pool
	if probe.Err != "" {
		pool = nil
	}
	sel := mappack.SelectMaps(pool, extracted, on, off)
	out := MapChoices{CS2Dir: cs2Dir, Found: cs2Dir != "", Err: probe.Err, Maps: []MapChoice{}}
	for _, o := range probe.Offered {
		c := MapChoice{
			Name:       o.Name,
			ActiveDuty: o.ActiveDuty,
			Group:      o.Group,
			GroupType:  o.GroupType,
			Offered:    o.Offered,
			Extracted:  slices.Contains(extracted, o.Name),
			Selected:   slices.Contains(sel, o.Name),
		}
		if c.Selected {
			out.Selected++
		}
		out.Maps = append(out.Maps, c)
	}
	return out
}

// setMapsSelected records the user's choice for each named map and returns
// nothing else. The default state is the pool plus the maps on disk
// (mappack.DefaultMapSet); a choice at that state leaves no delta. The pool is
// read once for the whole batch. Every name is checked before anything saves.
func setMapsSelected(cs2Dir string, names []string, selected bool, kvs *kvstore.KVStoreService) error {
	for _, name := range names {
		if !mappack.IsMapName(name) {
			return fmt.Errorf("%q is not a map name", name)
		}
	}
	if kvs == nil {
		return fmt.Errorf("the map selection could not be saved (no settings store)")
	}
	extracted := rememberedMaps(data.MapsDir(), data.RenderGeometryDir())
	defaults := nameSet(mappack.DefaultMapSet(mappack.ActiveDutyPool(cs2Dir), extracted))
	on, off := savedMapDeltas(kvs)
	for _, name := range names {
		on, off = mappack.ToggleMapDelta(on, off, defaults[name], name, selected)
	}
	if err := kvs.Set(prefsMapsOnKey, on); err != nil {
		return err
	}
	return kvs.Set(prefsMapsOffKey, off)
}

// libraryMapNames returns a function that lists the distinct map names of the
// library's matches (a workshop header's "workshop/<id>/" prefix is dropped).
// A failed read is an empty list: the list then offers the maps on disk only.
func libraryMapNames(st *store.Store) func() []string {
	return func() []string {
		if st == nil {
			return nil
		}
		rows, err := st.MatchesByMap()
		if err != nil {
			return nil
		}
		set := map[string]bool{}
		for _, r := range rows {
			name := r.Map
			if i := strings.LastIndex(name, "/"); i >= 0 {
				name = name[i+1:]
			}
			set[name] = true
		}
		return sortedKeys(set)
	}
}

// sortedKeys returns the keys of a set, sorted.
func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// savedMapDeltasHeadless reads the saved map deltas for a headless run (the
// CLI has no GUI service): it loads the prefs file the app writes. A missing
// or unreadable file has no deltas, so the run uses the default selection.
func savedMapDeltasHeadless() (on, off []string) {
	kvs := kvstore.NewWithConfig(&kvstore.Config{Filename: prefsFilename()})
	if err := kvs.Load(); err != nil {
		return nil, nil
	}
	return savedMapDeltas(kvs)
}

// nameSet turns a name list into a set.
func nameSet(names []string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}
