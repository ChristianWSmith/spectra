package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// zoneSQLFilters are the filters every zone view sends: the parity fixture's filter set.
func zoneSQLFilters() []struct {
	name string
	f    HeatmapFilter
} {
	return []struct {
		name string
		f    HeatmapFilter
	}{
		{"none", HeatmapFilter{RoundFrom: -1, RoundTo: -1}},
		{"rounds", HeatmapFilter{RoundFrom: 2, RoundTo: 0}},
		{"round1", HeatmapFilter{RoundFrom: -1, RoundTo: 1}},
		{"player", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamID: "100"}},
		{"team", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"}},
		{"teamT", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "t"}},
		{"steamIDs", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamIDs: []string{"200"}}},
		{"steamIDsEmpty", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamIDs: []string{}}},
		{"zband", HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(0), ZMax: pf(120)}},
		{"zbandLow", HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(1)}},
		{"zbandUnknown", HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(0), ZMax: pf(120), IncludeUnknownZ: true}},
		{"zbandLowUnknown", HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(1), IncludeUnknownZ: true}},
	}
}

// builtinZoneDigest is the canonical figures of one built-in zone statement over the parity
// fixture: every filter, in the match, map and career scopes, each scope's pairs sorted and
// hashed. The pinned digests (builtinZoneDigests) are what the built-in zone read returned.
func builtinZoneDigest(t *testing.T, st *store.Store, kind, stmt string, matchID int64) string {
	t.Helper()
	us := &UserKindService{st: st}
	def := UserKindDef{Kind: UserKindZones, Positive: stmt}
	scopes := []struct {
		name string
		sc   metrics.UserScope
	}{
		{"match", metrics.UserScope{Kind: metrics.UserScopeMatch, MatchID: matchID}},
		{"map", metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}},
		{"career", metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "100", Window: "all", Map: "de_test", Side: "all"}},
	}
	var b strings.Builder
	for _, sc := range scopes {
		for _, fc := range zoneSQLFilters() {
			rows, err := us.GetUserZoneValues(sc.sc, def, fc.f)
			if err != nil {
				t.Fatalf("%s %s %s: %v", kind, sc.name, fc.name, err)
			}
			lines := make([]string, 0, len(rows))
			for _, r := range rows {
				v := "null"
				if r.Value != nil {
					v = strconv.FormatFloat(*r.Value, 'g', -1, 64)
				}
				lines = append(lines, r.Subject+"\x00"+r.Dim+"="+v)
			}
			sort.Strings(lines)
			fmt.Fprintf(&b, "%s|%s\n%s\n", sc.name, fc.name, strings.Join(lines, "\n"))
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// TestBuiltinZoneValuesPinned pins every built-in zone kind's figures: the digest of the statement's
// rows over every filter and scope of the parity fixture. The digests were the built-in Go zone
// read's figures before that read was retired (the parity test compared the two), so a change to a
// statement, the zone filters or the fixture moves a digest.
func TestBuiltinZoneValuesPinned(t *testing.T) {
	stmts := builtinZoneStatements(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-pinned.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	matchID := seedZoneValueMatch(t, st)
	seedTeamKillMatch(t, st)
	seedZonePoolFixtures(t, st)
	metrics.InstallReadGate(st)
	for _, kind := range zoneValueKinds() {
		got := builtinZoneDigest(t, st, kind, stmts[kind], matchID)
		t.Logf("DIGEST %s %s", kind, got)
		if want := builtinZoneDigests[kind]; got != want {
			t.Errorf("%s: digest %s, pinned %s", kind, got, want)
		}
	}
}

// builtinZoneDigests is the pinned digest of each built-in zone kind (TestBuiltinZoneValuesPinned).
var builtinZoneDigests = map[string]string{
	"presence": "3e51be34cb6ce6441ba2285ade84825ae036f5244a60796eca5c4fcbb6fbcd56",
	"kills": "6925eb4683dca8fb2cf01b82737d98765022afd515584d59170cae83995aac23",
	"deaths": "defd472fa4e76fc1f1ae3479cf5878ba7f3612eeb5867bf06b3d16c8797cc7c6",
	"damage": "52b82769f4c36e3a84ca86e6b630a7aec722a6c18664269bc6e9a780f11d8e0a",
	"kd": "1a80499a317b4a820ee56e2067c79f7c14df0bf091c32e06b369328000bb8738",
	"he_thrown": "71e931ff68f7494794b0b9aa2b9806c6691cef2d7b30662c7da847f381fff26a",
	"he_det": "50fc505f8b690cf56d108a0849a872af1028168f0241ec62aadad30bedf37879",
	"flash_thrown": "c40d6c9bc1afff66e19012b0f23db8e5cb8c4598c6b95ce62fdcbcb696353cd6",
	"flash_det": "c40d6c9bc1afff66e19012b0f23db8e5cb8c4598c6b95ce62fdcbcb696353cd6",
	"smoke_thrown": "c40d6c9bc1afff66e19012b0f23db8e5cb8c4598c6b95ce62fdcbcb696353cd6",
	"smoke_det": "c40d6c9bc1afff66e19012b0f23db8e5cb8c4598c6b95ce62fdcbcb696353cd6",
	"molotov_thrown": "c40d6c9bc1afff66e19012b0f23db8e5cb8c4598c6b95ce62fdcbcb696353cd6",
	"molotov_det": "c40d6c9bc1afff66e19012b0f23db8e5cb8c4598c6b95ce62fdcbcb696353cd6",
	"decoy_thrown": "c40d6c9bc1afff66e19012b0f23db8e5cb8c4598c6b95ce62fdcbcb696353cd6",
	"decoy_det": "c40d6c9bc1afff66e19012b0f23db8e5cb8c4598c6b95ce62fdcbcb696353cd6",
}
