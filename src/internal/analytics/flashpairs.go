package analytics

import (
	"encoding/json"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// utilFlashWindowS bounds blind attribution after a flash detonation: a blind
// the flash's thrower applies in [detonation, detonation + 5 s] (inclusive)
// pairs with that flash. The window is a code constant (seconds, converted
// with cfg.ticks); the metric floor and cap are read-time (damage_sql.go).
const utilFlashWindowS = thresholds.UtilFlashWindowS

// matchedThrows is the throw each grenade detonation is paired with, keyed by
// the detonation's events.seq: the projectile link (GrenadeLinks) where the
// demo carries entity ids, the tick heuristic over entity-less throws
// otherwise (the latest same-thrower, same-kind throw ≤ the pair window
// earlier in the round). A detonation with no match is absent. Utility's
// throw-side facts and FlashPairs' thrower both read this one map.
func matchedThrows(events []models.Event, cfg Config, grenades []models.GrenadeEntity) map[int]models.Event {
	pairWindow := cfg.ticks(utilPairWindowS)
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

// FlashPairs is THE flash → blind pairing (utility_flash_blinds): every flash
// detonation paired with each blind its thrower applied in the same round
// inside [detonation tick, detonation tick + 5 s]. The thrower is the paired
// throw's attacker (the detonation's own attacker when unpaired). Its FlashSeq
// is the detonation's events.seq here; FlashBlindRows maps it to the stored
// utility seq. It runs BEFORE Utility, which reads the same pairs for
// utility_events flash_ms and affected — one implementation for both.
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
// blind events (Seq, Tick, Round, Attacker, Victim). Each (detonation, blind) of
// the same round and thrower with the blind inside [detonation tick, detonation
// tick + 5 s] (inclusive) is one row. Victim ” blinds are kept (the read-side
// filter drops them); DurMs is nil when the blind's flashDurationMs is absent.
// FlashPairs and the stored-fixture helpers both call it.
func PairFlashes(dets, blinds []models.Event, blindDetails map[int]string, cfg Config) []models.FlashBlind {
	durs := flashDurations(blindDetails)
	window := cfg.ticks(utilFlashWindowS)
	blindsByRound := map[int][]models.Event{}
	for _, b := range blinds {
		blindsByRound[b.Round] = append(blindsByRound[b.Round], b)
	}
	var out []models.FlashBlind
	for _, det := range dets {
		end := det.Tick + window
		for _, b := range blindsByRound[det.Round] {
			if b.Attacker != det.Attacker || b.Tick < det.Tick || b.Tick > end {
				continue
			}
			out = append(out, models.FlashBlind{
				FlashSeq: det.Seq, BlindSeq: b.Seq, Round: det.Round, Thrower: det.Attacker, Victim: b.Victim,
				BlindTick: b.Tick, FlashTick: det.Tick, FlashEndTick: end, DurMs: durs[b.Seq],
			})
		}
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

// FlashBlindRows maps FlashPairs' detonation seqs to the utility_events seq
// Utility assigned (the slice index store.ReplaceUtility writes), so the stored
// rows join utility_events on (match_id, seq). A pair whose detonation has no
// utility row is dropped (cannot happen: every detonation emits one).
func FlashBlindRows(pairs []models.FlashBlind, utils []models.UtilityEvent) []models.FlashBlind {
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
	return out
}
