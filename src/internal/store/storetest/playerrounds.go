// Package storetest holds test-only readbacks of store tables. Only tests
// import it; production code reads these tables through its own queries.
package storetest

import (
	"context"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// PlayerRounds reads one match's player_round_stats rows back, ordered by
// round then steam id (steamID "" = every player). It runs on the store's
// read-only metric path, so st must be file-backed (not ":memory:").
func PlayerRounds(t testing.TB, st *store.Store, matchID int64, steamID string) []models.PlayerRoundStat {
	t.Helper()
	q := `SELECT round, steam_id, name, traded, kast, money_start, equip, spent, rule_version, side
		FROM player_round_stats WHERE match_id = ?`
	args := []any{matchID}
	if steamID != "" {
		q += ` AND steam_id = ?`
		args = append(args, steamID)
	}
	q += ` ORDER BY round ASC, steam_id ASC`
	res, err := st.QueryMetric(context.Background(), q, args)
	if err != nil {
		t.Fatalf("player_round_stats read: %v", err)
	}
	out := make([]models.PlayerRoundStat, 0, len(res.Rows))
	for _, row := range res.Rows {
		out = append(out, models.PlayerRoundStat{
			MatchID:     matchID,
			Round:       intOf(t, row[0]),
			SteamID:     textOf(t, row[1]),
			Name:        textOf(t, row[2]),
			Traded:      intOf(t, row[3]) != 0,
			KAST:        intOf(t, row[4]) != 0,
			MoneyStart:  intOf(t, row[5]),
			Equip:       intOf(t, row[6]),
			Spent:       intOf(t, row[7]),
			RuleVersion: intOf(t, row[8]),
			Side:        textOf(t, row[9]),
		})
	}
	return out
}

// intOf reads one SQLite integer column (NULL is 0: the table's default).
func intOf(t testing.TB, v any) int {
	t.Helper()
	switch x := v.(type) {
	case nil:
		return 0
	case int64:
		return int(x)
	}
	t.Fatalf("player_round_stats: integer column holds %T", v)
	return 0
}

// textOf reads one SQLite text column (NULL is "").
func textOf(t testing.TB, v any) string {
	t.Helper()
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	t.Fatalf("player_round_stats: text column holds %T", v)
	return ""
}
