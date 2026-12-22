package integration_test

// Forced trade opportunities (owner, 2026-12-06): every trade SUCCESS must be
// accompanied by a counted trade OPPORTUNITY, so every trade rate
// (successes ÷ opportunities) is ≤ 100% by construction, whatever the
// opportunity model. A teammate's window kill that the radius model did not
// credit as an opportunity is tallied as BOTH a forced opportunity and a
// trade success.
//
// This file holds the golden-demo characterization: an INDEPENDENT oracle
// that recomputes the pairing from the stored rows (events,
// round_player_sides, death_positions) and separates three counts per
// player — radius-model opportunities, credited successes (opportunities
// whose kill landed in the window) and forced successes (a window kill of
// the killer with NO opportunity credited: out of range, unknown death
// position, or no position row for the teammate). Skipped under -short /
// without the LFS demo, like TestGolden.

import (
	"bytes"
	"context"
	"io"
	"math"
	"os"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// tradeOracleCounts is one player's independently recomputed trade counts.
type tradeOracleCounts struct {
	opps     int // radius-model opportunities (the pre-forced definition)
	credited int // opportunities whose kill answered inside the window
	forced   int // window successes that received NO opportunity
}

// tradeForcedOracle recomputes the trade pairing from the STORED rows —
// an independent copy of the window/radius rule used to characterize (and
// then pin) the forced-opportunity rule. It mirrors tradeOppCounts'
// semantics: one opportunity per (enemy kill, alive in-radius teammate)
// pair; one success per (death, teammate) pair where the teammate's kill of
// the killer lands in [death tick, death tick + window]; a forced success
// is a success whose pair never received an opportunity. Humans only.
func tradeForcedOracle(t *testing.T, st *store.Store, id int64) map[string]*tradeOracleCounts {
	t.Helper()
	killRows, err := st.RunReadOnly(
		`SELECT round, tick, attacker, victim FROM events
		 WHERE match_id = ? AND kind = 'kill' AND attacker <> '' AND victim <> '' AND attacker <> victim
		 ORDER BY seq`,
		[]any{id}, 5000, 5000)
	if err != nil {
		t.Fatalf("oracle: read kills: %v", err)
	}
	sideRows, err := st.RunReadOnly(
		`SELECT round, steam_id, side FROM round_player_sides WHERE match_id = ?`, []any{id}, 5000, 5000)
	if err != nil {
		t.Fatalf("oracle: read round_player_sides: %v", err)
	}
	dpRows, err := st.RunReadOnly(
		`SELECT round, tick, steam_id, x, y, z, alive FROM death_positions WHERE match_id = ?`, []any{id}, 5000, 5000)
	if err != nil {
		t.Fatalf("oracle: read death_positions: %v", err)
	}
	humanRows, err := st.RunReadOnly(
		`SELECT steam_id FROM players WHERE match_id = ? AND is_bot = 0 AND steam_id <> ''`, []any{id}, 5000, 5000)
	if err != nil {
		t.Fatalf("oracle: read players: %v", err)
	}
	trRow, err := st.RunReadOnly(`SELECT tick_rate FROM matches WHERE id = ?`, []any{id}, 1, 5000)
	if err != nil || len(trRow.Rows) != 1 {
		t.Fatalf("oracle: read tick_rate: %v (rows %d)", err, len(trRow.Rows))
	}
	tickRate, _ := trRow.Rows[0][0].(float64)
	if tickRate <= 0 {
		tickRate = 64
	}
	window := int(models.DefaultTradeWindowS * tickRate)
	radius := float64(models.DefaultTradeOppDistance)

	type tkey struct{ round, tick int }
	humans := map[string]bool{}
	for _, r := range humanRows.Rows {
		if sid, ok := r[0].(string); ok {
			humans[sid] = true
		}
	}
	sides := map[int]map[string]string{}
	for _, r := range sideRows.Rows {
		round, _ := r[0].(int64)
		sid, _ := r[1].(string)
		side, _ := r[2].(string)
		if sides[int(round)] == nil {
			sides[int(round)] = map[string]string{}
		}
		sides[int(round)][sid] = side
	}
	type dp struct {
		x, y, z *float64
		alive   bool
	}
	// scanFloat reads a nullable REAL column (nil when NULL).
	scanFloat := func(v any) *float64 {
		if f, ok := v.(float64); ok {
			return &f
		}
		return nil
	}
	atTick := map[tkey][]dp{}
	atTickSid := map[tkey][]string{}
	diedAt := map[tkey]map[string]bool{}
	for _, r := range dpRows.Rows {
		round, _ := r[0].(int64)
		tick, _ := r[1].(int64)
		sid, _ := r[2].(string)
		k := tkey{int(round), int(tick)}
		row := dp{alive: r[6].(int64) != 0}
		row.x = scanFloat(r[3])
		row.y = scanFloat(r[4])
		row.z = scanFloat(r[5])
		atTick[k] = append(atTick[k], row)
		atTickSid[k] = append(atTickSid[k], sid)
	}
	type kill struct {
		round, tick      int
		attacker, victim string
	}
	var kills []kill
	for _, r := range killRows.Rows {
		round, _ := r[0].(int64)
		tick, _ := r[1].(int64)
		att, _ := r[2].(string)
		vic, _ := r[3].(string)
		k := kill{int(round), int(tick), att, vic}
		kills = append(kills, k)
		// diedAt is keyed by (round, tick) → victims (liveness snapshot).
		vk := tkey{int(round), int(tick)}
		if diedAt[vk] == nil {
			diedAt[vk] = map[string]bool{}
		}
		diedAt[vk][vic] = true
	}
	// killsByVictim: kills of one player in one round (the forced scan and
	// the credited-success check).
	type vkey struct {
		round  int
		victim string
	}
	killsByVictim := map[vkey][]kill{}
	for _, k := range kills {
		killsByVictim[vkey{k.round, k.victim}] = append(killsByVictim[vkey{k.round, k.victim}], k)
	}

	out := map[string]*tradeOracleCounts{}
	counts := func(sid string) *tradeOracleCounts {
		if out[sid] == nil {
			out[sid] = &tradeOracleCounts{}
		}
		return out[sid]
	}
	dist3 := func(ax, ay, az, bx, by, bz float64) float64 {
		dx, dy, dz := ax-bx, ay-by, az-bz
		return math.Sqrt(dx*dx + dy*dy + dz*dz)
	}
	killInWindow := func(round int, mate, killer string, lo, hi int) bool {
		for _, ke := range killsByVictim[vkey{round, killer}] {
			if ke.attacker == mate && ke.tick >= lo && ke.tick <= hi {
				return true
			}
		}
		return false
	}

	for _, e := range kills {
		rs := sides[e.round]
		ks, vs := rs[e.attacker], rs[e.victim]
		if (ks != "ct" && ks != "t") || (vs != "ct" && vs != "t") || ks == vs {
			continue
		}
		k := tkey{e.round, e.tick}
		credited := map[string]bool{}
		// Radius-model opportunities for this death (position of the
		// victim required — tradeopps.go skips the death otherwise).
		var vp *dp
		for i, sid := range atTickSid[k] {
			if sid == e.victim {
				vp = &atTick[k][i]
				break
			}
		}
		if vp != nil && vp.x != nil && vp.y != nil && vp.z != nil {
			lo, hi := e.tick, e.tick+window
			for i, sid := range atTickSid[k] {
				d := atTick[k][i]
				if !d.alive || sid == e.victim || diedAt[k][sid] || rs[sid] != vs {
					continue
				}
				if !humans[sid] || d.x == nil || d.y == nil || d.z == nil {
					continue
				}
				if dist3(*vp.x, *vp.y, *vp.z, *d.x, *d.y, *d.z) > radius {
					continue
				}
				credited[sid] = true
				counts(sid).opps++
				if killInWindow(e.round, sid, e.attacker, lo, hi) {
					counts(sid).credited++
				}
			}
		}
		// Forced successes: a human teammate's kill of the killer inside
		// the window whose pair received no opportunity above.
		lo, hi := e.tick, e.tick+window
		for _, ke := range killsByVictim[vkey{e.round, e.attacker}] {
			if ke.tick < lo || ke.tick > hi {
				continue
			}
			m := ke.attacker
			if m == e.victim || !humans[m] || rs[m] != vs || credited[m] {
				continue
			}
			credited[m] = true
			counts(m).opps++
			counts(m).forced++
		}
	}
	return out
}

// TestTradeForcedOpportunitiesOnDemo pins the golden demo against the
// independent oracle after the forced-opportunity rule (owner, 2026-12-06):
// per player, stored opportunities = radius-model opportunities + forced
// successes, stored trade_kills = credited successes + forced successes,
// and the match_trade_forced_opps provenance rows hold exactly the forced
// subset. Before the rule landed this same oracle characterized the gap:
// stored opps = radius only, stored kills = credited only, and the 5
// window successes with no opportunity were DROPPED from both tallies.
// It also pins the rate invariant: per player, trade_kills ≤
// match_trade_opps.opps, so every opportunity-denominated trade rate is
// ≤ 100% by construction.
func TestTradeForcedOpportunitiesOnDemo(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}

	f, err := os.Open(demoPath) //nolint:gosec // path is the fixed repo-root golden demo
	if err != nil {
		t.Fatalf("open golden demo: %v", err)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(zstdMagic))
	if _, err := io.ReadFull(f, head); err != nil {
		t.Fatalf("sniff demo magic: %v", err)
	}
	reader := io.MultiReader(bytes.NewReader(head), f)
	if bytes.Equal(head, zstdMagic[:]) {
		zr, zerr := zstd.NewReader(reader)
		if zerr != nil {
			t.Fatalf("zstd.NewReader: %v", zerr)
		}
		defer zr.Close()
		reader = zr
	}
	m, err := extract.Parse(context.Background(), reader, extract.ParseOptions{})
	if err != nil {
		t.Fatalf("extract.Parse: %v", err)
	}

	st, err := store.Open(t.TempDir() + "/trade-forced.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	id, err := st.CreateMatchRow("golden-trade-forced", "sha-golden-trade-forced", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	cfg := analytics.ConfigFrom(models.AnalysisConfig{
		TradeWindowS:     models.DefaultTradeWindowS,
		TradeOppDistance: models.DefaultTradeOppDistance,
		VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMinTicks: store.DefaultConfig.VisMinTicks, VisGapTicks: store.DefaultConfig.VisGapTicks, VisMaxDistance: store.DefaultConfig.VisMaxDistance}, defaultBuy(), 0)
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
		t.Fatalf("analytics.ComputeContextDeferCareer: %v", err)
	}

	oracle := tradeForcedOracle(t, st, id)

	oppsRes, err := st.RunReadOnly(
		`SELECT steam_id, opps FROM match_trade_opps WHERE match_id = ?`, []any{id}, 500, 5000)
	if err != nil {
		t.Fatalf("read match_trade_opps: %v", err)
	}
	storedOpps := map[string]int{}
	for _, r := range oppsRes.Rows {
		sid, _ := r[0].(string)
		n, _ := r[1].(int64)
		storedOpps[sid] = int(n)
	}
	kills := tradeKillsByPlayer(t, st, id)

	var sumOpps, sumKills, sumCredited, sumForced int
	for _, o := range oracle {
		sumOpps += o.opps
		sumCredited += o.credited
		sumForced += o.forced
	}
	for _, n := range kills {
		sumKills += n
	}
	t.Logf("golden totals: stored opps=%d stored trade_kills=%d | oracle: opportunities=%d (radius+forced) credited successes=%d forced successes=%d",
		sumInts(storedOpps), sumKills, sumOpps, sumCredited, sumForced)
	for sid, o := range oracle {
		t.Logf("player %s: stored opps=%d kills=%d | opps(normal+forced)=%d credited=%d forced=%d",
			sid, storedOpps[sid], kills[sid], o.opps, o.credited, o.forced)
	}

	// Rate invariant (holds before AND after the rule): per player,
	// trade_kills ≤ opps — every opportunity-denominated trade rate is
	// ≤ 100% by construction.
	for sid, k := range kills {
		if k > storedOpps[sid] {
			t.Errorf("player %s: trade_kills=%d > opps=%d — a trade rate could exceed 100%%", sid, k, storedOpps[sid])
		}
	}

	// After the rule: stored opps = radius + forced, stored kills =
	// credited + forced, and the provenance table records the forced
	// subset exactly.
	forcedRes, err := st.RunReadOnly(
		`SELECT steam_id, forced_opps FROM match_trade_forced_opps WHERE match_id = ?`, []any{id}, 500, 5000)
	if err != nil {
		t.Fatalf("read match_trade_forced_opps: %v", err)
	}
	storedForced := map[string]int{}
	for _, r := range forcedRes.Rows {
		sid, _ := r[0].(string)
		n, _ := r[1].(int64)
		storedForced[sid] = int(n)
	}
	for sid, o := range oracle {
		if storedOpps[sid] != o.opps {
			t.Errorf("player %s: stored opps=%d, oracle radius+forced=%d", sid, storedOpps[sid], o.opps)
		}
		if kills[sid] != o.credited+o.forced {
			t.Errorf("player %s: stored trade_kills=%d, oracle credited+forced=%d", sid, kills[sid], o.credited+o.forced)
		}
		if storedForced[sid] != o.forced {
			t.Errorf("player %s: stored forced=%d, oracle forced=%d", sid, storedForced[sid], o.forced)
		}
	}
	if len(storedForced) == 0 && sumForced > 0 {
		t.Errorf("oracle found %d forced successes but the provenance table is empty", sumForced)
	}
}

func sumInts(m map[string]int) int {
	total := 0
	for _, v := range m {
		total += v
	}
	return total
}
