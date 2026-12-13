package store

import (
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// ExtractedMapName is the match's map name exactly as SaveExtracted stores
// it (the matches.map column, which GetMatch and ContentFacts read back).
func ExtractedMapName(em *models.ExtractedMatch) string {
	return scrub(em.Match.Map)
}

// ExtractedTeamNames returns the CT and T clan names exactly as SaveExtracted
// stores them (the teams rows that GetTeamNames joins). A side with no team
// row is "".
func ExtractedTeamNames(em *models.ExtractedMatch) (ct, t string) {
	var haveCT, haveT bool
	for _, tm := range em.Teams {
		switch side := scrub(tm.Side); {
		case side == "ct" && !haveCT:
			ct, haveCT = scrub(tm.Name), true
		case side == "t" && !haveT:
			t, haveT = scrub(tm.Name), true
		}
	}
	return ct, t
}

// ExtractedRoster returns every participant exactly as SaveExtracted stores
// them in the players table (the rows GetPlayerRefs reads, bots included),
// in extract order.
func ExtractedRoster(em *models.ExtractedMatch) []models.PlayerRef {
	out := make([]models.PlayerRef, 0, len(em.Players))
	for _, p := range em.Players {
		out = append(out, models.PlayerRef{
			SteamID: scrub(p.SteamID),
			Name:    scrub(p.Name),
			Side:    scrub(p.Side),
			IsBot:   p.IsBot,
		})
	}
	return out
}

// ExtractedRounds returns the round rows SaveExtracted stores, as the replay's
// round facts (the columns GetRounds reads back, ordered by round number). The
// kill counts are not here: they come from the analysis pass (kill_credit), not
// the extract, and the replay reads them from its analysis stream.
func ExtractedRounds(em *models.ExtractedMatch) []models.Round {
	out := make([]models.Round, 0, len(em.Rounds))
	for _, r := range em.Rounds {
		out = append(out, models.Round{
			Number:        r.Number,
			Winner:        scrub(r.Winner),
			WinnerTeam:    scrub(r.WinnerTeam),
			Reason:        scrub(r.Reason),
			StartTick:     r.StartTick,
			EndTick:       r.EndTick,
			FreezeEndTick: r.FreezeEndTick,
			BombSite:      scrub(r.BombSite),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}
