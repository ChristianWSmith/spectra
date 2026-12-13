package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/floorlearn"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The replay ANALYSIS producer (SIDECAR-PLAN S5). It is the one writer of
// analysis.json and of meta.json's analysis block. Replay never reads the
// database; it reads the stream these functions write.
//
// Lifecycle (per match):
//   - MarkAnalysisPending: an analysis run for the match starts (or the match's
//     stream fingerprint no longer matches the live rules, see
//     ReconcileAnalysisStreams). Atomic meta rewrite, state "pending".
//   - PublishAnalysis: after the run's DB commits. Writes analysis.json
//     (tmp+rename), then meta state "current" with the fingerprint it was built
//     from. A crash between the two leaves "pending" (honest), recovered by the
//     next publish.
//
// The fingerprint is the match's live derivation fingerprints of the rules the
// stream reads (KillCredit, DeathDrops, EncounterBuild at the match's tick
// rate) plus the map's floor file hash. It changes when a rule that feeds the
// stream changes, and that is what makes a stored stream stale.

// analysisFingerprintDerivations are the derivations whose output the stream carries.
var analysisFingerprintDerivations = []string{"KillCredit", "DeathDrops", store.EncounterBuildDerivation}

// matchesDirFunc is the matches directory the producer writes under
// (data.MatchesDir in the app; a test points it at a temporary directory).
var matchesDirFunc = data.MatchesDir

// analysisStreamDir is the match's sidecar directory.
func analysisStreamDir(matchID int64) string {
	return filepath.Join(matchesDirFunc(), strconv.FormatInt(matchID, 10))
}

// renderDirFunc is the render-geometry directory the floor files live in.
var renderDirFunc = data.RenderGeometryDir

// floorFileHash is the SHA-256 of the map's learned floor file ("" when none).
func floorFileHash(mapName string) (string, error) {
	_, hash, err := floorlearn.LoadFloors(floorlearn.FloorsPath(renderDirFunc(), mapName))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return hash, err
}

// fingerprintFrom hashes the stream's inputs: the derivation fingerprints of
// the match's rate and the map's floor file hash.
func fingerprintFrom(fps map[string]string, floorHash string) string {
	h := sha256.New()
	for _, name := range analysisFingerprintDerivations {
		_, _ = fmt.Fprintf(h, "%s=%s\n", name, fps[name])
	}
	_, _ = fmt.Fprintf(h, "floors=%s\n", floorHash)
	return hex.EncodeToString(h.Sum(nil))
}

// analysisFingerprintsByRate is the live derivation fingerprint map per tick
// rate, computed once per rate (the reconcile pass reuses it for every match).
type analysisFingerprintsByRate map[float64]map[string]string

// of is the live derivation fingerprint map of one tick rate.
func (c analysisFingerprintsByRate) of(st *store.Store, rate float64) (map[string]string, error) {
	if fps, ok := c[rate]; ok {
		return fps, nil
	}
	in, err := st.GetAnalysisInput()
	if err != nil {
		return nil, err
	}
	fps, err := analytics.Fingerprints(analytics.ConfigFrom(in.Config, in.Buy, rate), "")
	if err != nil {
		return nil, err
	}
	c[rate] = fps
	return fps, nil
}

// AnalysisFingerprint is the live fingerprint of one match's stream.
func AnalysisFingerprint(st *store.Store, matchID int64) (string, error) {
	m, err := st.GetMatch(matchID)
	if err != nil {
		return "", fmt.Errorf("couldn't load the match: %w", err)
	}
	c := analysisFingerprintsByRate{}
	fps, err := c.of(st, m.TickRate)
	if err != nil {
		return "", err
	}
	floorHash, err := floorFileHash(m.Map)
	if err != nil {
		return "", fmt.Errorf("couldn't read the floor file: %w", err)
	}
	return fingerprintFrom(fps, floorHash), nil
}

// MarkAnalysisPending records that a match's analysis stream is not current.
// A match with no sidecar is skipped (nothing to mark).
func MarkAnalysisPending(matchID int64) error {
	err := sidecar.SetAnalysisState(analysisStreamDir(matchID), sidecar.AnalysisState{State: sidecar.AnalysisPending})
	if errors.Is(err, sidecar.ErrNoSidecar) {
		return nil
	}
	return err
}

// PublishAnalysis builds the match's analysis stream from the store (after the
// analysis DB commits) and publishes it: analysis.json first, then the meta
// state "current" with the fingerprint. A match with no sidecar is skipped.
func PublishAnalysis(st *store.Store, matchID int64) error {
	dir := analysisStreamDir(matchID)
	if _, err := os.Stat(filepath.Join(dir, sidecar.MetaName)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	doc, err := BuildAnalysisDoc(st, matchID)
	if err != nil {
		return err
	}
	raw, err := sidecar.EncodeAnalysis(doc)
	if err != nil {
		return err
	}
	if err := sidecar.WriteAnalysisFile(dir, raw); err != nil {
		return err
	}
	return sidecar.SetAnalysisState(dir, sidecar.AnalysisState{State: sidecar.AnalysisCurrent, Fingerprint: doc.Fingerprint})
}

// buildAnalysisDoc reads the analysis results the replay shows from the store.
// The store reads are the oracle: the golden test compares the written stream
// against them.
func buildAnalysisDoc(st *store.Store, m *models.Match, fp string) (sidecar.AnalysisDoc, error) {
	doc := sidecar.AnalysisDoc{Fingerprint: fp}
	rows, err := st.GetEvents(models.EventFilter{MatchID: m.ID, Kinds: []string{models.EventKill, models.EventWeaponDrop}, Limit: store.MaxEventLimit})
	if err != nil {
		return doc, fmt.Errorf("couldn't read the kill rows: %w", err)
	}
	var dropIDs []int64
	for _, r := range rows {
		switch r.Kind {
		case models.EventKill:
			doc.Kills = append(doc.Kills, sidecar.AnalysisKill{
				Seq: r.Seq, CountsAsKill: r.CountsAsKill, TeamKill: r.TeamKill,
				CountsAsDeath: r.CountsAsDeath, IsLeaverSelfKill: r.IsLeaverSelfKill,
				AssistKind: r.AssistKind, ThroughSmoke: r.ThroughSmoke,
				AttackerBlind: r.AttackerBlind, AssistedFlash: r.AssistedFlash,
			})
		case models.EventWeaponDrop:
			dropIDs = append(dropIDs, r.ID)
		}
	}
	if len(dropIDs) > 0 {
		details, err := st.GetEventDetails(dropIDs)
		if err != nil {
			return doc, fmt.Errorf("couldn't read the drop payloads: %w", err)
		}
		byID := make(map[int64]models.EventDetail, len(details))
		for _, d := range details {
			byID[d.ID] = d
		}
		for _, r := range rows {
			if r.Kind != models.EventWeaponDrop {
				continue
			}
			payload := dropPayloadOf(byID[r.ID].DetailJSON)
			doc.Drops = append(doc.Drops, sidecar.AnalysisDrop{
				Seq: r.Seq, Sub: payload.sub, ID: r.ID, Tick: r.Tick, Round: r.Round,
				Attacker: r.Attacker, AttackerName: r.AttackerName, Weapon: r.Weapon,
				PostMatch: r.PostMatch, PosX: r.PosX, PosY: r.PosY, PosZ: r.PosZ,
				Cat: payload.cat, Mag: payload.mag, Reserve: payload.reserve,
			})
		}
	}
	windows, err := st.ListEnemyVisibility(m.ID, 0)
	if err != nil {
		return doc, fmt.Errorf("couldn't read the encounter windows: %w", err)
	}
	for _, w := range windows {
		doc.Windows = append(doc.Windows, sidecar.AnalysisWindow{
			SteamID: w.SteamID, Round: w.Round, StartTick: w.StartTick, EndTick: w.EndTick,
		})
	}
	floors, err := floorsDocument(st, m.Map)
	if err != nil {
		return doc, err
	}
	doc.Floors = floors
	return doc, nil
}

// dropPayload is a drop's detail as the replay reads it: the category, the
// (sub-order) and the gun's magazine and reserve.
type dropPayload struct {
	cat     string
	sub     int
	mag     *int
	reserve *int
}

// dropPayloadOf parses a death-drop detail the way the replay did
// (world.js dropPayload): cat is a string, mag and reserve integers or null.
// The sub order is gun 1, util 2, kit 3 (death_drops order).
func dropPayloadOf(detail string) dropPayload {
	var p map[string]any
	out := dropPayload{sub: 3}
	if detail == "" || json.Unmarshal([]byte(detail), &p) != nil {
		return out
	}
	if s, ok := p["cat"].(string); ok {
		out.cat = s
	}
	switch out.cat {
	case "gun":
		out.sub = 1
	case "util":
		out.sub = 2
	}
	out.mag = intField(p["mag"])
	out.reserve = intField(p["reserve"])
	return out
}

// intField is a JSON number as an int, nil for anything that is not a whole number.
func intField(v any) *int {
	f, ok := v.(float64)
	if !ok || f != float64(int(f)) {
		return nil
	}
	n := int(f)
	return &n
}

// floorsDocument is the map's elevation document as /api/elevation serves it:
// nil when the map has no floor file.
func floorsDocument(st *store.Store, mapName string) (json.RawMessage, error) {
	f, hash, err := floorlearn.LoadFloors(floorlearn.FloorsPath(renderDirFunc(), mapName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't read the floor file: %w", err)
	}
	spots, err := st.FloorSpots(mapName)
	if err != nil {
		return nil, err
	}
	doc, err := floorCache.Elevation(mapName, f, hash, spots)
	if err != nil {
		return nil, fmt.Errorf("couldn't build the floors: %w", err)
	}
	return doc, nil
}

// floorCache keeps each map's elevation document for the producer (the same
// cache shape /api/elevation uses).
var floorCache floorlearn.Cache

// RepublishMapFloors republishes the analysis stream of every ready match on
// mapName, after the map's floor spots or floor file changed. Each match is
// marked pending first, so a failed publish leaves it honestly pending.
func RepublishMapFloors(st *store.Store, mapName string) error {
	ready, err := st.ReadyMatchMaps()
	if err != nil {
		return err
	}
	for _, m := range ready {
		if m.Map != mapName {
			continue
		}
		if err := MarkAnalysisPending(m.ID); err != nil {
			return err
		}
		if err := PublishAnalysis(st, m.ID); err != nil {
			return err
		}
	}
	return nil
}

// ReconcileAnalysisStreams re-marks pending every ready match whose stream is
// not current under the live fingerprints: a stream absent or pending, or built
// from fingerprints the rules no longer have. Run at startup and after the
// fingerprints are published. A match with no sidecar is skipped.
func ReconcileAnalysisStreams(st *store.Store) error {
	ready, err := st.ReadyMatchMaps()
	if err != nil {
		return err
	}
	c := analysisFingerprintsByRate{}
	floorHashes := map[string]string{}
	for _, m := range ready {
		dir := analysisStreamDir(m.ID)
		meta, err := sidecar.ReadMeta(dir)
		if errors.Is(err, sidecar.ErrNoSidecar) {
			continue
		}
		if err != nil {
			return err
		}
		mt, err := st.GetMatch(m.ID)
		if err != nil {
			return fmt.Errorf("couldn't load the match: %w", err)
		}
		fps, err := c.of(st, mt.TickRate)
		if err != nil {
			return err
		}
		fh, ok := floorHashes[m.Map]
		if !ok {
			fh, err = floorFileHash(m.Map)
			if err != nil {
				return fmt.Errorf("couldn't read the floor file: %w", err)
			}
			floorHashes[m.Map] = fh
		}
		live := fingerprintFrom(fps, fh)
		if meta.Analysis != nil && meta.Analysis.State == sidecar.AnalysisCurrent && meta.Analysis.Fingerprint == live {
			continue
		}
		if meta.Analysis != nil && meta.Analysis.State == sidecar.AnalysisPending {
			continue
		}
		if err := sidecar.SetAnalysisState(dir, sidecar.AnalysisState{State: sidecar.AnalysisPending}); err != nil {
			return err
		}
	}
	return nil
}

// BuildAnalysisDoc is the producer's read of one match's analysis document,
// exported for the golden equivalence test (the stream's input, before encoding).
func BuildAnalysisDoc(st *store.Store, matchID int64) (sidecar.AnalysisDoc, error) {
	m, err := st.GetMatch(matchID)
	if err != nil {
		return sidecar.AnalysisDoc{}, fmt.Errorf("couldn't load the match: %w", err)
	}
	fp, err := AnalysisFingerprint(st, matchID)
	if err != nil {
		return sidecar.AnalysisDoc{}, err
	}
	return buildAnalysisDoc(st, m, fp)
}
