package sidecar

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// analysis.json is the replay's ANALYSIS stream (SIDECAR-PLAN S5): the analysis
// results Replay shows, written by the producer (library.PublishAnalysis) after
// each analysis commit. Replay never reads the database; it reads this stream,
// and meta.json's `analysis` block says whether the stream is current.
//
// Columnar, keyed by the per-match event seq (the same identity rows.json uses):
//
//	{"fingerprint": "<hex>",
//	 "kills":   [[seq, countsAsKill, teamKill, countsAsDeath, isLeaverSelfKill,
//	              assistKind, throughSmoke, attackerBlind, assistedFlash], ...],
//	 "drops":   [[seq, sub, id, tick, round, attacker, attackerName, weapon,
//	              postMatch, posX, posY, posZ, cat, mag, reserve], ...],
//	 "windows": [[steamId, round, startTick, endTick], ...],
//	 "stats":   {"kda": [[seq, tick, killer, victim, assister], ...],
//	             "dmg": [[seq, tick, attacker, amount], ...],
//	             "rounds": [[startTick, started], ...]},
//	 "kits":    {"holds":   [[steamId, fromTick, toTick|null], ...],
//	             "windows": [[dropId, fromTick, toTick|null], ...]},
//	 "floors":  <elevation document, or null when the map has no floor file>}
//
// kills holds one row per kill event (the kill credit flags; null = not analyzed).
// drops holds one row per death_drops row, ordered (seq, sub). windows are the
// merged encounter-visibility ranges (round, then start tick, per player).
// stats is the live scoreboard fold's contribution stream (the player card's
// K/D/A/ADR at the playhead). The producer decides every rule (library
// BuildAnalysisDoc): kda holds one row per credited live kill (killer = the
// kill's +K, victim = its +D, assister = its plain +A; "" = no credit), dmg
// one row per counted live damage event (amount = capped damage), and rounds
// the cumulative count of counted rounds started at each start tick (ADR's
// denominator: the last row at/before the playhead). Replay sums with tick
// <= playhead and divides; it applies no rule of its own.
// kits is the defuse-kit evidence (library analytics.DefuseKits): holds are a
// player's [from, to) kit-holding ticks (to null = to the match's end), windows
// the [from, to) ground ticks of each drawable kit death drop, keyed by its drop
// id. Replay looks these up and applies no rule.
// floors is the map's elevation document (the same bytes /api/elevation serves).
const AnalysisName = "analysis.json"

// AnalysisStreamVersion is the manual format and rule version of analysis.json as
// the producer (internal/library replayanalysis.go) writes it. Bump it whenever any
// block's producer code or shape changes (kills, drops, windows, stats, kits,
// floors). The producer folds it into the stream fingerprint, so a bump marks
// every stored stream stale and reconciles it to a republish (like encounter.BuildVersion).
const AnalysisStreamVersion = 1

// Analysis states recorded in meta.json's analysis block.
const (
	AnalysisPending = "pending"
	AnalysisCurrent = "current"
)

// ErrNoAnalysis is the absence of analysis.json (never analysed, or pending).
var ErrNoAnalysis = errors.New("no analysis stream for this match")

// AnalysisState is meta.json's `analysis` block: whether analysis.json is
// current, and the fingerprint it was built from.
type AnalysisState struct {
	State       string `json:"state"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// AnalysisKill is one kill row's analysis fields. Nil bools are "not analysed".
type AnalysisKill struct {
	Seq              int
	CountsAsKill     *bool
	TeamKill         *bool
	CountsAsDeath    *bool
	IsLeaverSelfKill *bool
	AssistKind       *string
	ThroughSmoke     bool
	AttackerBlind    bool
	AssistedFlash    bool
}

// AnalysisDrop is one death_drops row as the replay reads it. Cat, Mag and
// Reserve are the drop's payload (the detail the replay shows); Mag and
// Reserve are nil for a non-gun drop.
type AnalysisDrop struct {
	Seq          int
	Sub          int
	ID           int64
	Tick         int
	Round        int
	Attacker     string
	AttackerName string
	Weapon       string
	PostMatch    bool
	PosX         *float64
	PosY         *float64
	PosZ         *float64
	Cat          string
	Mag          *int
	Reserve      *int
}

// AnalysisWindow is one merged enemy-visibility range of a player.
type AnalysisWindow struct {
	SteamID   string
	Round     int
	StartTick int
	EndTick   int
}

// AnalysisKDA is one credited live kill's contribution: who gets +K, +D and
// plain +A ("" = none). Tick places it at the playhead.
type AnalysisKDA struct {
	Seq      int
	Tick     int
	Killer   string
	Victim   string
	Assister string
}

// AnalysisDamage is one counted live damage event's capped amount, by attacker.
type AnalysisDamage struct {
	Seq      int
	Tick     int
	Attacker string
	Amount   int
}

// AnalysisRoundStart is the count of counted rounds started at StartTick (the
// cumulative count, so the last row at/before the playhead is the ADR denominator).
type AnalysisRoundStart struct {
	StartTick int
	Started   int
}

// AnalysisStats is the live scoreboard fold's contribution stream.
type AnalysisStats struct {
	KDA    []AnalysisKDA
	Damage []AnalysisDamage
	Rounds []AnalysisRoundStart
}

// AnalysisKitHold is one [From, To) interval a player holds a defuse kit; To
// nil runs to the match's end.
type AnalysisKitHold struct {
	SteamID string
	From    int
	To      *int
}

// AnalysisKitWindow is the [From, To) ground-visibility window of one kit death
// drop (ID is the drop's id); To nil runs to the match's end.
type AnalysisKitWindow struct {
	ID   int64
	From int
	To   *int
}

// AnalysisKits is the defuse-kit evidence stream.
type AnalysisKits struct {
	Holds   []AnalysisKitHold
	Windows []AnalysisKitWindow
}

// AnalysisDoc is the producer's input for analysis.json.
type AnalysisDoc struct {
	Fingerprint string
	Kills       []AnalysisKill
	Drops       []AnalysisDrop
	Windows     []AnalysisWindow
	Stats       AnalysisStats
	Kits        AnalysisKits
	// Floors is the elevation document as served (nil = the map has none).
	Floors json.RawMessage
}

// EncodeAnalysis marshals the document into analysis.json bytes. Deterministic:
// the same input gives the same bytes (struct field order, no maps).
func EncodeAnalysis(d AnalysisDoc) ([]byte, error) {
	kills := make([][]any, 0, len(d.Kills))
	for _, k := range d.Kills {
		var assist any
		if k.AssistKind != nil {
			assist = *k.AssistKind
		}
		kills = append(kills, []any{
			k.Seq, boolOrNil(k.CountsAsKill), boolOrNil(k.TeamKill), boolOrNil(k.CountsAsDeath),
			boolOrNil(k.IsLeaverSelfKill), assist, k.ThroughSmoke, k.AttackerBlind, k.AssistedFlash,
		})
	}
	drops := make([][]any, 0, len(d.Drops))
	for _, r := range d.Drops {
		drops = append(drops, []any{
			r.Seq, r.Sub, r.ID, r.Tick, r.Round, r.Attacker, r.AttackerName, r.Weapon, r.PostMatch,
			optFloat(r.PosX), optFloat(r.PosY), optFloat(r.PosZ),
			r.Cat, intOrNil(r.Mag), intOrNil(r.Reserve),
		})
	}
	windows := make([][]any, 0, len(d.Windows))
	for _, w := range d.Windows {
		windows = append(windows, []any{w.SteamID, w.Round, w.StartTick, w.EndTick})
	}
	kda := make([][]any, 0, len(d.Stats.KDA))
	for _, c := range d.Stats.KDA {
		kda = append(kda, []any{c.Seq, c.Tick, c.Killer, c.Victim, c.Assister})
	}
	dmg := make([][]any, 0, len(d.Stats.Damage))
	for _, c := range d.Stats.Damage {
		dmg = append(dmg, []any{c.Seq, c.Tick, c.Attacker, c.Amount})
	}
	rounds := make([][]any, 0, len(d.Stats.Rounds))
	for _, c := range d.Stats.Rounds {
		rounds = append(rounds, []any{c.StartTick, c.Started})
	}
	holds := make([][]any, 0, len(d.Kits.Holds))
	for _, h := range d.Kits.Holds {
		holds = append(holds, []any{h.SteamID, h.From, intOrNil(h.To)})
	}
	kitWindows := make([][]any, 0, len(d.Kits.Windows))
	for _, w := range d.Kits.Windows {
		kitWindows = append(kitWindows, []any{w.ID, w.From, intOrNil(w.To)})
	}
	floors := d.Floors
	if len(floors) == 0 {
		floors = json.RawMessage("null")
	}
	type stats struct {
		KDA    [][]any `json:"kda"`
		Dmg    [][]any `json:"dmg"`
		Rounds [][]any `json:"rounds"`
	}
	type kits struct {
		Holds   [][]any `json:"holds"`
		Windows [][]any `json:"windows"`
	}
	type doc struct {
		Fingerprint string          `json:"fingerprint"`
		Kills       [][]any         `json:"kills"`
		Drops       [][]any         `json:"drops"`
		Windows     [][]any         `json:"windows"`
		Stats       stats           `json:"stats"`
		Kits        kits            `json:"kits"`
		Floors      json.RawMessage `json:"floors"`
	}
	raw, err := json.Marshal(doc{d.Fingerprint, kills, drops, windows, stats{kda, dmg, rounds}, kits{holds, kitWindows}, floors})
	if err != nil {
		return nil, fmt.Errorf("couldn't encode the analysis stream: %w", err)
	}
	return raw, nil
}

func boolOrNil(b *bool) any {
	if b == nil {
		return nil
	}
	return *b
}

func intOrNil(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

// WriteAnalysisFile writes analysis.json atomically: a temp file in the same
// directory, then a rename. A crash leaves the previous stream (or none), never
// a torn one.
func WriteAnalysisFile(dir string, raw []byte) error {
	return writeFileAtomic(dir, AnalysisName, raw)
}

// ReadAnalysis returns analysis.json as raw JSON; ErrNoAnalysis when absent.
func ReadAnalysis(dir string) (json.RawMessage, error) {
	raw, err := os.ReadFile(filepath.Join(dir, AnalysisName)) //nolint:gosec // path is the per-match sidecar dir
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNoAnalysis
		}
		return nil, fmt.Errorf("couldn't read the analysis stream: %w", err)
	}
	return json.RawMessage(raw), nil
}

// SetAnalysisState rewrites meta.json's analysis block atomically and leaves
// every other meta field as it was. A missing meta.json is ErrNoSidecar.
func SetAnalysisState(dir string, state AnalysisState) error {
	raw, err := os.ReadFile(filepath.Join(dir, MetaName)) //nolint:gosec // path is the per-match sidecar dir
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNoSidecar
		}
		return fmt.Errorf("couldn't read the match metadata: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return fmt.Errorf("couldn't read the match metadata: %w", err)
	}
	block, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("couldn't encode the analysis state: %w", err)
	}
	fields["analysis"] = block
	out, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("couldn't encode the match metadata: %w", err)
	}
	return writeFileAtomic(dir, MetaName, out)
}

// writeFileAtomic writes dir/name through a temp file and a rename.
func writeFileAtomic(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return fmt.Errorf("couldn't write %s: %w", name, err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("couldn't write %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("couldn't write %s: %w", name, err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil { //nolint:gosec // per-match sidecar file, read by the app
		return fmt.Errorf("couldn't write %s: %w", name, err)
	}
	if err := os.Rename(tmpName, filepath.Join(dir, name)); err != nil {
		return fmt.Errorf("couldn't write %s: %w", name, err)
	}
	return nil
}
