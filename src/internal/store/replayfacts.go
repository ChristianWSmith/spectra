package store

import "github.com/ChristianWSmith/spectra/internal/models"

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
