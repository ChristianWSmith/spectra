package sidecar

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestRowsRoundTrip(t *testing.T) {
	x, y, z := 1.5, -2.25, 0.0
	ent := 42
	rows := []RowFact{
		{Seq: 1, Tick: 10, Round: 1, Kind: "kill", Attacker: "76561198000000001", AttackerName: "a", Victim: "76561198000000002", VictimName: "b",
			Weapon: "ak47", Headshot: true, PostMatch: true, Distance: 12.5, Dmg: 100, Site: "A",
			PosX: &x, PosY: &y, PosZ: &z, AttackerPosX: &x, Entity: nil},
		{Seq: 2, Tick: 20, Round: 1, Kind: "grenade", Attacker: "76561198000000001", Weapon: "Smoke Grenade", AttackerInAir: true, Wallbang: true, Entity: &ent},
	}
	raw, err := EncodeRows(rows)
	if err != nil {
		t.Fatal(err)
	}
	again, err := EncodeRows(rows)
	if err != nil || string(again) != string(raw) {
		t.Fatalf("EncodeRows is not deterministic")
	}
	got, err := DecodeRows(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, rows) {
		t.Fatalf("round trip changed the rows:\n got %+v\nwant %+v", got, rows)
	}
}

// TestReplayRowKindsMatchDrawKinds pins ReplayRowKinds to the frontend's
// DRAW_KINDS (lib/replay/landmarks.js): every draw kind but weapon_drop (a
// death_drops row, analysis) is in the stream, and the stream adds only the
// connection kinds (player_connect, bot_takeover) and blind that Replay reads
// from it outside the draw fetch.
func TestReplayRowKindsMatchDrawKinds(t *testing.T) {
	src, err := os.ReadFile("../../frontend/src/lib/replay/landmarks.js")
	if err != nil {
		t.Fatalf("read landmarks.js: %v", err)
	}
	s := string(src)
	start := strings.Index(s, "export const DRAW_KINDS = [")
	if start < 0 {
		t.Fatal("DRAW_KINDS not found in landmarks.js")
	}
	block := s[start:]
	block = block[:strings.Index(block, "];")]
	var draw []string
	// Entries are the array's own lines (`'kind',`); comment lines may name kinds too.
	for _, m := range regexp.MustCompile(`(?m)^\s*'([a-z_]+)',\s*$`).FindAllStringSubmatch(block, -1) {
		draw = append(draw, m[1])
	}
	if len(draw) == 0 {
		t.Fatal("no DRAW_KINDS entries parsed")
	}
	for _, k := range draw {
		if k == "weapon_drop" {
			continue
		}
		if !slices.Contains(ReplayRowKinds, k) {
			t.Errorf("DRAW_KINDS kind %q is missing from ReplayRowKinds", k)
		}
	}
	for _, k := range ReplayRowKinds {
		if k == "bot_takeover" || k == "blind" || k == "player_connect" {
			continue
		}
		if !slices.Contains(draw, k) {
			t.Errorf("ReplayRowKinds kind %q is not in DRAW_KINDS", k)
		}
	}
	if slices.Contains(ReplayRowKinds, "weapon_drop") {
		t.Error("weapon_drop (death_drops, analysis) must not be in ReplayRowKinds")
	}
}
