package store

import "github.com/ChristianWSmith/spectra/internal/models"

// Team captains (team_captains): each team's representative player, the
// id the score line's `team_<player>` fallback name resolves through. The
// table is the ONE source every backend read consumes; the pick that fills
// it when a demo carries no captain of its own lives HERE, once (the
// frontend's display-only twin is lib/teams.js pickPlayer).

// captainsJoin resolves a match's stored captains to their roster names —
// the input of `team_<player>` — for the reads that carry display names
// (GetMatch, GetPlayerHistory). A match with no captain row (or no roster
// row for the id) yields ” on both sides: the caller's neutral Team
// 1/Team 2 fallback, never a guess.
const captainsJoin = `
	LEFT JOIN team_captains tc ON tc.match_id = m.id
	LEFT JOIN players capa ON capa.match_id = m.id AND tc.captain_a_steam_id <> '' AND capa.steam_id = tc.captain_a_steam_id
	LEFT JOIN players capb ON capb.match_id = m.id AND tc.captain_b_steam_id <> '' AND capb.steam_id = tc.captain_b_steam_id`

// teamDisplayName is THE display-name precedence for one side of a match's
// score line: the clan name the extract recorded, else `team_<captain>`
// from team_captains ⋈ players, else "" — the caller's neutral fallback.
// Both inputs come from the same read (one query, above), so this never
// re-derives anything.
func teamDisplayName(clan, captain string) string {
	if clan != "" {
		return clan
	}
	if captain != "" {
		return "team_" + captain
	}
	return ""
}

// synthCaptains picks the two teams' captains from an extract's roster:
// the demo's own captain assignment when it carries one (CS2 demos record
// none — CS2.md "Captain assignments in a demo"), else the representative
// the display synthesis has always picked: the LOWEST SteamID of each final
// side's players (name as the tie-break, so row order never matters), a
// side with no human player yields "" (never a guess), and a bot never
// captains. The ONE spelling — this is report.synthTeamNames' pick, moved
// here at the owner's roster-parity ruling (2026-12-12) so the logic has
// one home and every read consumes the stored table; the frontend twin is
// lib/teams.js pickPlayer.
func synthCaptains(players []models.Player) (a, b string) {
	pick := func(side string) string {
		name, steamID := "", ""
		for _, p := range players {
			if p.Side != side || p.Name == "" || p.IsBot {
				continue
			}
			if name == "" || p.SteamID < steamID || (p.SteamID == steamID && p.Name < name) {
				name, steamID = p.Name, p.SteamID
			}
		}
		return steamID
	}
	return pick("ct"), pick("t")
}

// captainsOf returns the two captain ids SaveExtracted stores for an
// extract. The demo-first branch is the seam: a parser-exposed captain
// assignment (none exists today — CS2.md) would be read here and win,
// without a schema change.
func captainsOf(em *models.ExtractedMatch) (a, b string) {
	return synthCaptains(em.Players)
}
