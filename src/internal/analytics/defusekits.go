package analytics

import (
	"math"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// The defuse-kit evidence rule: the producer's port of the replay's former
// frontend kit module (src/frontend/src/lib/replay/kits.js, now removed). It
// answers two questions the replay shows, and the producer writes both into the
// replay analysis stream (analysis.json "kits"):
//
//   - holds: per player, the [from, to) ticks the player holds a defuse kit
//     (the player card's kit badge and the defuse ring's 5 s / 10 s duration);
//   - windows: per drawable kit death drop, the [from, to) ticks the kit lies
//     on the ground (the kit marker).
//
// Kit pickups are item_pickup rows and a buy looks the same, so a pickup at or
// before its round's buytime_ended is a BUY and never terminates a drop; a
// kit is lost only by dying with it (a kit death drop). When several kit owners
// died before one pickup, the pickup claims the nearest death (the score below).

// KitLambda is the time weight of the nearest-death score, in world units per
// SECOND of delay between the death and the pickup (thresholds.KitLambda: the
// registry is the one source). Distance dominates; the time term only breaks
// ties between comparably near deaths.
const KitLambda = thresholds.KitLambda

// KitMatchMax is the hard candidate filter (world units, 2D; thresholds.KitMatchMax):
// a pickup further than this from a drop can never have come from it.
const KitMatchMax = thresholds.KitMatchMax

// KitRoundStart is one round_start row: the round's start tick and number.
type KitRoundStart struct {
	Tick  int
	Round int
}

// KitEvent is a kit pickup or a kit death drop. SteamID is the player the row
// belongs to (the picker, or the dead player for a drop). HasPos is false when
// the row has no usable world position (never drawn, never claimed, never scored).
type KitEvent struct {
	ID      int64
	Tick    int
	Round   int
	SteamID string
	X, Y    float64
	HasPos  bool
}

// KitInput is the match-static evidence the rule reads. RoundStarts keeps the
// stored row order (a tie between equal starts goes to the later row, as the
// replay's round lookup did). BuyEnds is each round's first buytime_ended tick.
type KitInput struct {
	RoundStarts []KitRoundStart
	Pickups     []KitEvent
	Drops       []KitEvent
	BuyEnds     map[int]int
	TickRate    float64
}

// KitHold is one [From, To) interval a player holds a kit. To is nil while the
// interval runs to the end of the match.
type KitHold struct {
	SteamID string
	From    int
	To      *int
}

// KitWindow is the [From, To) ground-visibility window of one kit death drop.
// To is nil while it lies until the match ends.
type KitWindow struct {
	ID   int64
	From int
	To   *int
}

// KitEvidence is the rule's output.
type KitEvidence struct {
	Holds   []KitHold
	Windows []KitWindow
}

// DefuseKits runs the rule over one match's kit evidence.
func DefuseKits(in KitInput) KitEvidence {
	claimed := matchKitClaims(in)
	var out KitEvidence
	for i := range in.Drops {
		d := in.Drops[i]
		if !d.HasPos {
			continue
		}
		to := kitCutTick(d.Tick, in.RoundStarts)
		if p, ok := claimed[i]; ok && p.Tick > d.Tick && (to == nil || p.Tick < *to) {
			t := p.Tick
			to = &t
		}
		out.Windows = append(out.Windows, KitWindow{ID: d.ID, From: d.Tick, To: to})
	}
	out.Holds = kitHolds(in)
	return out
}

// kitCutTick is the round terminator: the smallest round start tick after tick,
// nil when none is after it (the match's last round).
func kitCutTick(tick int, starts []KitRoundStart) *int {
	var next *int
	for _, s := range starts {
		if s.Tick > tick && (next == nil || s.Tick < *next) {
			v := s.Tick
			next = &v
		}
	}
	return next
}

// kitRoundAt is the round containing tick: the round start with the largest tick
// at or before it (a later row wins a tie). ok is false before the first start.
func kitRoundAt(starts []KitRoundStart, tick int) (int, bool) {
	hit := false
	hitStart := 0
	round := 0
	for _, s := range starts {
		if s.Tick <= tick && (!hit || s.Tick >= hitStart) {
			hit = true
			hitStart = s.Tick
			round = s.Round
		}
	}
	return round, hit
}

// matchKitClaims is the nearest-death rule, run once per round in pickup tick
// order. It returns the claimed drop index → the pickup that claimed it.
func matchKitClaims(in KitInput) map[int]KitEvent {
	claimed := map[int]KitEvent{}
	dropIdx := map[int][]int{}
	pickIdx := map[int][]KitEvent{}
	for i, d := range in.Drops {
		dropIdx[d.Round] = append(dropIdx[d.Round], i)
	}
	for _, p := range in.Pickups {
		pickIdx[p.Round] = append(pickIdx[p.Round], p)
	}
	rounds := make([]int, 0, len(dropIdx)+len(pickIdx))
	seen := map[int]bool{}
	for r := range dropIdx {
		rounds = append(rounds, r)
		seen[r] = true
	}
	for r := range pickIdx {
		if !seen[r] {
			rounds = append(rounds, r)
		}
	}
	sort.Ints(rounds)
	for _, round := range rounds {
		drops := append([]int(nil), dropIdx[round]...)
		sort.SliceStable(drops, func(a, b int) bool { return in.Drops[drops[a]].Tick < in.Drops[drops[b]].Tick })
		pickups := append([]KitEvent(nil), pickIdx[round]...)
		sort.SliceStable(pickups, func(a, b int) bool { return pickups[a].Tick < pickups[b].Tick })
		buyEnd := in.BuyEnds[round]
		for _, p := range pickups {
			if p.Tick <= buyEnd {
				continue
			}
			if !p.HasPos {
				continue
			}
			best := -1
			bestScore := math.Inf(1)
			for _, di := range drops {
				d := in.Drops[di]
				if d.Tick >= p.Tick {
					break
				}
				if _, taken := claimed[di]; taken {
					continue
				}
				if !d.HasPos {
					continue
				}
				dist := math.Hypot(d.X-p.X, d.Y-p.Y)
				if dist > KitMatchMax {
					continue
				}
				s := kitScore(dist, d.Tick, p.Tick, in.TickRate)
				if s < bestScore {
					bestScore = s
					best = di
				}
			}
			if best >= 0 {
				claimed[best] = p
			}
		}
	}
	return claimed
}

// kitScore is dist + KitLambda * seconds, seconds = (pickup - death) / tickRate
// (0 for a missing tick rate). The explicit conversion keeps the multiply and
// the add separate, so no platform fuses them and the result is identical.
func kitScore(dist float64, deathTick, pickupTick int, tickRate float64) float64 {
	seconds := 0.0
	if tickRate > 0 {
		seconds = float64(pickupTick-deathTick) / tickRate
	}
	return dist + float64(KitLambda*seconds)
}

// kitHeldAt is hasKitAt for one player at one tick: round-scoped, true when the
// player has a kit pickup in the round at or before tick and the last such
// pickup is later than the last kit death in that round. No round at tick reads
// false (the replay's tri-state null has no consumer that tells it from false).
func kitHeldAt(in KitInput, sid string, tick int) bool {
	round, ok := kitRoundAt(in.RoundStarts, tick)
	if !ok {
		return false
	}
	gains := 0
	lastGain := math.MinInt
	lastLoss := math.MinInt
	for _, p := range in.Pickups {
		if p.Round != round || p.Tick > tick || p.SteamID != sid {
			continue
		}
		gains++
		if p.Tick > lastGain {
			lastGain = p.Tick
		}
	}
	for _, d := range in.Drops {
		if d.Round != round || d.Tick > tick || d.SteamID != sid {
			continue
		}
		if d.Tick > lastLoss {
			lastLoss = d.Tick
		}
	}
	return gains > 0 && lastGain > lastLoss
}

// kitHolds builds each player's held intervals. The state changes only at a
// round start or at one of the player's own kit rows, so the state is evaluated
// at those breakpoints and each run of true breakpoints is one interval.
func kitHolds(in KitInput) []KitHold {
	players := map[string]bool{}
	for _, p := range in.Pickups {
		if p.SteamID != "" {
			players[p.SteamID] = true
		}
	}
	for _, d := range in.Drops {
		if d.SteamID != "" {
			players[d.SteamID] = true
		}
	}
	sids := make([]string, 0, len(players))
	for s := range players {
		sids = append(sids, s)
	}
	sort.Strings(sids)
	var out []KitHold
	for _, sid := range sids {
		var breaks []int
		for _, s := range in.RoundStarts {
			breaks = append(breaks, s.Tick)
		}
		for _, p := range in.Pickups {
			if p.SteamID == sid {
				breaks = append(breaks, p.Tick)
			}
		}
		for _, d := range in.Drops {
			if d.SteamID == sid {
				breaks = append(breaks, d.Tick)
			}
		}
		sort.Ints(breaks)
		var ticks []int
		for i, b := range breaks {
			if i == 0 || b != breaks[i-1] {
				ticks = append(ticks, b)
			}
		}
		open := -1
		for _, b := range ticks {
			held := kitHeldAt(in, sid, b)
			if held && open < 0 {
				out = append(out, KitHold{SteamID: sid, From: b})
				open = len(out) - 1
			}
			if !held && open >= 0 {
				end := b
				out[open].To = &end
				open = -1
			}
		}
	}
	return out
}
