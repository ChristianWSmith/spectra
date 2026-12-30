package commseg

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// Source is where the CommSegments step reads its inputs: the matches directory, under
// which each match's analysis sidecar lives. A match whose analysis file is missing or
// unreadable fails its run (asidecar.Unreadable, the re-import error), as the encounter
// build fails it.
type Source struct {
	MatchesDir string
}

// Step runs the CommSegments derivation for one match when its stamp is stale, and reports
// whether a run happened. Callers hold the compute slot. A current match is left alone.
func Step(st *store.Store, matchID int64, src Source) (bool, error) {
	stale, err := Stale(st, matchID)
	if err != nil {
		return false, err
	}
	if !stale {
		return false, nil
	}
	return true, Run(st, matchID, src)
}

// Stale reports whether the match's CommSegments stamp is not the fingerprint a run would
// write now. A missing stamp is stale. The fingerprint covers the silence threshold, so a
// threshold change makes every match stale.
func Stale(st *store.Store, matchID int64) (bool, error) {
	want, err := analytics.CommSegmentsFingerprint()
	if err != nil {
		return false, err
	}
	got, ok, err := st.DerivationStamp(matchID, store.CommSegmentsDerivation)
	if err != nil {
		return false, err
	}
	return !ok || got != want, nil
}

// Run builds and stores one match's talk segments unconditionally, with the stamp, in one
// transaction (store.WriteDerivation). Only a present match reads its analysis sidecar: an
// absent or unknown match has no voice facts to read, so it writes zero rows and the stamp,
// and is not left permanently stale.
func Run(st *store.Store, matchID int64, src Source) error {
	fp, err := analytics.CommSegmentsFingerprint()
	if err != nil {
		return fmt.Errorf("talk segments: %w", err)
	}
	v, err := st.MatchVoice(matchID)
	if err != nil {
		return fmt.Errorf("talk segments: %w", err)
	}
	var rows []models.CommSegment
	if v.Status == models.VoicePresent {
		rows, err = segmentsOf(st, matchID, src)
		if err != nil {
			return fmt.Errorf("talk segments: %w", err)
		}
	}
	return st.WriteDerivation(matchID, store.CommSegmentsDerivation, fp, rows, store.Stamped(store.ReplaceCommSegmentsTx))
}

// segmentsOf reads one match's voice facts and playing participants from its analysis
// sidecar and rounds from the store, then groups them. The playing participants are every
// SteamID the counted tick samples carry: the analysis sidecar keeps every playing
// participant, positioned or not.
func segmentsOf(st *store.Store, matchID int64, src Source) ([]models.CommSegment, error) {
	dir := filepath.Join(src.MatchesDir, strconv.FormatInt(matchID, 10))
	r, err := asidecar.Open(dir)
	if err != nil {
		return nil, readErr("analysis sidecar", err)
	}
	voice, err := r.Voice(math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, readErr("voice facts", err)
	}
	ticks, err := r.RawTicks(math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, readErr("tick samples", err)
	}
	players := make(map[uint64]bool)
	for _, tf := range ticks {
		for _, s := range tf.Samples {
			players[s.SteamID] = true
		}
	}
	infos, err := st.GetRoundInfos(matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the rounds: %w", err)
	}
	rounds := make([]models.Round, len(infos))
	for i, ri := range infos {
		rounds[i] = models.Round{MatchID: matchID, Number: ri.Number, StartTick: ri.StartTick}
	}
	segs, err := Group(voice, rounds, players, thresholds.VoiceSilenceTicks)
	if err != nil {
		return nil, err
	}
	return anchorsOf(st, matchID, segs, rounds, ticks)
}

// anchorsOf resolves the map's zone set and floor bands (the same inputs ZoneLinks uses) and
// sets each segment's anchor from the counted tick samples.
func anchorsOf(st *store.Store, matchID int64, segs []models.CommSegment, rounds []models.Round, ticks []asidecar.TickFrame) ([]models.CommSegment, error) {
	m, err := st.GetMatch(matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the match: %w", err)
	}
	zs, _, err := st.ActiveZoneSet(m.Map)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the zone set: %w", err)
	}
	var layers []zones.LayerBand
	if pack, ok, err := st.MapPack(m.Map); err != nil {
		return nil, fmt.Errorf("couldn't read the map pack: %w", err)
	} else if ok {
		if layers, err = zones.ParseLayerBands(pack.Layers); err != nil {
			return nil, fmt.Errorf("couldn't read the map pack layers: %w", err)
		}
	}
	return Anchor(segs, rounds, ticks, int(math.Round(m.TickRate)), zones.NewResolver(zs.Zones, layers), zs.Zones)
}

// readErr classifies an analysis read failure as the encounter build does: a missing or
// corrupt file is the re-import error, anything else is a plain read failure.
func readErr(part string, err error) error {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, asidecar.ErrCorrupt) {
		return asidecar.Unreadable(err)
	}
	return fmt.Errorf("couldn't read the %s: %w", part, err)
}
