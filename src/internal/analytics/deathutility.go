package analytics

import (
	"slices"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// DeathUtility derives the death_utility rows: for every counted death, the
// utility the victim held at that death (death_inventory's util items), per
// kind — the count, and the count × the extracted list price (cfg.UtilityPrices,
// keyed by canonical item name). A held kind the prices do not carry has a nil
// Value and a nil Total,
// so the metrics read the absence as an absence, never as $0. A death holding
// no utility reads 0 in every column.
//
// deaths are the counted deaths (the kill_credit rows with counts_as_death),
// one row each; an inventory item whose round or victim is not among them is
// not a death of this match's rule and is ignored. The result is sorted by
// (round, steam id) so re-runs write the same rows.
func DeathUtility(cfg Config, deaths []models.DeathRef, inv []models.DeathInventoryItem) []models.DeathUtility {
	prices := cfg.UtilityPrices
	type key struct {
		round int
		steam string
	}
	index := make(map[key]int, len(deaths))
	out := make([]models.DeathUtility, 0, len(deaths))
	for _, d := range deaths {
		k := key{d.Round, d.SteamID}
		if _, dup := index[k]; dup {
			continue
		}
		index[k] = len(out)
		out = append(out, models.DeathUtility{Round: d.Round, SteamID: d.SteamID})
	}
	for _, it := range inv {
		if it.Kind != "util" {
			continue
		}
		i, ok := index[key{it.Round, it.SteamID}]
		if !ok {
			continue
		}
		kind := slices.Index(models.DeathUtilityItems[:], it.Item)
		if kind < 0 {
			continue
		}
		out[i].Counts[kind]++
	}
	for i := range out {
		r := &out[i]
		total, totalKnown := 0, true
		for k, item := range models.DeathUtilityItems {
			n := r.Counts[k]
			if n == 0 {
				v := 0
				r.Values[k] = &v
				continue
			}
			price, ok := prices[item]
			if !ok || price <= 0 {
				totalKnown = false
				continue
			}
			v := n * price
			r.Values[k] = &v
			total += v
		}
		if totalKnown {
			t := total
			r.Total = &t
		}
	}
	slices.SortFunc(out, func(a, b models.DeathUtility) int {
		if a.Round != b.Round {
			return a.Round - b.Round
		}
		if a.SteamID < b.SteamID {
			return -1
		}
		if a.SteamID > b.SteamID {
			return 1
		}
		return 0
	})
	return out
}

// CountedDeaths returns the deaths the rule counts (kill_credit's counts_as_death),
// in event order, as the (round, victim) pairs DeathUtility keys on. It reads the
// same credit rows the metric seeds' k CTE does.
func CountedDeaths(events []models.Event, credits []models.KillCredit) []models.DeathRef {
	counted := make(map[int]bool, len(credits))
	for _, c := range credits {
		if c.CountsAsDeath {
			counted[c.Seq] = true
		}
	}
	var out []models.DeathRef
	for _, e := range events {
		if e.Kind == models.EventKill && counted[e.Seq] {
			out = append(out, models.DeathRef{Round: e.Round, SteamID: e.Victim})
		}
	}
	return out
}
