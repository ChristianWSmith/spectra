package main

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The golden raster test pins every heatmap kind's grid BIT FOR BIT. Each
// expected value is an FNV-64a hash over the grid's metadata and the float64
// bits of every cell, so a change of one ulp in any cell fails it. The values
// were recorded against the code before the point-stream refactor and must not
// be edited to make a refactor pass: a failing case is a changed grid.
//
// Fixture: two matches on one store, each with two rounds (round 1 freezes in
// ticks [0,50), round 2 in [1000,1050)), players 100 (ct) and 200 (t), a
// sidecar of 2100 frames per match, and the event mix in goldenEvents. The
// "single" reads go through the match's own read (GetHeatmap / GetHeatmapKD),
// the "pooled" reads through matchSetHeatmap over both matches.

// goldenFilters are the filter shapes every kind is pinned under.
var goldenFilters = []struct {
	name string
	f    HeatmapFilter
}{
	{"none", HeatmapFilter{RoundFrom: -1, RoundTo: -1}},
	{"rounds", HeatmapFilter{RoundFrom: 2, RoundTo: 0}},
	{"round1", HeatmapFilter{RoundFrom: -1, RoundTo: 1}},
	{"player", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamID: "100"}},
	{"team", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"}},
	{"steamIDs", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamIDs: []string{"200"}}},
	{"zband", HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(0), ZMax: pf(120)}},
	{"zbandUnknown", HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(0), ZMax: pf(120), IncludeUnknownZ: true}},
}

// goldenKinds is every heatmap kind the match-set and match reads serve.
var goldenKinds = []string{"presence", "kills", "deaths", "damage", "kd",
	"he_thrown", "he_det", "flash_thrown", "flash_det", "smoke_thrown", "smoke_det",
	"molotov_thrown", "molotov_det", "decoy_thrown", "decoy_det"}

// goldenEvents is the event mix of one match: the shared kill pair, the grenade
// fixture, damage rows, a kill with no attacker position (victim fallback), and
// rows with NULL position parts, so every admit branch is exercised.
func goldenEvents(shift float64) []models.Event {
	ev := append(twoKills(), grenadeEvents()...)
	ev = append(ev,
		models.Event{Tick: 40, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200",
			PosX: pf(-30 + shift), PosY: pf(80), PosZ: pf(40)},
		models.Event{Tick: 1100, Round: 2, Kind: models.EventDamage, Attacker: "200", Victim: "100",
			PosX: pf(70), PosY: pf(-20 + shift), PosZ: pf(150)},
		models.Event{Tick: 1200, Round: 2, Kind: models.EventKill, Attacker: "100", Victim: "200",
			PosX: pf(300), PosY: pf(40), PosZ: pf(10)},
		models.Event{Tick: 1300, Round: 2, Kind: models.EventKill, Attacker: "200", Victim: "100"},
		models.Event{Tick: 1400, Round: 2, Kind: models.EventDamage, Attacker: "100", Victim: "200",
			PosX: pf(5)},
		models.Event{Tick: 1500, Round: 2, Kind: models.EventGrenade, Attacker: "200", Weapon: "Smoke Grenade",
			PosX: pf(-60 + shift), PosY: pf(-60)},
	)
	return ev
}

// goldenRounds are the two rounds every golden match plays, with freeze windows.
func goldenRounds() []models.Round {
	return []models.Round{
		{Number: 1, Winner: "ct", StartTick: 0, FreezeEndTick: 50, EndTick: 1000},
		{Number: 2, Winner: "t", StartTick: 1000, FreezeEndTick: 1050, EndTick: 2000},
	}
}

// seedGoldenMatch stores one ready, analyzed match with the golden rounds and
// writes its analysis sidecar: player 100 walks a z-cycling path and player 200
// a second path (missing on every 11th frame), over ticks 0..2099 so the freeze
// windows and the beyond-round frames both appear.
func seedGoldenMatch(t *testing.T, st *store.Store, sha string, shift float64) int64 {
	t.Helper()
	id, err := st.CreateMatchRow("/g-"+sha+".dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{
		Match: models.Match{
			Map: "de_test", TickRate: 64, DurationTicks: 2100, Frames: 2100,
			PlaybackTimeS: 32.8, RealRounds: 2, ExtractedAt: time.Now(), ParseMS: 1,
		},
		Players: []models.Player{
			{SteamID: "100", Name: "a", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "b", Side: "t", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "100", Side: "ct", Name: "a"},
			{SteamID: "200", Side: "t", Name: "b"},
		},
		Rounds: goldenRounds(),
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "100", Side: "ct"}, {Round: 1, SteamID: "200", Side: "t"},
			{Round: 2, SteamID: "100", Side: "ct"}, {Round: 2, SteamID: "200", Side: "t"},
		},
		Events: goldenEvents(shift),
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	if err := stampMatchLive(st, id); err != nil {
		t.Fatalf("stamp analyzed rule: %v", err)
	}
	dir := filepath.Join(data.MatchesDir(), strconv.FormatInt(id, 10))
	w := asidecar.NewWriter(dir)
	for tick := 0; tick < 2100; tick++ {
		players := []extract.PositionPlayer{
			{SteamID: 100, X: float32(float64(tick%300-50) + shift), Y: float32(tick*7%250 - 20), Z: float32(tick % 3 * 100)},
		}
		if tick%11 != 0 {
			players = append(players, extract.PositionPlayer{
				SteamID: 200, X: float32(120 - tick%150), Y: float32(tick % 90), Z: float32(50 + (tick%2)*150)})
		}
		if err := w.AddFrame(int32(tick), players); err != nil {
			t.Fatalf("AddFrame: %v", err)
		}
	}
	if _, err := w.Close(); err != nil {
		t.Fatalf("Close sidecar: %v", err)
	}
	return id
}

// goldenHash fingerprints one wire grid: its metadata and the float64 bits of
// every cell, in row-major order.
func goldenHash(g HeatmapGrid) string {
	h := fnv.New64a()
	var b [8]byte
	put := func(v float64) {
		binary.LittleEndian.PutUint64(b[:], math.Float64bits(v))
		_, _ = h.Write(b[:])
	}
	_, _ = h.Write([]byte(g.Kind))
	put(float64(g.W))
	put(float64(g.H))
	put(g.MinX)
	put(g.MinY)
	put(g.MaxX)
	put(g.MaxY)
	put(g.Max)
	put(float64(g.Samples))
	put(g.Pad)
	for _, c := range g.Cells {
		put(c)
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

// goldenWant is the recorded hash of every grid, keyed "mode/kind/filter".
var goldenWant = map[string]string{
	"single/presence/none":               "a1cb3083f673bde9",
	"pooled/presence/none":               "3d6addd46c5b4e7b",
	"single/kills/none":                  "989b3867c0cc877c",
	"pooled/kills/none":                  "404fa240f1d3c959",
	"single/deaths/none":                 "77c2d9fdf5b6751b",
	"pooled/deaths/none":                 "79317faed49f7034",
	"single/damage/none":                 "ca282beaa59d2728",
	"pooled/damage/none":                 "8f012d251550cf3f",
	"pooled/kd/none":                     "fbe521405f75726c",
	"single/kd/none":                     "08a0f45e17452148",
	"pooled/he_thrown/none":              "f452baab8c39b46d",
	"single/he_thrown/none":              "f95bc603ab3935a8",
	"single/he_det/none":                 "c90a7f8a9e1501e5",
	"pooled/he_det/none":                 "9d549e2f219684f0",
	"single/flash_thrown/none":           "ac5c720de8eba765",
	"pooled/flash_thrown/none":           "8140a22e25bfe970",
	"pooled/flash_det/none":              "a92b8a48f5000ad7",
	"single/flash_det/none":              "2d7b1b47dd0a95fe",
	"single/smoke_thrown/none":           "79f7c60b3035e258",
	"pooled/smoke_thrown/none":           "81cedacd409ddc9d",
	"single/smoke_det/none":              "a3d8e67a81b550d5",
	"pooled/smoke_det/none":              "262e862f0af461c2",
	"single/molotov_thrown/none":         "8bcdffe2c134da7f",
	"pooled/molotov_thrown/none":         "eea65601fbf8e612",
	"single/molotov_det/none":            "87b7321058d8d1ef",
	"pooled/molotov_det/none":            "87b7321058d8d1ef",
	"single/decoy_thrown/none":           "d53405b4c852ec96",
	"pooled/decoy_thrown/none":           "d53405b4c852ec96",
	"single/decoy_det/none":              "6aaa2086d11b0cb9",
	"pooled/decoy_det/none":              "6aaa2086d11b0cb9",
	"single/presence/rounds":             "8ffd9e2208052e33",
	"pooled/presence/rounds":             "f7fa67adeaef4363",
	"single/kills/rounds":                "28d75c7361184c2d",
	"pooled/kills/rounds":                "5be8d54610f26228",
	"single/deaths/rounds":               "2028c29a35b34fe9",
	"pooled/deaths/rounds":               "3745b465aa93461c",
	"single/damage/rounds":               "356fee207a8d35c1",
	"pooled/damage/rounds":               "f15696b81a6ba5cd",
	"single/kd/rounds":                   "0c2d65bc8e0308d4",
	"pooled/kd/rounds":                   "32c062b76ba2f844",
	"single/he_thrown/rounds":            "2cce10d230d60515",
	"pooled/he_thrown/rounds":            "2cce10d230d60515",
	"single/he_det/rounds":               "0ab220e5c4440e08",
	"pooled/he_det/rounds":               "0ab220e5c4440e08",
	"single/flash_thrown/rounds":         "877fb8ba094f4e68",
	"pooled/flash_thrown/rounds":         "877fb8ba094f4e68",
	"single/flash_det/rounds":            "81b57ccb52eb89ff",
	"pooled/flash_det/rounds":            "81b57ccb52eb89ff",
	"single/smoke_thrown/rounds":         "79f7c60b3035e258",
	"pooled/smoke_thrown/rounds":         "81cedacd409ddc9d",
	"single/smoke_det/rounds":            "a3d8e67a81b550d5",
	"pooled/smoke_det/rounds":            "262e862f0af461c2",
	"single/molotov_thrown/rounds":       "8736fa3198dd0778",
	"pooled/molotov_thrown/rounds":       "8736fa3198dd0778",
	"single/molotov_det/rounds":          "87b7321058d8d1ef",
	"pooled/molotov_det/rounds":          "87b7321058d8d1ef",
	"single/decoy_thrown/rounds":         "d53405b4c852ec96",
	"pooled/decoy_thrown/rounds":         "d53405b4c852ec96",
	"single/decoy_det/rounds":            "6aaa2086d11b0cb9",
	"pooled/decoy_det/rounds":            "6aaa2086d11b0cb9",
	"single/presence/round1":             "9d6a14ea5d11654a",
	"pooled/presence/round1":             "216d9c00e9a11b4c",
	"pooled/kills/round1":                "8042f765435b5f0e",
	"single/kills/round1":                "8ec8f32b02811d0e",
	"single/deaths/round1":               "81ec54ea4707ed42",
	"pooled/deaths/round1":               "b84139fcb0dda146",
	"single/damage/round1":               "e4b85878331602c6",
	"pooled/damage/round1":               "561f02baa45fd691",
	"single/kd/round1":                   "16f0a3cbe938dbcb",
	"pooled/kd/round1":                   "9d3d854a8c45cab6",
	"single/he_thrown/round1":            "f95bc603ab3935a8",
	"pooled/he_thrown/round1":            "f452baab8c39b46d",
	"single/he_det/round1":               "c90a7f8a9e1501e5",
	"pooled/he_det/round1":               "9d549e2f219684f0",
	"single/flash_thrown/round1":         "ac5c720de8eba765",
	"pooled/flash_thrown/round1":         "8140a22e25bfe970",
	"single/flash_det/round1":            "2d7b1b47dd0a95fe",
	"pooled/flash_det/round1":            "a92b8a48f5000ad7",
	"single/smoke_thrown/round1":         "f28b956dfd44a905",
	"pooled/smoke_thrown/round1":         "f28b956dfd44a905",
	"single/smoke_det/round1":            "861f3a7510a47b18",
	"pooled/smoke_det/round1":            "861f3a7510a47b18",
	"single/molotov_thrown/round1":       "8bcdffe2c134da7f",
	"pooled/molotov_thrown/round1":       "eea65601fbf8e612",
	"single/molotov_det/round1":          "87b7321058d8d1ef",
	"pooled/molotov_det/round1":          "87b7321058d8d1ef",
	"single/decoy_thrown/round1":         "d53405b4c852ec96",
	"pooled/decoy_thrown/round1":         "d53405b4c852ec96",
	"single/decoy_det/round1":            "6aaa2086d11b0cb9",
	"pooled/decoy_det/round1":            "6aaa2086d11b0cb9",
	"pooled/presence/player":             "6bdf4ba501f4d5e6",
	"single/presence/player":             "463cdbd5144ca8b4",
	"single/kills/player":                "149920ce8dc09eae",
	"pooled/kills/player":                "75f00d6318b1d86f",
	"single/deaths/player":               "5e4aeaaca2f936e7",
	"pooled/deaths/player":               "7f7384517bb401de",
	"single/damage/player":               "356fee207a8d35c1",
	"pooled/damage/player":               "f15696b81a6ba5cd",
	"single/kd/player":                   "938a40564d4b64c0",
	"pooled/kd/player":                   "8ff262af8404e9fe",
	"single/he_thrown/player":            "f95bc603ab3935a8",
	"pooled/he_thrown/player":            "f452baab8c39b46d",
	"single/he_det/player":               "c90a7f8a9e1501e5",
	"pooled/he_det/player":               "9d549e2f219684f0",
	"single/flash_thrown/player":         "877fb8ba094f4e68",
	"pooled/flash_thrown/player":         "877fb8ba094f4e68",
	"single/flash_det/player":            "81b57ccb52eb89ff",
	"pooled/flash_det/player":            "81b57ccb52eb89ff",
	"single/smoke_thrown/player":         "79f7c60b3035e258",
	"pooled/smoke_thrown/player":         "81cedacd409ddc9d",
	"single/smoke_det/player":            "861f3a7510a47b18",
	"pooled/smoke_det/player":            "861f3a7510a47b18",
	"single/molotov_thrown/player":       "93cd2dc2fe55d255",
	"pooled/molotov_thrown/player":       "46961f5e9439fe60",
	"pooled/molotov_det/player":          "87b7321058d8d1ef",
	"single/molotov_det/player":          "87b7321058d8d1ef",
	"single/decoy_thrown/player":         "d53405b4c852ec96",
	"pooled/decoy_thrown/player":         "d53405b4c852ec96",
	"single/decoy_det/player":            "6aaa2086d11b0cb9",
	"pooled/decoy_det/player":            "6aaa2086d11b0cb9",
	"single/presence/team":               "463cdbd5144ca8b4",
	"pooled/presence/team":               "6bdf4ba501f4d5e6",
	"single/kills/team":                  "149920ce8dc09eae",
	"pooled/kills/team":                  "75f00d6318b1d86f",
	"pooled/deaths/team":                 "7f7384517bb401de",
	"single/deaths/team":                 "5e4aeaaca2f936e7",
	"single/damage/team":                 "356fee207a8d35c1",
	"pooled/damage/team":                 "f15696b81a6ba5cd",
	"single/kd/team":                     "938a40564d4b64c0",
	"pooled/kd/team":                     "8ff262af8404e9fe",
	"single/he_thrown/team":              "f95bc603ab3935a8",
	"pooled/he_thrown/team":              "f452baab8c39b46d",
	"single/he_det/team":                 "c90a7f8a9e1501e5",
	"pooled/he_det/team":                 "9d549e2f219684f0",
	"single/flash_thrown/team":           "877fb8ba094f4e68",
	"pooled/flash_thrown/team":           "877fb8ba094f4e68",
	"single/flash_det/team":              "81b57ccb52eb89ff",
	"pooled/flash_det/team":              "81b57ccb52eb89ff",
	"pooled/smoke_thrown/team":           "81cedacd409ddc9d",
	"single/smoke_thrown/team":           "79f7c60b3035e258",
	"single/smoke_det/team":              "861f3a7510a47b18",
	"pooled/smoke_det/team":              "861f3a7510a47b18",
	"single/molotov_thrown/team":         "93cd2dc2fe55d255",
	"pooled/molotov_thrown/team":         "46961f5e9439fe60",
	"single/molotov_det/team":            "87b7321058d8d1ef",
	"pooled/molotov_det/team":            "87b7321058d8d1ef",
	"pooled/decoy_thrown/team":           "d53405b4c852ec96",
	"single/decoy_thrown/team":           "d53405b4c852ec96",
	"single/decoy_det/team":              "6aaa2086d11b0cb9",
	"pooled/decoy_det/team":              "6aaa2086d11b0cb9",
	"single/presence/steamIDs":           "5538ef357276a8c2",
	"pooled/presence/steamIDs":           "8c05e2a33e742316",
	"single/kills/steamIDs":              "8f7140b128c7dac3",
	"pooled/kills/steamIDs":              "3e05f63af13ac1f6",
	"single/deaths/steamIDs":             "da4ac61a9e974570",
	"pooled/deaths/steamIDs":             "f43433400664b58d",
	"single/damage/steamIDs":             "e4b85878331602c6",
	"pooled/damage/steamIDs":             "561f02baa45fd691",
	"single/kd/steamIDs":                 "c7dc307e16db404a",
	"pooled/kd/steamIDs":                 "13f17019dc686ea4",
	"single/he_thrown/steamIDs":          "2cce10d230d60515",
	"pooled/he_thrown/steamIDs":          "2cce10d230d60515",
	"single/he_det/steamIDs":             "0ab220e5c4440e08",
	"pooled/he_det/steamIDs":             "0ab220e5c4440e08",
	"single/flash_thrown/steamIDs":       "ac5c720de8eba765",
	"pooled/flash_thrown/steamIDs":       "8140a22e25bfe970",
	"single/flash_det/steamIDs":          "2d7b1b47dd0a95fe",
	"pooled/flash_det/steamIDs":          "a92b8a48f5000ad7",
	"single/smoke_thrown/steamIDs":       "f28b956dfd44a905",
	"pooled/smoke_thrown/steamIDs":       "f28b956dfd44a905",
	"single/smoke_det/steamIDs":          "a3d8e67a81b550d5",
	"pooled/smoke_det/steamIDs":          "262e862f0af461c2",
	"single/molotov_thrown/steamIDs":     "c6379db28ddec335",
	"pooled/molotov_thrown/steamIDs":     "65f41c0f5e3ab140",
	"single/molotov_det/steamIDs":        "87b7321058d8d1ef",
	"pooled/molotov_det/steamIDs":        "87b7321058d8d1ef",
	"single/decoy_thrown/steamIDs":       "d53405b4c852ec96",
	"pooled/decoy_thrown/steamIDs":       "d53405b4c852ec96",
	"single/decoy_det/steamIDs":          "6aaa2086d11b0cb9",
	"pooled/decoy_det/steamIDs":          "6aaa2086d11b0cb9",
	"single/presence/zband":              "3934683fe92d0694",
	"pooled/presence/zband":              "7c1bc1cae7fc9cd6",
	"single/kills/zband":                 "fb2859c36f89abdc",
	"pooled/kills/zband":                 "07fff2cfbacbb579",
	"single/deaths/zband":                "da4ac61a9e974570",
	"pooled/deaths/zband":                "f43433400664b58d",
	"pooled/damage/zband":                "561f02baa45fd691",
	"single/damage/zband":                "e4b85878331602c6",
	"single/kd/zband":                    "401a73b83f587a91",
	"pooled/kd/zband":                    "59a2d73a89929c41",
	"single/he_thrown/zband":             "2cce10d230d60515",
	"pooled/he_thrown/zband":             "2cce10d230d60515",
	"single/he_det/zband":                "0ab220e5c4440e08",
	"pooled/he_det/zband":                "0ab220e5c4440e08",
	"single/flash_thrown/zband":          "877fb8ba094f4e68",
	"pooled/flash_thrown/zband":          "877fb8ba094f4e68",
	"single/flash_det/zband":             "81b57ccb52eb89ff",
	"pooled/flash_det/zband":             "81b57ccb52eb89ff",
	"single/smoke_thrown/zband":          "f28b956dfd44a905",
	"pooled/smoke_thrown/zband":          "f28b956dfd44a905",
	"single/smoke_det/zband":             "861f3a7510a47b18",
	"pooled/smoke_det/zband":             "861f3a7510a47b18",
	"single/molotov_thrown/zband":        "8736fa3198dd0778",
	"pooled/molotov_thrown/zband":        "8736fa3198dd0778",
	"single/molotov_det/zband":           "87b7321058d8d1ef",
	"pooled/molotov_det/zband":           "87b7321058d8d1ef",
	"single/decoy_thrown/zband":          "d53405b4c852ec96",
	"pooled/decoy_thrown/zband":          "d53405b4c852ec96",
	"single/decoy_det/zband":             "6aaa2086d11b0cb9",
	"pooled/decoy_det/zband":             "6aaa2086d11b0cb9",
	"single/presence/zbandUnknown":       "3934683fe92d0694",
	"pooled/presence/zbandUnknown":       "7c1bc1cae7fc9cd6",
	"single/kills/zbandUnknown":          "989b3867c0cc877c",
	"pooled/kills/zbandUnknown":          "404fa240f1d3c959",
	"single/deaths/zbandUnknown":         "51dea22d7b908dad",
	"pooled/deaths/zbandUnknown":         "80e54ee104a5f31d",
	"single/damage/zbandUnknown":         "e4b85878331602c6",
	"pooled/damage/zbandUnknown":         "561f02baa45fd691",
	"single/kd/zbandUnknown":             "157e33ea8bee5f01",
	"pooled/kd/zbandUnknown":             "a2c07e0faf255968",
	"pooled/he_thrown/zbandUnknown":      "f452baab8c39b46d",
	"single/he_thrown/zbandUnknown":      "f95bc603ab3935a8",
	"single/he_det/zbandUnknown":         "c90a7f8a9e1501e5",
	"pooled/he_det/zbandUnknown":         "9d549e2f219684f0",
	"single/flash_thrown/zbandUnknown":   "ac5c720de8eba765",
	"pooled/flash_thrown/zbandUnknown":   "8140a22e25bfe970",
	"single/flash_det/zbandUnknown":      "2d7b1b47dd0a95fe",
	"pooled/flash_det/zbandUnknown":      "a92b8a48f5000ad7",
	"single/smoke_thrown/zbandUnknown":   "79f7c60b3035e258",
	"pooled/smoke_thrown/zbandUnknown":   "81cedacd409ddc9d",
	"single/smoke_det/zbandUnknown":      "a3d8e67a81b550d5",
	"pooled/smoke_det/zbandUnknown":      "262e862f0af461c2",
	"pooled/molotov_thrown/zbandUnknown": "eea65601fbf8e612",
	"single/molotov_thrown/zbandUnknown": "8bcdffe2c134da7f",
	"single/molotov_det/zbandUnknown":    "87b7321058d8d1ef",
	"pooled/molotov_det/zbandUnknown":    "87b7321058d8d1ef",
	"single/decoy_thrown/zbandUnknown":   "d53405b4c852ec96",
	"pooled/decoy_thrown/zbandUnknown":   "d53405b4c852ec96",
	"single/decoy_det/zbandUnknown":      "6aaa2086d11b0cb9",
	"pooled/decoy_det/zbandUnknown":      "6aaa2086d11b0cb9",
}

func TestHeatmapGoldenGrids(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "golden.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	first := seedGoldenMatch(t, st, "sha-golden-a", 0)
	second := seedGoldenMatch(t, st, "sha-golden-b", 25)
	as := newTestAnalytics(t, st)

	for _, fc := range goldenFilters {
		for _, kind := range goldenKinds {
			single := func() HeatmapGrid {
				t.Helper()
				var g HeatmapGrid
				var err error
				switch kind {
				case "kd":
					g, err = as.GetHeatmapKD(first, fc.f)
				default:
					g, err = as.GetHeatmap(first, kind, fc.f)
				}
				if err != nil {
					t.Fatalf("single %s %s: %v", kind, fc.name, err)
				}
				return g
			}
			pooled := func() HeatmapGrid {
				t.Helper()
				g, err := matchSetHeatmap(st, []int64{first, second}, kind, fc.f)
				if err != nil {
					t.Fatalf("pooled %s %s: %v", kind, fc.name, err)
				}
				return g
			}
			for mode, read := range map[string]func() HeatmapGrid{"single": single, "pooled": pooled} {
				key := mode + "/" + kind + "/" + fc.name
				g := read()
				got := goldenHash(g)
				want, ok := goldenWant[key]
				if !ok {
					t.Errorf("%s: no recorded hash (got %s, samples %d, max %g)", key, got, g.Samples, g.Max)
					continue
				}
				if got != want {
					t.Errorf("%s: grid hash %s, want %s (samples %d, max %g)", key, got, want, g.Samples, g.Max)
				}
			}
		}
	}
}
