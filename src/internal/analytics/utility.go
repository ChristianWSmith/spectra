package analytics

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Utility pairing windows (seconds — converted with cfg.TickRate).
const (
	// utilPairWindowS pairs a grenade_throw with the nearest same-thrower /
	// same-kind detonation ≤ 30 s later in the same round.
	utilPairWindowS = 30.0
	// utilBurnWindowS bounds damage attribution after detonation:
	// molotov/incendiary burn 7 s; HE lands within ~3.3 s in the golden
	// demo (measured), so 4 s.
	utilBurnWindowS = 7.0
	utilHEWindowS   = 4.0
)

// utilKind normalizes a weapon string to the stored utility kind (pairing
// must treat Molotov ≡ Incendiary — the detonation event records the
// latter for both). The SET and the name→kind projection are canonical in
// models (models.IsUtilityWeapon / models.UtilityWeaponKind — shared with
// the util-dmg attribution and pinned to extract's equipment enum by
// extract.TestUtilityWeaponSetsIdentical); non-utility weapons keep their
// lowercased name as the pairing key.
func utilKind(weapon string) string {
	if kind := models.UtilityWeaponKind(weapon); kind != "" {
		return kind
	}
	return strings.ToLower(weapon)
}

// Utility pairs grenade throws with their detonations and attributes
// damage/flashes. The pairing is the projectile link (GrenadeLinks, by the
// entity id both events carry in detail_json) wherever the demo carries
// entity ids; the stored utility_events.throw_tick is therefore the linked
// throw's tick, and every reader of it agrees. A detonation with no entity
// id (an old demo) keeps the tick heuristic — the latest same-thrower,
// same-kind throw ≤ 30 s earlier in the round — over the entity-less
// throws only, so it never claims a throw the link already owns.
// One row is emitted per detonation:
//
//	Tick          detonation tick (a detonation is what emits the row)
//	ThrowTick     the paired throw's own tick — 0 when no throw paired
//	              (never an interpolated throw time)
//	ThrowX/ThrowY the paired throw's origin, nil when unknown/unpaired
//	Damage        Σ ENEMY damage events of the matching weapon kind
//	              within the burn window after the detonation (HE 4 s —
//	              measured golden-demo spread; molotov/incendiary 7 s;
//	              smoke/flash/decoy none) — detonation-derived by nature:
//	              the damage lands in the POST-blast window. Same-side
//	              damage leaves the sum (owner ruling 2026-11-17 — the
//	              same permissive predicate as the events.same_side
//	              stamp, player_stats.total_damage and the replay
//	              playhead's fold); an unknown side counts. Affected
//	              still lists every victim hit (it records who was hit,
//	              like the ungated flash branch), only the damage STAT
//	              is gated.
//	FlashMs       Σ flash durations (blind events by this thrower within 5 s
//	              of a flash detonation; duration from the extractor's
//	              flashDurationMs detail field) — likewise post-blast
//	Affected      JSON array of distinct victim SteamIDs (damage victims +
//	              blind victims in the attribution windows)
//	DetX/DetY     the detonation event's position — stored honestly; the
//	              row's PLACE cell reads the THROW origin instead
//	Site          the detonation event's site field ("" for grenades)
//	TrajectoryRef "" in v1 — M2 sidecar trajectories are streamed, not
//	              referenced per-grenade yet
//
// Everything with a time or place is THROW-based (the row's ordering key
// and every rendered tick/coordinate); damage/blind/affected stay
// detonation-derived because they occur in post-blast windows, kind
// because pairing already equates throw and detonation kinds
// (Molotov ≡ Incendiary), and thrower because it is the paired throw's
// attacker. Rows order within a round by EffectiveTick (the paired
// throw's tick, the detonation tick when unpaired) with the detonation
// tick as tiebreak.
//
// Throws that never detonate are skipped; detonations without a known
// throw still emit (thrower from the detonation event's attacker).
//
// pairs is FlashPairs' output for the same events (the flash → blind pairing,
// built once before Utility): a flash row's FlashMs sums the durations of its
// victim-bearing pairs and Affected lists their victims. Its FlashSeq keys are
// the detonations' events.seq.
//
// sides is the extractor's exact per-round freeze-end side samples (the
// same map PlayerRounds/Kill tags take — resolveRoundSides
// per round): the damage sum's enemy gate reads it. A round without a
// stored sample leaves every side unknown → the permissive rule counts.
//
// grenades is the throw and detonation entity rows (store.GrenadeEntities —
// the projectile entity ids the link reads). nil means no entity ids are
// known, so every pairing takes the tick heuristic. The throw pairing is
// matchedThrows, shared with FlashPairs.
func Utility(events []models.Event, players []PlayerRef, cfg Config, sides map[int]map[string]string, pairs []models.FlashBlind, grenades []models.GrenadeEntity) []UtilityEvent {
	names := nameOf(players)
	sorted := sortedEvents(events)
	matched := matchedThrows(events, cfg, grenades)
	pairsByDet := make(map[int][]models.FlashBlind)
	for _, p := range pairs {
		pairsByDet[p.FlashSeq] = append(pairsByDet[p.FlashSeq], p)
	}

	byRound := map[int][]models.Event{}
	for _, e := range sorted {
		byRound[e.Round] = append(byRound[e.Round], e)
	}

	burnWindow := func(kind string) int {
		switch kind {
		case "molotov":
			return cfg.ticks(utilBurnWindowS)
		case "he":
			return cfg.ticks(utilHEWindowS)
		}
		return 0
	}

	var out []UtilityEvent
	for round, roundEvents := range byRound {
		teamR := resolveRoundSides(sides, round)
		for _, e := range roundEvents {
			if e.Kind != models.EventGrenade {
				continue
			}
			kind := utilKind(e.Weapon)
			// The MATCHED throw is captured — its own tick and origin are
			// the row's throw-side facts (owner ruling: everything with a
			// time or place is throw-based).
			throwTick := -1
			var throwX, throwY *float64
			thrower := e.Attacker
			if m, ok := matched[e.Seq]; ok {
				throwTick = m.Tick
				thrower = m.Attacker
				throwX, throwY = m.PosX, m.PosY
			}

			burn := burnWindow(kind)
			attributionEnd := e.Tick
			if burn > 0 {
				attributionEnd = e.Tick + burn
			}
			damage := 0
			affectedSet := map[string]bool{}
			for _, ev := range roundEvents {
				if ev.Kind != models.EventDamage || ev.Tick < e.Tick || ev.Tick > attributionEnd {
					continue
				}
				if burn > 0 && utilKind(ev.Weapon) == kind && ev.Victim != "" {
					// Enemy damage only (owner ruling 2026-11-17): both
					// sides known AND equal → same-side → skip the STAT;
					// an unknown side counts. The victim still lands in
					// affected — that list records who was hit.
					if !sameSide(teamR[ev.Attacker], teamR[ev.Victim]) {
						damage += ev.Dmg
					}
					affectedSet[ev.Victim] = true
				}
			}
			flashMs := 0
			for _, p := range pairsByDet[e.Seq] {
				if p.Victim == "" {
					continue
				}
				affectedSet[p.Victim] = true
				if p.DurMs != nil {
					flashMs += *p.DurMs
				}
			}
			affected := make([]string, 0, len(affectedSet))
			for sid := range affectedSet {
				affected = append(affected, sid)
			}
			sort.Strings(affected)
			affectedJSON, _ := json.Marshal(affected)

			// An unpaired detonation stores throw_tick 0 and nil throw
			// coordinates: a throw that was never observed is never
			// invented (owner ruling — every cell stays individually
			// true; the render falls back to the detonation tick and
			// dashes the place cell).
			storedThrowTick := 0
			if throwTick >= 0 {
				storedThrowTick = throwTick
			}
			out = append(out, UtilityEvent{
				Tick:        e.Tick,
				ThrowTick:   storedThrowTick,
				Round:       e.Round,
				Thrower:     thrower,
				ThrowerName: names[thrower],
				Kind:        kind,
				ThrowX:      throwX,
				ThrowY:      throwY,
				DetX:        e.PosX,
				DetY:        e.PosY,
				Damage:      damage,
				FlashMs:     flashMs,
				Affected:    string(affectedJSON),
				Site:        e.Site,
				DetSeq:      e.Seq,
			})
		}
	}
	// Within a round the rows order by the EFFECTIVE throw tick — the
	// paired throw's tick, the detonation tick for an unpaired row (the
	// honest fallback, never an interpolated throw time) — with the
	// detonation tick as the secondary tiebreak. Stable, so equal keys keep
	// emission order. `seq` is written from this slice order by
	// store.ReplaceUtility; FlashBlindRows maps the flash pairs onto it.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Round != out[j].Round {
			return out[i].Round < out[j].Round
		}
		if ei, ej := out[i].EffectiveTick(), out[j].EffectiveTick(); ei != ej {
			return ei < ej
		}
		return out[i].Tick < out[j].Tick
	})
	return out
}
