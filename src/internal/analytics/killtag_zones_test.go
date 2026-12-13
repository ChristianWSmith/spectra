package analytics

// Kill-tag zone cells against the ACTIVE zone set (store.GetKillTags): the read
// refreshes the match's linkages FIRST through the store's seam — wired here
// exactly as main's wireZoneLinkRefresh wires it — so a zone-set rename or
// redraw reaches the cells on the NEXT read. Both halves of the pipeline
// standard are pinned here:
//
//   - LAZY (the read-gate spelling): a zone-set write MARKS only (zoneSetChanged
//     drops the map's stale fingerprints, it never re-links — the mark itself is
//     pinned across the zone-set write paths in zoneset_store_test.go), and the
//     read probes exactly the match it is bound to (EnsureZoneLinks' fingerprint
//     compare), re-deriving nothing while the fingerprint matches.
//   - ZERO UNDER-INVALIDATION: an effective set change drops the fingerprint
//     (asserted) and the next read serves the new labels — breaking either the
//     mark or the read's refresh fails TestKillTagsServeTheActiveZoneSet.
//   - ZERO OVER-INVALIDATION: a write that cannot alter labels (a
//     content-identical re-extraction, an unselected set saved, another map's
//     set moved) re-derives nothing — proven with the sentinel rows of
//     zonelinks_test's fresh-fingerprint marker: rows that a re-derivation would
//     replace, under a fingerprint a correct probe must keep.
//
// The frontend half (the kept-mounted Combat panel re-reading on zoneEpoch) is
// the throw log's rule in Utility.svelte, not a store concern.

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// zoneLinkProbe is the counting seam: main's wireZoneLinkRefresh composition
// (analytics.EnsureZoneLinks behind store.SetZoneLinkRefresh) with every probe
// recorded. One entry is one match the refresh was asked to check — a read
// contributes exactly its requested match, a zone-set write contributes none.
type zoneLinkProbe struct {
	st  *store.Store
	ids []int64
}

// wireCountingZoneLinks installs the seam the app installs, counting probes.
func wireCountingZoneLinks(st *store.Store) *zoneLinkProbe {
	p := &zoneLinkProbe{st: st}
	st.SetZoneLinkRefresh(func(id int64) error {
		p.ids = append(p.ids, id)
		_, err := EnsureZoneLinks(p.st, id)
		return err
	})
	return p
}

// wantProbes asserts the probes since the last call — the exact match ids the
// refresh checked, in order — then resets the count. An empty want is the
// lazy-pipeline assertion: nothing ran ahead of any read.
func (p *zoneLinkProbe) wantProbes(t *testing.T, want ...int64) {
	t.Helper()
	if len(p.ids) != len(want) {
		t.Fatalf("zone-link probes = %v, want %v", p.ids, want)
	}
	for i := range want {
		if p.ids[i] != want[i] {
			t.Fatalf("zone-link probes = %v, want %v", p.ids, want)
		}
	}
	p.ids = nil
}

// seedLinkedKillTags is the fixture both tests start from: the one-kill match
// (X kills A, both parties' points in zoneLinkSquares), analyzed so its kill
// tags and linkages exist, then linked against the squares now in force.
func seedLinkedKillTags(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st, id := seedZoneLinkMatch(t)
	if err := Compute(st, id, stampCfg()); err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if _, err := st.UpsertExtractedZoneSet("de_cache", zoneLinkSquares()); err != nil {
		t.Fatalf("UpsertExtractedZoneSet: %v", err)
	}
	EnsureOrFatal(t, st, id)
	return st, id
}

// assertKillTagZones asserts every returned tag's zone pair. The fixture's
// tags all describe the one kill, so they must all agree; an empty result is a
// fixture failure (the kill must be tagged), never an acceptable answer.
func assertKillTagZones(t *testing.T, tags []models.KillTag, killerZone, victimZone string) {
	t.Helper()
	if len(tags) == 0 {
		t.Fatalf("GetKillTags returned no rows; the fixture's kill must be tagged")
	}
	for _, tg := range tags {
		if tg.KillerZone != killerZone || tg.VictimZone != victimZone {
			t.Errorf("kill tag seq %d zones = (%q, %q), want (%q, %q)",
				tg.Seq, tg.KillerZone, tg.VictimZone, killerZone, victimZone)
		}
	}
}

// TestKillTagsServeTheActiveZoneSet pins the under-invalidation direction: a
// zone-set write marks (drops the fingerprint) and stops — no re-link runs
// ahead — and the NEXT GetKillTags read probes its one match, re-derives, and
// serves the active set's labels. Breaking the read's refresh (the probe half)
// leaves the old labels; breaking zoneSetChanged's fingerprint delete (the mark
// half) fails the mark assertion — the mutation each half exists for.
func TestKillTagsServeTheActiveZoneSet(t *testing.T) {
	st, id := seedZoneLinkMatch(t)
	if err := Compute(st, id, stampCfg()); err != nil {
		t.Fatalf("Compute: %v", err)
	}
	probes := wireCountingZoneLinks(st)

	// No zone set exists yet: the stored linkages are the honest unknown, and
	// the read serves them as stored — the probe finds the fingerprint fresh.
	tags, _, err := st.GetKillTags(id, "")
	if err != nil {
		t.Fatalf("GetKillTags (no set): %v", err)
	}
	assertKillTagZones(t, tags, "", "")
	probes.wantProbes(t, id) // one probe, the one match this read is bound to

	// The zone-set write MARKS only: it drops the map's stale fingerprints
	// (zoneSetChanged's fingerprint delete — the mark this test pins beside the
	// read) and re-links nothing.
	if _, err := st.UpsertExtractedZoneSet("de_cache", zoneLinkSquares()); err != nil {
		t.Fatalf("UpsertExtractedZoneSet: %v", err)
	}
	probes.wantProbes(t) // lazy: the write re-derived nothing
	if rec, ok, err := st.DerivationStamp(id, "ZoneLinks"); err != nil || !ok || rec == liveLinksFP(t, st, id) {
		t.Fatalf("fingerprint after the zone-set write = (%q, ok %v, err %v); want present and stale (the live fingerprint moved)", rec, ok, err)
	}

	// The next read re-links the requested match against the set in force and
	// serves its labels: X stood at 200,200 (Beta), A fell at 10,10 (Alpha).
	tags, _, err = st.GetKillTags(id, "")
	if err != nil {
		t.Fatalf("GetKillTags (active set): %v", err)
	}
	assertKillTagZones(t, tags, "Beta", "Alpha")
	probes.wantProbes(t, id) // exactly the requested match — no library-wide sweep
}

// seedSentinelKillTags is the over-invalidation fixture: a linked match whose
// event_zones rows carry SENTINEL labels under the CURRENT fingerprint. Any
// re-derivation replaces the sentinels with the set's real labels, so a
// sentinel that survives a write-plus-read proves nothing re-derived (the
// marker technique of zonelinks_test's fresh-fingerprint pin); a fingerprint
// the write drops fails the mark assertion beside it. The fixture's own link
// runs are counted out.
func seedSentinelKillTags(t *testing.T) (*store.Store, int64, *zoneLinkProbe) {
	t.Helper()
	st, id := seedLinkedKillTags(t)
	probes := wireCountingZoneLinks(st)
	hash := liveLinksFP(t, st, id)
	sentinel := []models.EventZone{
		{Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleAttacker, Zone: "sentinel-killer", ZoneKey: 0},
		{Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleVictim, Zone: "sentinel-victim", ZoneKey: 0},
	}
	if err := st.ReplaceEventZones(id, sentinel, hash); err != nil {
		t.Fatalf("ReplaceEventZones (sentinel): %v", err)
	}
	probes.wantProbes(t)
	return st, id, probes
}

// TestKillTagsSkipReLinkWhenNothingChanged pins the over-invalidation
// direction: three zone-set writes that CANNOT alter this match's labels leave
// its fingerprint standing and its rows untouched — the read probes once (the
// requested match) and serves the stored rows verbatim. A write hook that
// invalidates on a content-identical or definition-only change, a delete
// scoped wider than its map, or a probe that re-derives on a matching
// fingerprint each replace a sentinel (or drop the fingerprint) and fail.
func TestKillTagsSkipReLinkWhenNothingChanged(t *testing.T) {
	// readSentinel asserts the read served the stored rows with one probe.
	readSentinel := func(t *testing.T, st *store.Store, id int64, probes *zoneLinkProbe) {
		t.Helper()
		tags, _, err := st.GetKillTags(id, "")
		if err != nil {
			t.Fatalf("GetKillTags: %v", err)
		}
		assertKillTagZones(t, tags, "sentinel-killer", "sentinel-victim")
		probes.wantProbes(t, id)
	}
	// fingerprintIntact asserts the write's mark left this match's record alone.
	fingerprintIntact := func(t *testing.T, st *store.Store, id int64) {
		t.Helper()
		if rec, ok, err := st.DerivationStamp(id, "ZoneLinks"); err != nil || !ok || rec != liveLinksFP(t, st, id) {
			t.Fatalf("fingerprint after a label-preserving write = (%q, ok %v, err %v); want intact", rec, ok, err)
		}
	}

	t.Run("a content-identical re-extraction", func(t *testing.T) {
		st, id, probes := seedSentinelKillTags(t)
		// The same zones again: both hashes compare equal (timestamps live
		// outside them), so zoneSetChanged must do nothing at all.
		if _, err := st.UpsertExtractedZoneSet("de_cache", zoneLinkSquares()); err != nil {
			t.Fatalf("UpsertExtractedZoneSet: %v", err)
		}
		probes.wantProbes(t)
		fingerprintIntact(t, st, id)
		readSentinel(t, st, id, probes)
	})

	t.Run("an unselected set saved on the same map", func(t *testing.T) {
		st, id, probes := seedSentinelKillTags(t)
		// A definition-only change: a set the map does not resolve against —
		// the extracted set stays the fallback with no selection — so no
		// reader's effective set moved and nothing may re-link.
		if _, err := st.SaveUserZoneSet(models.ZoneSet{
			Name: "unselected", Map: "de_cache",
			Zones: []models.Zone{{Name: "wide", Label: "Wide",
				Polygon: [][2]float64{{0, 0}, {9000, 0}, {9000, 9000}, {0, 9000}}}},
		}); err != nil {
			t.Fatalf("SaveUserZoneSet: %v", err)
		}
		probes.wantProbes(t)
		fingerprintIntact(t, st, id)
		readSentinel(t, st, id, probes)
	})

	t.Run("another map's set moved", func(t *testing.T) {
		st, id, probes := seedSentinelKillTags(t)
		// An effective change — but on de_mirage: zoneSetChanged's fingerprint
		// delete is scoped to the changed map's matches, so this match's record
		// stands (an unscoped delete would drop it: de_cache's hash differs).
		set, err := st.SaveUserZoneSet(models.ZoneSet{
			Name: "mirage-zones", Map: "de_mirage",
			Zones: []models.Zone{{Name: "palace", Label: "Palace",
				Polygon: [][2]float64{{1, 1}, {2, 1}, {2, 2}, {1, 2}}}},
		})
		if err != nil {
			t.Fatalf("SaveUserZoneSet: %v", err)
		}
		if err := st.SetActiveZoneSet("de_mirage", set.ID); err != nil {
			t.Fatalf("SetActiveZoneSet: %v", err)
		}
		probes.wantProbes(t)
		fingerprintIntact(t, st, id)
		readSentinel(t, st, id, probes)
	})
}
