package store

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// TestColumnListConstsMatchSchema pins G1: every hand-written per-table
// column list const in this package names REAL columns of the table it is
// written against (the DDL in schema.sql is the other half of every drift
// pair — a schema change renaming a column must fail here instead of at
// import time).
func TestColumnListConstsMatchSchema(t *testing.T) {
	s := openMem(t)

	// const name → (table, column list)
	lists := []struct {
		name  string
		table string
		cols  string
	}{
		{"playerStatsCols", "player_stats", playerStatsCols},
		{"roundCols", "rounds", roundCols},
		{"roundEconomyCols", "round_economy", roundEconomyCols},
		{"eventCols", "events", eventCols},
		{"analysisConfigCols", "analysis_config", analysisConfigCols},
		{"roundClassCols", "round_classifications", roundClassCols},
		{"roundSideClassCols", "round_side_classes", roundSideClassCols},
		{"playerRoundCols", "player_round_stats", playerRoundCols},
		{"killTagCols", "kill_tags", killTagCols},
		{"tradeKillTagCols", "trade_kill_tags", tradeKillTagCols},
		{"killCreditCols", "kill_credit", killCreditCols},
		{"clutchCols", "clutches", clutchCols},
		{"utilityCols", "utility_events", utilityCols},
		{"eventZoneCols", "event_zones", eventZoneCols},
		{"matchTradeOppsCols", "match_trade_opps", matchTradeOppsCols},
		{"matchTradeForcedOppsCols", "match_trade_forced_opps", matchTradeForcedOppsCols},
		{"playerCareerCols", "player_career", playerCareerCols},
		{"pluginCols", "plugins", pluginCols},
		{"queryHistoryCols", "query_history", queryHistoryCols},
		{"savedQueryCols", "saved_queries", savedQueryCols},
		{"reportTemplateCols", "report_templates", reportTemplateCols},
		{"chatCols", "chat", chatCols},
		{"soundEventsCols", "sound_events", soundEventsCols},
		{"jobsCols", "jobs", jobsCols},
		{"metricColumns", "metrics", metricColumns},
		{"componentCols", "components", componentCols},
		{"layoutPlacementCols", "layout_placements", layoutPlacementCols},
		{"builtinOverrideCols", "builtin_overrides", builtinOverrideCols},
	}
	for _, l := range lists {
		cols, err := s.schemaColumns(l.table)
		if err != nil {
			t.Fatalf("schemaColumns(%s): %v", l.table, err)
		}
		have := make(map[string]bool, len(cols))
		for _, c := range cols {
			have[c.Name] = true
		}
		for _, c := range strings.Split(l.cols, ",") {
			c = strings.TrimSpace(c)
			if c == "" {
				t.Errorf("%s: empty column entry", l.name)
				continue
			}
			if !have[c] {
				t.Errorf("%s: %q is not a column of %s", l.name, c, l.table)
			}
		}
	}

	// The matches list (slice — GetMatch SELECT + SaveExtracted UPDATE).
	matchCols, err := s.schemaColumns("matches")
	if err != nil {
		t.Fatalf("schemaColumns(matches): %v", err)
	}
	have := make(map[string]bool, len(matchCols))
	for _, c := range matchCols {
		have[c.Name] = true
	}
	for _, c := range matchColumns {
		if !have[c] {
			t.Errorf("matchColumns: %q is not a column of matches", c)
		}
	}
	// The columns SaveExtracted must skip really are other writers' columns
	// (the skip list cannot silently rot into "skip everything").
	for c := range matchOwnedElsewhere {
		if !have[c] {
			t.Errorf("matchOwnedElsewhere: %q is not a column of matches", c)
		}
	}
	if len(matchOwnedElsewhere) != 8 {
		t.Errorf("matchOwnedElsewhere has %d entries, want 8 (id/path/sha256/size + 3 sidecar + winner_team, the TeamSides derivation's)", len(matchOwnedElsewhere))
	}
}

// TestDiscardedWarmupColumnsGone pins the knife/warmup discard's schema
// half: the baseline carries NO warmup/pregame round flags and no
// matches.warmup_rounds column (extract discards those rounds at ingest,
// so nothing writes or reads them). An existing database keeps its dead
// columns until a wipe + re-import (pre-release policy: the baseline only
// CREATEs — no ALTER path), but a FRESH database must never grow them
// again.
func TestDiscardedWarmupColumnsGone(t *testing.T) {
	s := openMem(t)
	gone := map[string][]string{
		"rounds":  {"warmup", "pregame"},
		"matches": {"warmup_rounds"},
	}
	for table, cols := range gone {
		have, err := s.schemaColumns(table)
		if err != nil {
			t.Fatalf("schemaColumns(%s): %v", table, err)
		}
		names := make(map[string]bool, len(have))
		for _, c := range have {
			names[c.Name] = true
		}
		for _, col := range cols {
			if names[col] {
				t.Errorf("%s.%s exists in the baseline — knife/warmup rounds are discarded at ingest", table, col)
			}
		}
	}
}

// TestStampDropsColumnsGone pins the stamp drops that remain: events.same_side
// is not a column any more (its seeds read the round_player_sides side join, so a
// fresh database must not grow it back). events.attacker_inair stays a stored
// game fact, and events.capped_dmg is not a column: the HP-capped credit is
// the damage_credit derivation over the stored victim health.
func TestStampDropsColumnsGone(t *testing.T) {
	s := openMem(t)
	have, err := s.schemaColumns("events")
	if err != nil {
		t.Fatalf("schemaColumns(events): %v", err)
	}
	names := make(map[string]bool, len(have))
	for _, c := range have {
		names[c.Name] = true
	}
	if names["same_side"] {
		t.Error("events.same_side exists in the baseline — it is a tick-join read now, not a stamp")
	}
	if !names["attacker_inair"] {
		t.Error("events.attacker_inair is missing — it is a stored game fact")
	}
	if names["capped_dmg"] {
		t.Error("events.capped_dmg exists — the HP-capped credit is the damage_credit derivation, not an import stamp")
	}
	if !names["victim_health"] || !names["victim_armor"] {
		t.Error("events.victim_health / victim_armor are missing — the import stores the victim's facts")
	}
}

// TestReplaceMatchRowsPlaceholderCount: replaceMatchRows derives the
// placeholder count from the column list, so a list whose commas stop
// matching its columns would bind the wrong arity. One row through every
// const catches that against the real DDL (prepare AND fill).
func TestReplaceMatchRowsPlaceholderCount(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/cols.dem", "sha-cols-probe", time.Now())

	runs := []struct {
		table string
		run   func() error
	}{
		{"round_classifications", func() error {
			return s.runOpSync(writeback.Op{Tenant: "couldn't save the round classifications", Class: writeback.ClassDerived, Writes: append([]string{"round_classifications"}, metricMarkTables...), Apply: func(tx *sql.Tx, _ any) error {
				return ReplaceRoundClassificationsTx(tx, id, []models.RoundClassification{
					{Round: 1, Label: "full", Confidence: 1, Explanation: "x"},
				})
			}})
		}},
		{"round_side_classes", func() error {
			return s.runOpSync(writeback.Op{Tenant: "couldn't save the round eco classes", Class: writeback.ClassDerived, Writes: append([]string{"round_side_classes"}, metricMarkTables...), Apply: func(tx *sql.Tx, _ any) error {
				return ReplaceRoundSideClassesTx(tx, id, []models.RoundSideClass{
					{Round: 1, Side: "ct", Class: "full", Why: "x"},
				})
			}})
		}},
		{"player_round_stats", func() error {
			return s.runOpSync(writeback.Op{Tenant: "couldn't save the per-round player stats", Class: writeback.ClassDerived, Writes: append([]string{"player_round_stats"}, metricMarkTables...), Apply: func(tx *sql.Tx, _ any) error {
				return ReplacePlayerRoundsTx(tx, id, []models.PlayerRoundStat{
					{Round: 1, SteamID: "100", Name: "p"},
				})
			}})
		}},
		{"kill_tags", func() error {
			return s.runOpSync(writeback.Op{Tenant: "couldn't save the kill tags", Class: writeback.ClassDerived, Writes: append([]string{"kill_tags"}, metricMarkTables...), Apply: func(tx *sql.Tx, _ any) error {
				return ReplaceKillTagsTx(tx, id, []models.KillTag{{Round: 1, Kind: "opening", ASteam: "100"}})
			}})
		}},
		{"utility_events", func() error {
			return s.runOpSync(writeback.Op{Tenant: "couldn't save the utility events", Class: writeback.ClassDerived, Writes: append([]string{"utility_events"}, metricMarkTables...), Apply: func(tx *sql.Tx, _ any) error {
				return ReplaceUtilityTx(tx, id, []models.UtilityEvent{{Round: 1, Kind: "he", Thrower: "100"}})
			}})
		}},
	}
	for _, r := range runs {
		if err := r.run(); err != nil {
			t.Errorf("Replace* on %s: %v", r.table, err)
			continue
		}
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM `+r.table+` WHERE match_id = ?`, id).Scan(&n); err != nil {
			t.Errorf("count %s: %v", r.table, err)
		} else if n != 1 {
			t.Errorf("%s rows = %d, want 1", r.table, n)
		}
	}
}
