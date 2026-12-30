package encbuild

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// EncounterGeometry leases the sight-line occluder for one map and its door
// pose timeline. It is encounter.GeometryCache.WindowOccluder's shape: the
// release func is deferred by the caller straight after a successful call.
type EncounterGeometry func(mapName string, doors []encounter.DoorTrack) (encounter.Occluder, func(), error)

// EncounterSource is where the EncounterBuild derivation reads its inputs: the
// matches directory (each match's analysis sidecar lives under it) and the
// render geometry. A match with no analysis sidecar, or a map with no
// geometry, is an analysis FAILURE for that match: the build never skips
// windows silently.
type EncounterSource struct {
	MatchesDir string
	Geometry   EncounterGeometry
	// MapHash is the content hash of a map's render and door geometry
	// (encounter.GeometryCache.ContentHash). The EncounterBuild stamp folds it in,
	// so a re-exported map's matches are stale. Nil fails the build.
	MapHash func(mapName string) (string, error)
}

// ErrNoEncounterGeometry is the failure of a build with no geometry wired.
var ErrNoEncounterGeometry = errors.New("encounter build: no render geometry is wired")

// EncounterBuildStep runs the EncounterBuild derivation for one match when its
// stamp is stale: it builds the windows from the analysis sidecar and the
// database facts, then writes the rows and the stamp in ONE transaction
// (store.WriteDerivation). A current match is left alone. built reports
// whether a build ran. Callers hold the compute slot; a caller that may
// build leases render geometry, so it takes ONE work token BEFORE the
// slot — the resource-lease rule: every run that leases external
// resources takes its token before the compute lock, and token-before-slot
// is the lock order either way (see the recompute runner,
// runJob.visibility).
// DATA-BOUNDARY-EXCEPTION-3 — Encounter windows are built in analysis from the analysis sidecar + leased render geometry — architectural placement, not an import violation; declared in PRODUCT.md §classes.
func EncounterBuildStep(st *store.Store, matchID int64, src EncounterSource) (built bool, err error) {
	stale, err := Stale(st, matchID, src)
	if err != nil {
		return false, err
	}
	if !stale {
		return false, nil
	}
	return true, EncounterBuildRun(st, matchID, src)
}

// EncounterBuildRun builds and stores one match's encounter windows
// unconditionally (EncounterBuildStep's body, also the import's path).
func EncounterBuildRun(st *store.Store, matchID int64, src EncounterSource) error {
	// The build reads events.round (shots, smoke and HE rows, the tick speed), so the
	// RoundAttribution derivation runs first (the EncounterBuild fingerprint names it
	// upstream).
	if err := analytics.AttributeRounds(st, matchID); err != nil {
		return fmt.Errorf("encounter build: %w", err)
	}
	// ... and its write must have landed before those reads run: the table
	// fence waits for the attribution op but never fails on it, so a lost
	// attribution would leave the build on unattributed rounds and stamp
	// the windows fresh over them (plan §4.4).
	if err := st.FenceDerivations(context.Background(), matchID, "RoundAttribution"); err != nil {
		return fmt.Errorf("encounter build: %w", err)
	}
	// The geometry hash is read before the build, so the stamp names the geometry
	// the rows were built against (a re-export during the build leaves a stale stamp).
	mapName, geo, err := mapHashOf(st, matchID, src)
	if err != nil {
		return fmt.Errorf("encounter build: %w", err)
	}
	// The stamp below embeds geo, and stampCurrentSQL joins it against the
	// PUBLISHED map_geometry_hashes row: a lost publish would leave the
	// stamp claiming a hash the database does not hold (plan §4.4), so the
	// publish is fenced here — a dropped one stops the build exactly as
	// the publish's own failure does.
	if err := st.FenceMapGeometryHash(context.Background(), mapName); err != nil {
		return fmt.Errorf("encounter build: %w", err)
	}
	res, err := BuildEncounters(st, matchID, src)
	if err != nil {
		return fmt.Errorf("encounter build: %w", err)
	}
	stamp, err := analytics.EncounterBuildStamp(res.Rule, geo)
	if err != nil {
		return fmt.Errorf("encounter build: %w", err)
	}
	return st.WriteDerivation(matchID, store.EncounterBuildDerivation, stamp, res.Windows, store.Stamped(store.ReplaceEncounterWindowsTx))
}

// Stale reports whether the match's EncounterBuild stamp is not the stamp a build
// would write now: the live rule's fingerprint and the content hash of THIS
// match's map's geometry (analytics.EncounterBuildStamp). A missing stamp is
// stale. A map with no geometry, or no hash wired, is an error, not "current".
func Stale(st *store.Store, matchID int64, src EncounterSource) (bool, error) {
	// The expected stamp first: it reads the map's files and publishes the hash
	// (mapHashOf), so the SQL check below compares against the current hash.
	want, err := expectedStamp(st, matchID, src)
	if err != nil {
		return false, err
	}
	ruleStale, err := st.EncounterBuildStale(matchID)
	if err != nil || ruleStale {
		return ruleStale, err
	}
	got, ok, err := st.DerivationStamp(matchID, store.EncounterBuildDerivation)
	if err != nil {
		return false, err
	}
	return !ok || got != want, nil
}

// expectedStamp is the EncounterBuild stamp a build of matchID would write now.
func expectedStamp(st *store.Store, matchID int64, src EncounterSource) (string, error) {
	_, text, err := LiveRule(st)
	if err != nil {
		return "", err
	}
	_, geo, err := mapHashOf(st, matchID, src)
	if err != nil {
		return "", err
	}
	return analytics.EncounterBuildStamp(text, geo)
}

// mapHashOf is the content hash of the match's own map's geometry, with
// the map's name (the publish's coalescing key, which the run fences on
// before it stamps the hash into the encounter stamp).
func mapHashOf(st *store.Store, matchID int64, src EncounterSource) (string, string, error) {
	if src.MapHash == nil {
		return "", "", ErrNoEncounterGeometry
	}
	m, err := st.GetMatch(matchID)
	if err != nil {
		return "", "", fmt.Errorf("couldn't load the match: %w", err)
	}
	h, err := src.MapHash(m.Map)
	if err != nil {
		return "", "", fmt.Errorf("the render geometry is unavailable: %w", err)
	}
	// Publish it, so the SQL freshness check (store.stampCurrentSQL) sees the
	// map's current hash: a re-exported map's matches go stale for metrics too.
	if err := st.PublishMapGeometryHash(m.Map, h); err != nil {
		return "", "", err
	}
	return m.Map, h, nil
}

// BuildEncounters runs the encounter build rule for one match from its stored
// facts and returns the rows (nothing is written). The inputs are the analysis
// sidecar's frames, counted ticks, doors and smoke journals, and the match's
// rounds, events (shots, smoke rows, HE rows) and map.
func BuildEncounters(st *store.Store, matchID int64, src EncounterSource) (Result, error) {
	rule, text, err := LiveRule(st)
	if err != nil {
		return Result{}, err
	}
	res, err := buildWithRule(st, matchID, src, rule)
	if err != nil {
		return Result{}, err
	}
	res.Rule = text
	return res, nil
}

// LiveRule is the encounter build rule the stored visibility settings name, and
// its canonical text (the EncounterBuild fingerprint's input). A stored rule the
// build cannot run is an error here, before any write.
func LiveRule(st *store.Store) (Rule, string, error) {
	cfg, err := st.GetConfig()
	if err != nil {
		return Rule{}, "", fmt.Errorf("couldn't load the analysis settings: %w", err)
	}
	text := analytics.ConfigFrom(cfg, models.BuyRules{}, 0).EncounterRule
	m, tl, err := encounter.ParseRule(text)
	if err != nil {
		return Rule{}, "", fmt.Errorf("the visibility settings are invalid: %w", err)
	}
	return Rule{Method: m, Timeline: tl}, text, nil
}

// buildWithRule is BuildEncounters under an explicit rule.
func buildWithRule(st *store.Store, matchID int64, src EncounterSource, rule Rule) (Result, error) {
	if src.Geometry == nil {
		return Result{}, ErrNoEncounterGeometry
	}
	in, mapName, err := LoadInputs(st, matchID, src.MatchesDir)
	if err != nil {
		return Result{}, err
	}
	occ, release, err := src.Geometry(mapName, in.Doors)
	if err != nil {
		return Result{}, fmt.Errorf("the render geometry is unavailable: %w", err)
	}
	defer release()
	res, err := Build(in, occ, rule)
	if err == nil && res.Stats.EyeMissing > 0 {
		// The demo recorded no eye height for these alive samples: they take no part in the
		// sight test (no constant stands in), so the gap is logged with its count.
		slog.Warn("encbuild: alive samples without a recorded eye height take no part in the sight test", "match", matchID, "samples", res.Stats.EyeMissing)
	}
	return res, err
}

// preSidecarError is a match imported before the analysis sidecar existed: its
// build can never run, and the fix is a re-import (pre-release policy: no migration).
// It unwraps to the missing-file error, and its text is the user-facing message.
type preSidecarError struct{ cause error }

func (e *preSidecarError) Error() string {
	if errors.Is(e.cause, asidecar.ErrNoEyeColumn) {
		return "this match was imported before eye heights were recorded, so its encounter windows can't be built; re-import this match to fix it"
	}
	return "this match was imported before encounter analysis existed, so its encounter windows can't be built; re-import this match to fix it"
}

func (e *preSidecarError) Unwrap() error { return e.cause }

// LoadInputs reads one match's build inputs from its analysis sidecar under
// matchesDir and the store, and returns them with the match's map name. The
// geometry is not loaded here: the caller leases it for the map and doors.
func LoadInputs(st *store.Store, matchID int64, matchesDir string) (Inputs, string, error) {
	m, err := st.GetMatch(matchID)
	if err != nil {
		return Inputs{}, "", fmt.Errorf("couldn't load the match: %w", err)
	}
	dir := filepath.Join(matchesDir, strconv.FormatInt(matchID, 10))
	r, err := asidecar.Open(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, asidecar.ErrNoEyeColumn) {
			// A match imported before the analysis sidecar existed, or before its eye column,
			// has no usable sidecar and no migration path (pre-release policy: re-import).
			return Inputs{}, "", &preSidecarError{cause: err}
		}
		return Inputs{}, "", fmt.Errorf("couldn't read the analysis sidecar: %w", err)
	}
	frames, err := r.Frames(math.MinInt32, math.MaxInt32, nil)
	if err != nil {
		return Inputs{}, "", fmt.Errorf("couldn't read the frames: %w", err)
	}
	ticks, err := r.Ticks(math.MinInt32, math.MaxInt32)
	if err != nil {
		return Inputs{}, "", fmt.Errorf("couldn't read the tick samples: %w", err)
	}
	doors, journals, err := ruleFacts(r)
	if err != nil {
		return Inputs{}, "", err
	}
	rows, err := st.GetRoundInfos(matchID)
	if err != nil {
		return Inputs{}, "", fmt.Errorf("couldn't load the rounds: %w", err)
	}
	spans := make([]RoundSpan, len(rows))
	for i, ri := range rows {
		spans[i] = RoundSpan{Number: ri.Number, StartTick: ri.StartTick, EndTick: ri.EndTick}
	}
	evRows, err := st.GetEvents(models.EventFilter{MatchID: matchID, Limit: store.MaxEventLimit})
	if err != nil {
		return Inputs{}, "", fmt.Errorf("couldn't load the events: %w", err)
	}
	events := make([]models.Event, len(evRows))
	for i, er := range evRows {
		events[i] = models.EventFromRow(er)
	}
	generic, err := st.SmokeGenericEvents(matchID, "smokegrenade_detonate", "smokegrenade_expired")
	if err != nil {
		return Inputs{}, "", err
	}
	in := Inputs{
		Frames:   frames,
		Ticks:    ticks,
		Doors:    doors,
		Journals: journals,
		HE:       smokerule.HEBlasts(events),
		Shots:    ShotsOf(events),
		Kills:    KillsOf(events),
		Rounds:   RoundRangesOf(spans, m.DurationTicks),
		Smokes:   SmokeVolumesOf(events, generic),
		TickRate: m.TickRate,
	}
	return in, m.Map, nil
}

// ruleFacts reads the door and smoke facts from the analysis sidecar and applies
// the rules to them: the door state rule (doorrule.Derive) and the smoke pairing
// (smokerule.Pair). Both the encounter build and the replay stream read it.
func ruleFacts(r *asidecar.Reader) ([]encounter.DoorTrack, []smokerule.SmokeVoxRecord, error) {
	doorFacts, err := r.DoorFacts()
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't read the door facts: %w", err)
	}
	smokeFacts, err := r.SmokeFacts()
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't read the smoke facts: %w", err)
	}
	return doorrule.Derive(doorFacts), smokerule.Pair(smokeFacts.Gens, smokeFacts.Dets, smokeFacts.Exps), nil
}

// ReplayRuleFacts is the replay stream's view of one match's rule facts: the
// derived door tracks (pose runs with their destroyed and damaged spans) and the
// smoke journals with their resolved cell streams (smokerule.MaterializeSmokeVoxels
// over the match's HE blasts). It reads the analysis sidecar and the match's
// events; the same rules the encounter build applies.
func ReplayRuleFacts(st *store.Store, matchID int64, matchesDir string) ([]encounter.DoorTrack, []smokerule.SmokeVoxRecord, error) {
	dir := filepath.Join(matchesDir, strconv.FormatInt(matchID, 10))
	r, err := asidecar.Open(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't read the analysis sidecar: %w", err)
	}
	doors, journals, err := ruleFacts(r)
	if err != nil {
		return nil, nil, err
	}
	evRows, err := st.GetEvents(models.EventFilter{MatchID: matchID, Limit: store.MaxEventLimit})
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't load the events: %w", err)
	}
	events := make([]models.Event, len(evRows))
	for i, er := range evRows {
		events[i] = models.EventFromRow(er)
	}
	smokerule.MaterializeSmokeVoxels(journals, smokerule.HEBlasts(events))
	return doors, journals, nil
}
