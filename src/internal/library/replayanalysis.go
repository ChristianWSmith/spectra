package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/floorlearn"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/rules"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// The replay ANALYSIS producer (SIDECAR-PLAN S5). It is the one writer of
// analysis.json and of meta.json's analysis block. Replay never reads the
// database; it reads the stream these functions write.
//
// Lifecycle (per match):
//   - MarkAnalysisPending: an analysis run for the match starts (or the match's
//     stream fingerprint no longer matches the live rules, see
//     ReconcileAnalysisStreams). Atomic meta rewrite, state "pending".
//   - PublishAnalysis: after the run's DB commits. Rewrites the four
//     round-carrying documents (rows.json, events.json, sounds.json,
//     generic.json — RewriteReplayRounds, owner ruling 2026-12-14 — the
//     import wrote them with the observed rounds before analysis ran), then
//     writes analysis.json
//     (tmp+rename), then meta state "current" with the fingerprint it was built
//     from. A crash between the steps leaves "pending" (honest), recovered by
//     the next publish.
//
// The fingerprint (streamInputs.fingerprint) covers everything the stream's
// content depends on: the live fingerprints of the derivations whose rows the
// stream reads directly or through a declared upstream chain
// (analysisFingerprintDerivations), the match's tick rate, the
// kit rule's registry thresholds (analysisStreamThresholds), the map's floor
// file hash and FloorScan (floorlearn.ScanKey over that hash), the stream
// format version (sidecar.AnalysisStreamVersion) and the
// floor builder version (floorlearn.ElevationBuildVersion). It changes when any
// of them changes, and that is what makes a stored stream stale.

// analysisFingerprintDerivations are the derivations whose stored rows the stream
// reads — directly, or through a declared upstream chain. The direct reads are:
// KillCredit (the kill rows and ScoreKills), DamageCredit (ScoreDamages),
// DeathDrops (the drop rows and the kit evidence), EncounterBuild
// (ListEnemyVisibility), TeamSides (the round winner teams and the round
// team↔side rows of the teams block) and AliveCounts (the alive block).
// RoundAttribution is deliberately absent: buildKitStream, attachDropWindows
// and buildBombActions read events.round (its output), but its fingerprint
// already chains into KillCredit's (KillCredit declares it upstream, and a
// fingerprint hashes its upstreams), so adding it would churn every stream's
// fingerprint for no staleness gain.
// A new DIRECT read of a derivation's rows needs its name here; a derivation
// already reached through an upstream chain needs no entry.
var analysisFingerprintDerivations = []string{"KillCredit", "DamageCredit", "DeathDrops", store.EncounterBuildDerivation, "TeamSides", "AliveCounts"}

// analysisStreamThresholds are the thresholds registry entries the producer reads
// outside any derivation (the defuse-kit rule, buildKitStream → analytics.DefuseKits).
var analysisStreamThresholds = []string{"KIT_LAMBDA", "KIT_MATCH_MAX"}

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

// streamInputs is everything a match's stream content depends on, as its
// fingerprint hashes them.
type streamInputs struct {
	// Derivations are the live derivation fingerprints under the match's tick
	// rate, keyed by name (only analysisFingerprintDerivations are hashed).
	Derivations map[string]string
	// TickRate is the match's tick rate (the kit rule's time term reads it).
	TickRate float64
	// Thresholds are the analysisStreamThresholds registry values.
	Thresholds map[string]float64
	// FloorHash is the map's floor file hash ("" when none).
	FloorHash string
	// FloorScan is floorlearn.ScanKey of FloorHash ("" when none): the learned floors
	// depend on the learning version and parameters as well as the file, so the stream
	// republishes when any of them moves.
	FloorScan string
	// SmokeRule and DoorRule are smokerule.RuleVersion and doorrule.RuleVersion:
	// the smoke cells and the door spans are the rules' output over the raw facts.
	SmokeRule int
	DoorRule  int
	// StreamVersion is sidecar.AnalysisStreamVersion; FloorBuilderVersion is
	// floorlearn.ElevationBuildVersion. They are fields so a test can move them.
	StreamVersion       int
	FloorBuilderVersion int
}

// fingerprint is the sha256 of the canonical text of the inputs.
func (in streamInputs) fingerprint() string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "stream version %d\n", in.StreamVersion)
	_, _ = fmt.Fprintf(h, "floor builder version %d\n", in.FloorBuilderVersion)
	_, _ = fmt.Fprintf(h, "smoke rule version %d\n", in.SmokeRule)
	_, _ = fmt.Fprintf(h, "door rule version %d\n", in.DoorRule)
	_, _ = fmt.Fprintf(h, "tick_rate=%s\n", strconv.FormatFloat(in.TickRate, 'g', -1, 64))
	for _, name := range analysisFingerprintDerivations {
		_, _ = fmt.Fprintf(h, "%s=%s\n", name, in.Derivations[name])
	}
	for _, name := range analysisStreamThresholds {
		_, _ = fmt.Fprintf(h, "threshold %s=%s\n", name, strconv.FormatFloat(in.Thresholds[name], 'g', -1, 64))
	}
	_, _ = fmt.Fprintf(h, "floors=%s\n", in.FloorHash)
	_, _ = fmt.Fprintf(h, "floor scan=%s\n", in.FloorScan)
	return hex.EncodeToString(h.Sum(nil))
}

// analysisThresholds reads the analysisStreamThresholds values from the registry.
func analysisThresholds() (map[string]float64, error) {
	out := make(map[string]float64, len(analysisStreamThresholds))
	for _, name := range analysisStreamThresholds {
		found := false
		for _, e := range thresholds.All {
			if e.Name == name {
				out[name], found = e.Value, true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("threshold %q is not in the thresholds registry", name)
		}
	}
	return out, nil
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
	fps, err := analytics.Fingerprints(analytics.ConfigFrom(in.Config, in.Buy, rate))
	if err != nil {
		return nil, err
	}
	c[rate] = fps
	return fps, nil
}

// AnalysisFingerprint is the live fingerprint of one match's stream.
func AnalysisFingerprint(st *store.Store, matchID int64) (string, error) {
	return liveStreamFingerprint(st, analysisFingerprintsByRate{}, map[string]string{}, matchID)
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
// analysis DB commits) and publishes it: the attributed rounds of the four
// round-carrying documents first (RewriteReplayRounds — a published stream
// implies those documents are current too), then analysis.json, then the meta
// state "current" with the fingerprint. A match with no sidecar is skipped.
//
// File side-effect audit (write-back plan §4.7, case 3, the replay stream):
// every store read on this path (RewriteReplayRounds, BuildAnalysisDoc and
// the fingerprint/derivation reads behind them) goes through the store's
// fenced helpers (store/fenced.go), so it waits for the pending derivation
// ops it reads — kill credit, damage credit, drops, teams, round attribution
// — exactly as it waits for their commits today. That is what orders the
// analysis.json write (sidecar's tmp+rename) and the meta state behind the
// derivations; no explicit Fence call is needed. Every other path that
// writes these files (RepublishMapFloors, ReconcileAnalysisStreams) funnels
// through here and inherits the same ordering.
func PublishAnalysis(st *store.Store, matchID int64) error {
	dir := analysisStreamDir(matchID)
	if _, err := os.Stat(filepath.Join(dir, sidecar.MetaName)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := RewriteReplayRounds(st, matchID, dir); err != nil {
		return err
	}
	doc, err := BuildAnalysisDoc(st, matchID, matchesDirFunc())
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

// AnalysisCurrent reports whether the match's replay analysis stream is published
// as current: meta.json's analysis block reads "current". A match with no sidecar
// (meta.json absent) is not current, so nothing it publishes can be trusted.
func AnalysisCurrent(matchID int64) (bool, error) {
	meta, err := sidecar.ReadMeta(analysisStreamDir(matchID))
	if errors.Is(err, sidecar.ErrNoSidecar) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return meta.Analysis != nil && meta.Analysis.State == sidecar.AnalysisCurrent, nil
}

// buildAnalysisDoc reads the analysis results the replay shows from the store.
// The store reads are the oracle: the golden test compares the written stream
// against them.
func buildAnalysisDoc(st *store.Store, m *models.Match, fp, matchesDir string) (sidecar.AnalysisDoc, error) {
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
	stats, err := buildScoreStats(st, m.ID)
	if err != nil {
		return doc, err
	}
	doc.Stats = stats
	kits, err := buildKitStream(st, m, doc.Drops)
	if err != nil {
		return doc, err
	}
	doc.Kits = kits
	// The drop-layer windows (analytics.DropWindows — drops.js dropWindow
	// ported): attached to the drops rows above (the kit rule reads the same
	// rows and is unaffected — its windows are the producer's own
	// nearest-death rule).
	if err := attachDropWindows(st, m.ID, doc.Drops); err != nil {
		return doc, err
	}
	// The plant/defuse ATTEMPT pairing (analytics.ActionIntervals): the
	// producer pairs begin → completion/abort/round-end, Replay reads pairs.
	actions, err := buildBombActions(st, m.ID)
	if err != nil {
		return doc, err
	}
	doc.Bomb = actions
	// The AliveCounts derivation's stored rows, verbatim (the HUD flank's
	// block): a read of a derivation, so AliveCounts is in
	// analysisFingerprintDerivations.
	alive, err := st.ListAliveCounts(m.ID)
	if err != nil {
		return doc, fmt.Errorf("couldn't read the alive counts: %w", err)
	}
	for _, a := range alive {
		doc.Alive = append(doc.Alive, sidecar.AnalysisAliveCount{Round: a.Round, Tick: a.Tick, Seq: a.Seq, Side: a.Side, Alive: a.Alive})
	}
	floors, err := floorsDocument(st, m.Map)
	if err != nil {
		return doc, err
	}
	doc.Floors = floors
	doors, smokes, err := buildRuleFacts(st, m.ID, matchesDir)
	if err != nil {
		return doc, err
	}
	doc.Doors = doors
	doc.Smokes = smokes
	teams, err := buildTeamBlock(st, m.ID, m.MpMaxRounds)
	if err != nil {
		return doc, err
	}
	doc.Teams = teams
	return doc, nil
}

// buildTeamBlock is the teams block of analysis.json: one row per stored (counted)
// round with the team on each side, the winning team, the team scoreline before the
// round and its clinch flags. Every team fact is TeamSides' stored output (rounds.winner_team,
// round_player_sides.team); the clinch flags are rules.MatchPoint over the team scoreline,
// the one copy of the regulation and overtime rule. A round's scoreline is null once an
// earlier round has no settled verdict: a clinch is never guessed.
func buildTeamBlock(st *store.Store, matchID int64, mpMaxRounds *int) ([]sidecar.AnalysisTeamRound, error) {
	reg := 0 // unknown regulation length: no clinch flags (nothing assumed)
	if mpMaxRounds != nil {
		reg = *mpMaxRounds
	}
	rounds, err := st.GetRounds(matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the rounds: %w", err)
	}
	sides, err := st.GetRoundTeamSides(matchID)
	if err != nil {
		return nil, err
	}
	out := make([]sidecar.AnalysisTeamRound, 0, len(rounds))
	var wins [2]int // team keys 'ct' (index 0) and 't' (index 1): round wins so far
	settled := true
	for _, r := range rounds {
		row := sidecar.AnalysisTeamRound{
			Round:    r.Number,
			TeamOnCT: sides[r.Number]["ct"],
			TeamOnT:  sides[r.Number]["t"],
			Winner:   r.WinnerTeam,
		}
		if settled {
			score := wins
			row.ScoreBefore = &score
			row.MatchPointCT, row.MatchPointT = rules.MatchPoint(score[0], score[1], reg)
		}
		switch {
		case r.WinnerTeam == "ct":
			wins[0]++
		case r.WinnerTeam == "t":
			wins[1]++
		case r.Winner == "" && r.Reason == "Draw" && r.WinTick > 0:
			// A settled draw awards neither team a round.
		default:
			settled = false // an unknown winner: every later scoreline is unknown
		}
		out = append(out, row)
	}
	return out, nil
}

// buildRuleFacts is the replay's door and smoke state: the door state rule over the
// raw door facts (the spans of every door that has any), and the smoke cells (the
// journal pairing and the canonical reconstruction, encbuild.ReplayRuleFacts). Both
// read the analysis sidecar, so a match with no sidecar fails its analysis.
func buildRuleFacts(st *store.Store, matchID int64, matchesDir string) ([]sidecar.AnalysisDoorSpans, []sidecar.AnalysisSmoke, error) {
	tracks, journals, err := encbuild.ReplayRuleFacts(st, matchID, matchesDir)
	if err != nil {
		return nil, nil, fmt.Errorf("couldn't read the door and smoke facts: %w", err)
	}
	var doors []sidecar.AnalysisDoorSpans
	for _, t := range tracks {
		if len(t.Gone) == 0 && len(t.Damaged) == 0 {
			continue
		}
		doors = append(doors, sidecar.AnalysisDoorSpans{Class: t.Class, Origin: t.Origin, Gone: t.Gone, Damaged: t.Damaged})
	}
	sort.SliceStable(doors, func(i, j int) bool {
		if doors[i].Class != doors[j].Class {
			return doors[i].Class < doors[j].Class
		}
		for k := range doors[i].Origin {
			if doors[i].Origin[k] != doors[j].Origin[k] {
				return doors[i].Origin[k] < doors[j].Origin[k]
			}
		}
		return false
	})
	smokes := make([]sidecar.AnalysisSmoke, 0, len(journals))
	for _, r := range journals {
		smokes = append(smokes, sidecar.AnalysisSmoke{
			Round: r.Round, Entity: r.Entity, DetTick: r.DetTick, ExpTick: r.ExpTick,
			Det: [3]float64{r.DetX, r.DetY, r.DetZ}, Cells: r.Cells,
		})
	}
	return doors, smokes, nil
}

// buildKitStream runs the defuse-kit rule (analytics.DefuseKits) over the match's
// stored facts: the round starts and the kit pickups (events), the buy-time
// boundary (generic_events buytime_ended, the first row per round) and the kit
// death drops (the analysis drops of category kit).
func buildKitStream(st *store.Store, m *models.Match, drops []sidecar.AnalysisDrop) (sidecar.AnalysisKits, error) {
	var out sidecar.AnalysisKits
	rounds, err := roundSpans(st, m.ID)
	if err != nil {
		return out, err
	}
	rows, err := st.GetEvents(models.EventFilter{MatchID: m.ID, Kinds: []string{models.EventWeaponPickup}, Limit: store.MaxEventLimit})
	if err != nil {
		return out, fmt.Errorf("couldn't read the kit rows: %w", err)
	}
	in := analytics.KitInput{Rounds: rounds, BuyEnds: map[int]int{}, TickRate: m.TickRate}
	for _, r := range rows {
		switch r.Kind {
		case models.EventWeaponPickup:
			if !models.IsKit(r.Weapon) {
				continue
			}
			in.Pickups = append(in.Pickups, kitEventOf(r.ID, r.Tick, r.Round, r.Attacker, r.PosX, r.PosY))
		}
	}
	buys, err := st.SmokeGenericEvents(m.ID, "buytime_ended")
	if err != nil {
		return out, fmt.Errorf("couldn't read the buy-time rows: %w", err)
	}
	for _, g := range buys {
		if _, ok := in.BuyEnds[g.Round]; !ok {
			in.BuyEnds[g.Round] = g.Tick
		}
	}
	for _, d := range drops {
		if d.Cat != "kit" {
			continue
		}
		in.Drops = append(in.Drops, kitEventOf(d.ID, d.Tick, d.Round, d.Attacker, d.PosX, d.PosY))
	}
	ev := analytics.DefuseKits(in)
	for _, h := range ev.Holds {
		out.Holds = append(out.Holds, sidecar.AnalysisKitHold{SteamID: h.SteamID, From: h.From, To: h.To})
	}
	for _, w := range ev.Windows {
		out.Windows = append(out.Windows, sidecar.AnalysisKitWindow{ID: w.ID, From: w.From, To: w.To})
	}
	return out, nil
}

// kitEventOf is one kit row's evidence: a position only when both coordinates
// are present (a row without one is never drawn, never claimed).
func kitEventOf(id int64, tick, round int, steamID string, x, y *float64) analytics.KitEvent {
	e := analytics.KitEvent{ID: id, Tick: tick, Round: round, SteamID: steamID}
	if x != nil && y != nil {
		e.X, e.Y, e.HasPos = *x, *y, true
	}
	return e
}

// attachDropWindows runs the drop-layer window rule (analytics.DropWindows —
// drops.js dropWindow ported exactly) over the match's stored facts and
// attaches each drop's window to its AnalysisDrop row: the round starts and
// every stored item_pickup (its cat decides drop-layer membership — the same
// rows rows.json carries, so the stored window is what the JS rule answered).
func attachDropWindows(st *store.Store, matchID int64, drops []sidecar.AnalysisDrop) error {
	rounds, err := roundSpans(st, matchID)
	if err != nil {
		return err
	}
	rows, err := st.GetEvents(models.EventFilter{MatchID: matchID, Kinds: []string{models.EventWeaponPickup}, Limit: store.MaxEventLimit})
	if err != nil {
		return fmt.Errorf("couldn't read the drop-window rows: %w", err)
	}
	var pickupIDs []int64
	in := analytics.DropWindowInput{Rounds: rounds}
	for _, r := range rows {
		switch r.Kind {
		case models.EventWeaponPickup:
			pickupIDs = append(pickupIDs, r.ID)
		}
	}
	if len(pickupIDs) > 0 {
		dets, err := st.GetEventDetails(pickupIDs)
		if err != nil {
			return fmt.Errorf("couldn't read the pickup payloads: %w", err)
		}
		byID := make(map[int64]string, len(dets))
		for _, d := range dets {
			byID[d.ID] = d.DetailJSON
		}
		for _, r := range rows {
			if r.Kind != models.EventWeaponPickup {
				continue
			}
			in.Pickups = append(in.Pickups, analytics.DropWinPickup{
				Tick: r.Tick, Round: r.Round, Weapon: r.Weapon, Cat: pickupCat(byID[r.ID]),
			})
		}
	}
	for _, d := range drops {
		in.Drops = append(in.Drops, analytics.DropWinDrop{ID: d.ID, Tick: d.Tick, Round: d.Round, Weapon: d.Weapon, X: d.PosX, Y: d.PosY})
	}
	byDrop := make(map[int64]analytics.DropWindow)
	for _, w := range analytics.DropWindows(in) {
		byDrop[w.ID] = w
	}
	for i := range drops {
		if w, ok := byDrop[drops[i].ID]; ok {
			from := w.From
			drops[i].WinFrom = &from
			drops[i].WinTo = w.To // nil = unbounded (JS Infinity)
		}
	}
	return nil
}

// bombActionKinds are the plant/defuse ATTEMPT lifecycle kinds (models.EventKind
// spellings — bomb.js ACTION_KINDS). An attempt with no close runs to its
// round's stored end, not to a round row.
var bombActionKinds = []string{
	models.EventBombPlantBegin, models.EventBombPlant, models.EventBombPlantAbort,
	models.EventBombDefuseStart, models.EventBombDefuse, models.EventBombDefuseAbort,
}

// roundSpans reads one match's stored rounds as the analytics round spans: the
// start tick and the stored round end (rounds.round_end_tick) of every round.
func roundSpans(st *store.Store, matchID int64) ([]analytics.RoundSpan, error) {
	infos, err := st.GetRoundInfos(matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the rounds: %w", err)
	}
	out := make([]analytics.RoundSpan, 0, len(infos))
	for _, r := range infos {
		out = append(out, analytics.RoundSpan{Round: r.Number, Start: r.StartTick, End: r.RoundEndTick})
	}
	return out, nil
}

// buildBombActions reads the match's lifecycle rows and pairs them into the
// attempt intervals (analytics.ActionIntervals — the producer's pairing, the
// throw-snapshot precedent). The rows are the same stored events rows.json
// carries, so the stored intervals are what the JS rule answered over them.
func buildBombActions(st *store.Store, matchID int64) ([]sidecar.AnalysisAction, error) {
	rows, err := st.GetEvents(models.EventFilter{MatchID: matchID, Kinds: bombActionKinds, Limit: store.MaxEventLimit})
	if err != nil {
		return nil, fmt.Errorf("couldn't read the bomb lifecycle rows: %w", err)
	}
	in := make([]analytics.ActionKind, 0, len(rows))
	for _, r := range rows {
		in = append(in, analytics.ActionKind{Kind: r.Kind, Tick: r.Tick, Round: r.Round, Attacker: r.Attacker})
	}
	rounds, err := roundSpans(st, matchID)
	if err != nil {
		return nil, err
	}
	out := make([]sidecar.AnalysisAction, 0, len(in))
	for _, a := range analytics.ActionIntervals(in, rounds) {
		out = append(out, sidecar.AnalysisAction{
			Action: a.Action, Start: a.Start, End: a.End,
			ClosedBy: a.ClosedBy, SteamID: a.SteamID, Round: a.Round,
		})
	}
	return out, nil
}

// buildScoreStats is the producer's live-fold contribution stream (the replay's
// K/D/A/ADR at the playhead). Every rule is decided here, with the same stored
// facts the scoreboard reads (store.GetScoreboard → the match_kills,
// match_deaths, match_assists and match_total_damage metrics):
//   - kda: a live kill credits its killer +K when counts_as_kill, its victim +D
//     when counts_as_death, and its assister +A when assist_kind is 'plain'.
//     This is the producer rule (the scoreboard's match_assists counts plain
//     assists only): a non-plain assist is kept in the stream with no
//     assister, and a row that credits nobody (no killer, victim or assister)
//     is left out, since a live fold of it adds nothing;
//   - dmg: a live damage event counts when damage_credit counts = 1 (the
//     enemy-only rule, analytics.DamageCredit), with its capped damage;
//   - rounds: the counted rounds (every rounds row; the extractor discards
//     knife/warmup at ingest), cumulative by start
//     tick — the ADR denominator the scoreboard's match_adr divides by.
func buildScoreStats(st *store.Store, matchID int64) (sidecar.AnalysisStats, error) {
	var out sidecar.AnalysisStats
	kills, err := st.ScoreKills(matchID)
	if err != nil {
		return out, err
	}
	for _, k := range kills {
		c := sidecar.AnalysisKDA{Seq: k.Seq, Tick: k.Tick}
		if k.CountsAsKill {
			c.Killer = k.Attacker
		}
		if k.CountsAsDeath {
			c.Victim = k.Victim
		}
		if k.AssistKind == "plain" {
			c.Assister = k.Assister
		}
		if c.Killer == "" && c.Victim == "" && c.Assister == "" {
			continue
		}
		out.KDA = append(out.KDA, c)
	}
	damages, err := st.ScoreDamages(matchID)
	if err != nil {
		return out, err
	}
	for _, d := range damages {
		out.Damage = append(out.Damage, sidecar.AnalysisDamage{Seq: d.Seq, Tick: d.Tick, Attacker: d.Attacker, Amount: d.Amount})
	}
	rounds, err := st.GetRounds(matchID)
	if err != nil {
		return out, fmt.Errorf("couldn't read the rounds: %w", err)
	}
	for i, r := range rounds {
		out.Rounds = append(out.Rounds, sidecar.AnalysisRoundStart{StartTick: r.StartTick, Started: i + 1})
	}
	return out, nil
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
// The sub order is gun 1, util 2, kit 3 (death_drops order). A missing or
// unknown category sorts last as sub 4 (unknown), never as a kit.
func dropPayloadOf(detail string) dropPayload {
	var p map[string]any
	out := dropPayload{sub: 4}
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
	case "kit":
		out.sub = 3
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
	f, _, err := floorlearn.LoadFloors(floorlearn.FloorsPath(renderDirFunc(), mapName))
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
	doc, err := floorlearn.BuildElevation(f, spots)
	if err != nil {
		return nil, fmt.Errorf("couldn't build the floors: %w", err)
	}
	return doc, nil
}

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

// ReconcileAnalysisStreams brings every ready match's stream up to the live
// fingerprints. A stream already current under the live fingerprint is left
// alone. Any other stream (absent, pending, or built under fingerprints the
// rules no longer have) is rebuilt from the store when every derivation it
// copies (analysisFingerprintDerivations) is current under the published
// fingerprints: the stream's inputs may have changed only in what Replay copies
// (the floor file), and nothing else will republish it. A match with a stale or
// missing derivation is marked pending, and its recompute publishes it.
//
// computeLock is the ONE analytics-pass lock (main's computeLock, shared with
// the import and the recompute runner; nil = no lock). Each rebuild holds it, so
// a recompute running for the match finishes first and the reconcile re-judges
// the match after it, never publishing over that run. Run at startup, after the
// fingerprints are published, after a CS2 read and after a rules save. A match
// with no sidecar is skipped.
func ReconcileAnalysisStreams(st *store.Store, computeLock *sync.Mutex) error {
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
		live, err := liveStreamFingerprint(st, c, floorHashes, m.ID)
		if err != nil {
			return err
		}
		if meta.Analysis != nil && meta.Analysis.State == sidecar.AnalysisCurrent && meta.Analysis.Fingerprint == live {
			continue
		}
		if err := reconcileStream(st, computeLock, m.ID); err != nil {
			return err
		}
	}
	return nil
}

// liveStreamInputs reads the inputs a match's stream would be built from now,
// reading the per-rate and per-map caches the reconcile pass shares.
func liveStreamInputs(st *store.Store, c analysisFingerprintsByRate, floorHashes map[string]string, matchID int64) (streamInputs, error) {
	mt, err := st.GetMatch(matchID)
	if err != nil {
		return streamInputs{}, fmt.Errorf("couldn't load the match: %w", err)
	}
	fps, err := c.of(st, mt.TickRate)
	if err != nil {
		return streamInputs{}, err
	}
	fh, ok := floorHashes[mt.Map]
	if !ok {
		fh, err = floorFileHash(mt.Map)
		if err != nil {
			return streamInputs{}, fmt.Errorf("couldn't read the floor file: %w", err)
		}
		floorHashes[mt.Map] = fh
	}
	thr, err := analysisThresholds()
	if err != nil {
		return streamInputs{}, err
	}
	floorScan := ""
	if fh != "" {
		floorScan = floorlearn.ScanKey(fh)
	}
	return streamInputs{
		Derivations: fps, TickRate: mt.TickRate, Thresholds: thr, FloorHash: fh, FloorScan: floorScan,
		SmokeRule: smokerule.RuleVersion, DoorRule: doorrule.RuleVersion,
		StreamVersion: sidecar.AnalysisStreamVersion, FloorBuilderVersion: floorlearn.ElevationBuildVersion,
	}, nil
}

// liveStreamFingerprint is the fingerprint a match's stream would carry now.
func liveStreamFingerprint(st *store.Store, c analysisFingerprintsByRate, floorHashes map[string]string, matchID int64) (string, error) {
	in, err := liveStreamInputs(st, c, floorHashes, matchID)
	if err != nil {
		return "", err
	}
	return in.fingerprint(), nil
}

// reconcileStream rebuilds one match's stream under the compute lock, judging
// it again once the lock is held (a recompute may have just published it). A
// current derivation set publishes the stream; a stale or missing one leaves the
// stream pending (marked if it is not already).
func reconcileStream(st *store.Store, computeLock *sync.Mutex, matchID int64) error {
	if computeLock != nil {
		computeLock.Lock()
		defer computeLock.Unlock()
	}
	dir := analysisStreamDir(matchID)
	meta, err := sidecar.ReadMeta(dir)
	if errors.Is(err, sidecar.ErrNoSidecar) {
		return nil
	}
	if err != nil {
		return err
	}
	live, err := liveStreamFingerprint(st, analysisFingerprintsByRate{}, map[string]string{}, matchID)
	if err != nil {
		return err
	}
	if meta.Analysis != nil && meta.Analysis.State == sidecar.AnalysisCurrent && meta.Analysis.Fingerprint == live {
		return nil
	}
	current, err := st.DerivationsCurrent(matchID, analysisFingerprintDerivations)
	if err != nil {
		return err
	}
	if !current {
		if meta.Analysis != nil && meta.Analysis.State == sidecar.AnalysisPending {
			return nil
		}
		return sidecar.SetAnalysisState(dir, sidecar.AnalysisState{State: sidecar.AnalysisPending})
	}
	return PublishAnalysis(st, matchID)
}

// BuildAnalysisDoc is the producer's read of one match's analysis document
// (PublishAnalysis encodes it). matchesDir is the directory holding the match's
// analysis sidecar: the door and smoke blocks read its raw facts.
func BuildAnalysisDoc(st *store.Store, matchID int64, matchesDir string) (sidecar.AnalysisDoc, error) {
	m, err := st.GetMatch(matchID)
	if err != nil {
		return sidecar.AnalysisDoc{}, fmt.Errorf("couldn't load the match: %w", err)
	}
	fp, err := AnalysisFingerprint(st, matchID)
	if err != nil {
		return sidecar.AnalysisDoc{}, err
	}
	return buildAnalysisDoc(st, m, fp, matchesDir)
}
