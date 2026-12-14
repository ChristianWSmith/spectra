package sidecar

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// sampleRows is the rows.json fixture's content: a kill with a position, a
// grenade with an entity and a weapon pickup with its stored cat, so every
// column kind is written at least once (null included: the non-pickup rows
// carry no cat).
func sampleRows() []RowFact {
	x, y, z := 1.5, -2.25, 0.0
	airTrue := true
	ent := 42
	return []RowFact{
		{Seq: 1, Tick: 10, Round: 1, Kind: "kill", Attacker: "76561198000000001", AttackerName: "a", Victim: "76561198000000002", VictimName: "b",
			Weapon: "ak47", Headshot: true, PostMatch: true, Distance: 12.5, Dmg: 100, Site: "A",
			PosX: &x, PosY: &y, PosZ: &z, AttackerPosX: &x, Entity: nil},
		{Seq: 2, Tick: 20, Round: 1, Kind: "grenade", Attacker: "76561198000000001", Weapon: "Smoke Grenade", AttackerInAir: &airTrue, Wallbang: true, Entity: &ent},
		{Seq: 3, Tick: 30, Round: 1, Kind: "weapon_pickup", Attacker: "76561198000000002", Weapon: "AK-47", Cat: "gun"},
	}
}

// rowsFixture is the committed rows.json of sampleRows, read by the frontend
// test (eventstream.test.js) so the JS decoder is pinned to the Go encoder.
const rowsFixture = "../../frontend/src/lib/replay/testdata/rows-sample.json"

func TestRowsRoundTrip(t *testing.T) {
	rows := sampleRows()
	raw, err := EncodeRows(rows)
	if err != nil {
		t.Fatal(err)
	}
	again, err := EncodeRows(rows)
	if err != nil || string(again) != string(raw) {
		t.Fatalf("EncodeRows is not deterministic")
	}
	got, err := decodeRowsForTest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, rows) {
		t.Fatalf("round trip changed the rows:\n got %+v\nwant %+v", got, rows)
	}
}

// TestRowsFixtureMatchesEncoder pins the committed fixture to EncodeRows, so
// the frontend's expandRows test reads exactly what the import writes.
// Regenerate deliberately with ROWS_FIXTURE_UPDATE=1.
func TestRowsFixtureMatchesEncoder(t *testing.T) {
	want, err := EncodeRows(sampleRows())
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("ROWS_FIXTURE_UPDATE") != "" {
		if err := os.WriteFile(rowsFixture, want, 0o644); err != nil { //nolint:gosec // test fixture
			t.Fatalf("write fixture: %v", err)
		}
		t.Logf("wrote %s", rowsFixture)
		return
	}
	got, err := os.ReadFile(rowsFixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("rows fixture drifted from EncodeRows; regenerate %s (ROWS_FIXTURE_UPDATE=1):\n got %s\nwant %s", rowsFixture, got, want)
	}
}

// decodeRowsForTest is EncodeRows' inverse, test-only: production reads
// rows.json in the frontend (expandRows). It is the oracle the round trip and
// the golden check decode with.
func decodeRowsForTest(raw []byte) ([]RowFact, error) {
	var doc rowsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("couldn't decode the replay rows: %w", err)
	}
	str := func(v any) (string, error) {
		f, ok := v.(float64)
		if !ok || int(f) < 0 || int(f) >= len(doc.S) {
			return "", fmt.Errorf("replay rows: string index %v out of range", v)
		}
		return doc.S[int(f)], nil
	}
	num := func(v any) float64 {
		f, _ := v.(float64)
		return f
	}
	optNum := func(v any) *float64 {
		f, ok := v.(float64)
		if !ok {
			return nil
		}
		return &f
	}
	out := make([]RowFact, 0, len(doc.Rows))
	for _, r := range doc.Rows {
		if len(r) != 24 {
			return nil, fmt.Errorf("replay rows: a row has %d columns, want 24", len(r))
		}
		var f RowFact
		f.Seq, f.Tick, f.Round = int(num(r[0])), int(num(r[1])), int(num(r[2]))
		var err error
		if f.Kind, err = str(r[3]); err != nil {
			return nil, err
		}
		if f.Attacker, err = str(r[4]); err != nil {
			return nil, err
		}
		if f.AttackerName, err = str(r[5]); err != nil {
			return nil, err
		}
		if f.Victim, err = str(r[6]); err != nil {
			return nil, err
		}
		if f.VictimName, err = str(r[7]); err != nil {
			return nil, err
		}
		if f.Assister, err = str(r[8]); err != nil {
			return nil, err
		}
		if f.AssisterName, err = str(r[9]); err != nil {
			return nil, err
		}
		if f.Weapon, err = str(r[10]); err != nil {
			return nil, err
		}
		flags := int(num(r[11]))
		f.Headshot = flags&rowFlagHeadshot != 0
		f.Wallbang = flags&rowFlagWallbang != 0
		f.Noscope = flags&rowFlagNoscope != 0
		if flags&rowFlagAttackerInAirKnown != 0 {
			inAir := flags&rowFlagAttackerInAir != 0
			f.AttackerInAir = &inAir
		}
		f.PostMatch = flags&rowFlagPostMatch != 0
		f.Distance = num(r[12])
		if f.Hitgroup, err = str(r[13]); err != nil {
			return nil, err
		}
		f.Dmg = int(num(r[14]))
		if f.Site, err = str(r[15]); err != nil {
			return nil, err
		}
		f.PosX, f.PosY, f.PosZ = optNum(r[16]), optNum(r[17]), optNum(r[18])
		f.AttackerPosX, f.AttackerPosY, f.AttackerPosZ = optNum(r[19]), optNum(r[20]), optNum(r[21])
		if e := optNum(r[22]); e != nil {
			n := int(*e)
			f.Entity = &n
		}
		if r[23] != nil { // null = no cat (a non-pickup row)
			if f.Cat, err = str(r[23]); err != nil {
				return nil, err
			}
		}
		out = append(out, f)
	}
	return out, nil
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
