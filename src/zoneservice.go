package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// eventZoneSetsChanged is THE zone-set change announcement: a write to a zone set or to a map's
// active choice — the zone-set editor's own saves, a re-extraction's rewritten extracted sets, a
// plugin's sets on install/enable/remove — emits it AFTER the write's transaction commits. The
// frontend listens in two places (lib/services.js flushes its read cache, lib/activezones.svelte.js drops
// the active-zone meta cache and re-reads its subscribers), so every zone consumer's next read —
// a subscriber's re-read or a view's re-mount — sees the new set, never fresh values under the old
// set's names. The name is a wire contract with those two listeners; nothing else may consume it
// as a data change of another family.
const eventZoneSetsChanged = "spectra:zone-sets-changed"

// ZoneSetsChangedEvent is the (empty) payload of spectra:zone-sets-changed: the announcement
// carries no data — the frontend re-reads whatever it holds.
type ZoneSetsChangedEvent struct{}

// appEmit adapts an app handle to the emit func every zone-set writer shares. A nil handle (a
// service constructed without one, as the package tests do) gives a nil emit, which
// announceZoneSetsChanged skips: a handle-less service never emits and never panics.
func appEmit(app *application.App) func(name string, payload any) {
	if app == nil {
		return nil
	}
	return func(name string, payload any) {
		app.Event.Emit(name, payload)
	}
}

// announceZoneSetsChanged emits spectra:zone-sets-changed through emit (nil = nothing to do).
// Call it AFTER the write's transaction has committed — never inside one — so a listener that
// re-reads cannot race the write it is announcing.
func announceZoneSetsChanged(emit func(name string, payload any)) {
	if emit == nil {
		return
	}
	emit(eventZoneSetsChanged, ZoneSetsChangedEvent{})
}

// ZoneService is the zone set surface: the named, per-map zone collections (store
// zone_sets) and each map's active choice. Extracted sets are read-only; the user copies one to
// edit it. The validation and the rules are the store's (store/zoneset_store.go).
type ZoneService struct {
	st *store.Store
	// emit is the spectra:zone-sets-changed emitter (see appEmit); nil in the package tests.
	emit func(name string, payload any)
}

// zoneOriginTokens is the canonical zone set origin vocabulary, in the order a subset filter word
// must spell it (the same word convention as the metric origin filter: "" all, "none", or a
// canonical comma-subset).
var zoneOriginTokens = []string{"extracted", "user", "plugin"}

// zoneOriginFilter parses an origin filter word. The result is nil for all origins (""), and empty
// (non-nil) for "none". Any other word must be a canonical subset, else the call is refused.
func zoneOriginFilter(word string) ([]string, error) {
	switch word {
	case "":
		return nil, nil
	case "none":
		return []string{}, nil
	}
	var out []string
	last := -1
	for _, tok := range strings.Split(word, ",") {
		rank := slices.Index(zoneOriginTokens, tok)
		if rank < 0 || rank <= last {
			return nil, fmt.Errorf("unknown zone set origin filter %q", word)
		}
		last = rank
		out = append(out, tok)
	}
	return out, nil
}

// ListZoneSets returns the zone set summaries (no zones) of one map, filtered by origin word
// (see zoneOriginFilter). mapName ” lists every map. Each summary says whether it is in use.
func (s *ZoneService) ListZoneSets(mapName, originFilter string) ([]models.ZoneSetSummary, error) {
	origins, err := zoneOriginFilter(originFilter)
	if err != nil {
		return nil, err
	}
	if origins != nil && len(origins) == 0 {
		return []models.ZoneSetSummary{}, nil
	}
	return s.st.ListZoneSetSummaries(mapName, origins)
}

// GetZoneSet returns one zone set with its zones.
func (s *ZoneService) GetZoneSet(id int64) (models.ZoneSet, error) {
	return s.st.GetZoneSet(id)
}

// SaveZoneSet creates a user zone set (id 0) or replaces an existing user set's name and zones.
// Every write wrapper below announces the change once its transaction has committed.
func (s *ZoneService) SaveZoneSet(set models.ZoneSet) (models.ZoneSet, error) {
	out, err := s.st.SaveUserZoneSet(set)
	if err != nil {
		return out, err
	}
	announceZoneSetsChanged(s.emit)
	return out, nil
}

// CopyZoneSet makes a user set named name from set id's zones (how an extracted or plugin set is
// edited).
func (s *ZoneService) CopyZoneSet(id int64, name string) (models.ZoneSet, error) {
	out, err := s.st.CopyZoneSet(id, name)
	if err != nil {
		return out, err
	}
	announceZoneSetsChanged(s.emit)
	return out, nil
}

// RestoreZoneSet drops an extracted set's edits, so the set reads its shipped zones again.
func (s *ZoneService) RestoreZoneSet(id int64) error {
	if err := s.st.RestoreExtractedZoneSet(id); err != nil {
		return err
	}
	announceZoneSetsChanged(s.emit)
	return nil
}

// DeleteZoneSet removes a user zone set. A map that used it falls back to its extracted set.
func (s *ZoneService) DeleteZoneSet(id int64) error {
	if err := s.st.DeleteZoneSet(id); err != nil {
		return err
	}
	announceZoneSetsChanged(s.emit)
	return nil
}

// SetActiveZoneSet makes set id the map's zone set ("use as my zone set").
func (s *ZoneService) SetActiveZoneSet(mapName string, id int64) error {
	if err := s.st.SetActiveZoneSet(mapName, id); err != nil {
		return err
	}
	announceZoneSetsChanged(s.emit)
	return nil
}

// ClearActiveZoneSet drops the map's choice: the map uses its extracted set again.
func (s *ZoneService) ClearActiveZoneSet(mapName string) error {
	if err := s.st.ClearActiveZoneSet(mapName); err != nil {
		return err
	}
	announceZoneSetsChanged(s.emit)
	return nil
}

// GetActiveZoneSet returns the map's active zone set with its zones; ok is false when the map has
// none (no choice and no extracted set).
func (s *ZoneService) GetActiveZoneSet(mapName string) (models.ZoneSet, bool, error) {
	return s.st.ActiveZoneSet(mapName)
}
