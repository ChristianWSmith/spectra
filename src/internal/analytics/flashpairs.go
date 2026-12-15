package analytics

import (
	"encoding/json"
	"sort"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// utilFlashWindowS bounds blind attribution after a flash detonation: a blind
// the flash's thrower applies in [detonation, detonation + 5 s] (inclusive) is
// a candidate for that flash (the pairing takes each blind's nearest candidate,
// see PairFlashes). The window is a code constant (seconds, converted
// with cfg.ticks); the metric floor and cap are read-time (damage_sql.go).
const utilFlashWindowS = thresholds.UtilFlashWindowS

// matchedThrows is the throw each grenade detonation is paired with, keyed by
// the detonation's events.seq: the projectile link (GrenadeLinks) where the
// demo carries entity ids, the tick heuristic over entity-less throws
// otherwise (the latest same-thrower, same-kind throw ≤ the pair window
// earlier in the round). A detonation with no match is absent. Utility's
// throw-side facts and FlashPairs' thrower both read this one map.
func matchedThrows(events []models.Event, cfg Config, grenades []models.GrenadeEntity) map[int]models.Event {
	pairWindow := grenadeLinkTicks(cfg)
	hasEntity := make(map[int]bool, len(grenades))
	for _, g := range grenades {
		if g.Entity >= 0 {
			hasEntity[g.Seq] = true
		}
	}
	linkedThrow := make(map[int]int)
	for _, l := range GrenadeLinks(grenades, pairWindow) {
		linkedThrow[l.DetSeq] = l.ThrowSeq
	}
	byRound := map[int][]models.Event{}
	for _, e := range sortedEvents(events) {
		byRound[e.Round] = append(byRound[e.Round], e)
	}
	out := map[int]models.Event{}
	for _, roundEvents := range byRound {
		var dets, throws []models.Event
		for _, e := range roundEvents {
			switch e.Kind {
			case models.EventGrenade:
				dets = append(dets, e)
			case models.EventGrenadeThrow:
				throws = append(throws, e)
			}
		}
		throwBySeq := make(map[int]*models.Event, len(throws))
		for i := range throws {
			throwBySeq[throws[i].Seq] = &throws[i]
		}
		for _, e := range dets {
			kind := utilKind(e.Weapon)
			var matched *models.Event
			if hasEntity[e.Seq] {
				if ts, ok := linkedThrow[e.Seq]; ok {
					matched = throwBySeq[ts]
				}
			} else {
				// Seq-sorted: the last eligible throw wins.
				for i := range throws {
					th := &throws[i]
					if hasEntity[th.Seq] || th.Attacker != e.Attacker || utilKind(th.Weapon) != kind {
						continue
					}
					if th.Tick > e.Tick || e.Tick-th.Tick > pairWindow {
						continue
					}
					matched = th
				}
			}
			if matched != nil {
				out[e.Seq] = *matched
			}
		}
	}
	return out
}

// FlashPairs is THE flash → blind pairing (utility_flash_blinds): each blind
// is paired with AT MOST ONE flash detonation — the nearest same-thrower flash
// detonation at or before the blind's tick, in the same round, whose
// [detonation tick, detonation tick + 5 s] window (inclusive) still covers the
// blind. The thrower is the paired throw's attacker (the detonation's own
// attacker when unpaired). Its FlashSeq is the detonation's events.seq here;
// FlashBlindRows maps it to the stored utility seq. It runs BEFORE Utility,
// which reads the same pairs for utility_events flash_ms and affected — one
// implementation for both, and a blind's duration is never counted twice.
func FlashPairs(events []models.Event, cfg Config, blindDetails map[int]string, grenades []models.GrenadeEntity) []models.FlashBlind {
	matched := matchedThrows(events, cfg, grenades)
	var dets, blinds []models.Event
	for _, e := range sortedEvents(events) {
		switch {
		case e.Kind == models.EventGrenade && utilKind(e.Weapon) == "flash":
			if m, ok := matched[e.Seq]; ok {
				e.Attacker = m.Attacker
			}
			dets = append(dets, e)
		case e.Kind == models.EventBlind:
			blinds = append(blinds, e)
		}
	}
	return PairFlashes(dets, blinds, blindDetails, cfg)
}

// PairFlashes is the pairing rule itself, over already-resolved inputs: dets are
// flash detonations (Seq, Tick, Round, and Attacker = the thrower), blinds are
// blind events (Seq, Tick, Round, Attacker, Victim). Each blind pairs with AT
// MOST ONE detonation: the nearest same-thrower detonation at or before the
// blind's tick whose [detonation tick, detonation tick + 5 s] window (inclusive)
// covers it — the maximum detonation tick among the candidate dets of the
// blind's round. Three facts make this exact rather than a heuristic:
//   - a blind fires ON its flash's detonation tick (demoinfocs dispatches
//     PlayerFlashed at the end of the detonation frame; observed 1235/1235
//     offset 0 in the golden library), so the blind's own flash is always a
//     candidate and "nearest at or before" is the engine's own attribution;
//   - two same-thrower same-tick flash detonations cannot both exist — the
//     import dedupes detonations by (tick, thrower, weapon)
//     (extract/agg.go blastSeen);
//   - the thrower and round gates keep a teammate's flash and the other
//     round's flashes out of the candidate set.
//
// Residual edge: a same-tick merge would leave such a blind unmatched rather than misattributed — fail closed.
// Victim ” blinds are kept (the read-side filter drops them); DurMs is nil
// when the blind's flashDurationMs is absent. FlashPairs and the stored-fixture
// helpers both call it.
func PairFlashes(dets, blinds []models.Event, blindDetails map[int]string, cfg Config) []models.FlashBlind {
	durs := flashDurations(blindDetails)
	window := cfg.ticks(utilFlashWindowS)
	detsByRound := map[int][]models.Event{}
	for _, d := range dets {
		detsByRound[d.Round] = append(detsByRound[d.Round], d)
	}
	var out []models.FlashBlind
	for _, b := range blinds {
		var best *models.Event
		tied := false
		for i := range detsByRound[b.Round] {
			d := &detsByRound[b.Round][i]
			if d.Attacker != b.Attacker || b.Tick < d.Tick || b.Tick > d.Tick+window {
				continue
			}
			switch {
			case best == nil || d.Tick > best.Tick:
				best, tied = d, false
			case d.Tick == best.Tick:
				tied = true
			}
		}
		if best == nil || tied {
			continue
		}
		end := best.Tick + window
		out = append(out, models.FlashBlind{
			FlashSeq: best.Seq, BlindSeq: b.Seq, Round: best.Round, Thrower: best.Attacker, Victim: b.Victim,
			BlindTick: b.Tick, FlashTick: best.Tick, FlashEndTick: end, DurMs: durs[b.Seq],
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].FlashSeq != out[j].FlashSeq {
			return out[i].FlashSeq < out[j].FlashSeq
		}
		return out[i].BlindSeq < out[j].BlindSeq
	})
	return out
}

// flashDurations parses each blind's flashDurationMs ONCE, keyed by blind
// events.seq. A payload without a readable integer duration has no entry (NULL).
func flashDurations(blindDetails map[int]string) map[int]*int {
	out := make(map[int]*int, len(blindDetails))
	for seq, det := range blindDetails {
		var detail struct {
			FlashDurationMs *int `json:"flashDurationMs"`
		}
		if json.Unmarshal([]byte(det), &detail) == nil && detail.FlashDurationMs != nil {
			out[seq] = detail.FlashDurationMs
		}
	}
	return out
}

// FlashBlindRows is the utility_flash_blinds row set the FlashBlinds derivation
// stores: FlashPairs' detonation seqs mapped to the utility_events seq Utility assigned
// (the slice index store.ReplaceUtility writes), so the rows join utility_events on
// (match_id, seq); a pair whose detonation has no utility row is dropped (cannot
// happen: every detonation emits one). The blind rule (ApplyBlindRule) is applied to
// the mapped rows.
func FlashBlindRows(pairs []models.FlashBlind, utils []models.UtilityEvent, evs []models.Event,
	sides map[int]map[string]string, cfg Config) []models.FlashBlind {
	seqOf := make(map[int]int, len(utils))
	for i, u := range utils {
		seqOf[u.DetSeq] = i
	}
	out := make([]models.FlashBlind, 0, len(pairs))
	for _, p := range pairs {
		s, ok := seqOf[p.FlashSeq]
		if !ok {
			continue
		}
		p.FlashSeq = s
		out = append(out, p)
	}
	return ApplyBlindRule(out, evs, sides, cfg)
}

// ApplyBlindRule computes the blind rule the metrics aggregate, on pairs whose
// FlashSeq is any stable flash key (the grouping key): the floor flag (Counts, the
// blind's duration against cfg.BlindFloorMS), the capped (flash, victim) blind time
// (CappedMS: the group's duration summed, then capped at the game maximum), and the
// kill that followed the blind inside the detonation's window — the kill's attacker is
// the thrower (KillerIsThrower), or a teammate of the thrower on the thrower's side
// (KillerOnThrowerSide). The kills are the counting kills (KillCredit) of evs. A
// victim dies at most once a round, so a row has at most one kill.
func ApplyBlindRule(pairs []models.FlashBlind, evs []models.Event, sides map[int]map[string]string, cfg Config) []models.FlashBlind {
	counted := map[int]bool{}
	for _, c := range KillCredit(evs, sides) {
		counted[c.Seq] = c.CountsAsKill
	}
	type kill struct {
		seq, tick int
		attacker  string
	}
	killsByVictim := map[string][]kill{}
	for _, e := range sortedEvents(evs) {
		if e.Kind != models.EventKill || e.Victim == "" || !counted[e.Seq] {
			continue
		}
		k := victimRoundKey(e.Victim, e.Round)
		killsByVictim[k] = append(killsByVictim[k], kill{seq: e.Seq, tick: e.Tick, attacker: e.Attacker})
	}
	// The capped blind time per (flash, victim) group: summed, then capped.
	groupMS := map[[2]string]int{}
	for _, p := range pairs {
		groupMS[[2]string{strconv.Itoa(p.FlashSeq), p.Victim}] += blindDurMS(p)
	}
	out := make([]models.FlashBlind, 0, len(pairs))
	for _, p := range pairs {
		p.Counts = float64(blindDurMS(p)) >= cfg.BlindFloorMS
		p.CappedMS = min(groupMS[[2]string{strconv.Itoa(p.FlashSeq), p.Victim}], thresholds.UtilBlindCapMS)
		if p.Victim != "" {
			roundSides := resolveRoundSides(sides, p.Round)
			tSide := roundSides[p.Thrower]
			// A row keeps both kinds of kill in the window: the thrower's own kill
			// (KillSeq, the blind kill) and a teammate's kill on the thrower's side
			// (AssistSeq, the flash assist). The first kill of either kind is seq order.
			for _, k := range killsByVictim[victimRoundKey(p.Victim, p.Round)] {
				if k.tick < p.BlindTick || k.tick > p.FlashEndTick {
					continue
				}
				if !p.KilledWhileBlind {
					p.KilledWhileBlind, p.Killer = true, k.attacker
				}
				seq := k.seq
				switch {
				case k.attacker == p.Thrower && p.KillSeq == nil:
					p.KillSeq = &seq
				case k.attacker != p.Thrower && tSide != "" && roundSides[k.attacker] == tSide && p.AssistSeq == nil:
					p.AssistSeq = &seq
				}
			}
			p.KillerIsThrower = p.KillSeq != nil
			p.KillerOnThrowerSide = p.AssistSeq != nil
		}
		out = append(out, p)
	}
	return out
}

// victimRoundKey keys the kills of one victim in one round.
func victimRoundKey(victim string, round int) string {
	return victim + "\x00" + strconv.Itoa(round)
}

// blindDurMS is the blind's flashDurationMs, a missing duration read as 0.
func blindDurMS(p models.FlashBlind) int {
	if p.DurMs == nil {
		return 0
	}
	return *p.DurMs
}
