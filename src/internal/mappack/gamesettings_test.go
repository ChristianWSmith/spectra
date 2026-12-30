package mappack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// cfgFixture is a competitive-style cfg body: CRLF endings, tabs, full-line and trailing
// comments, a quoted value and unrelated lines the reader must ignore.
const cfgFixture = "// the competitive config\r\n" +
	"bot_chatter\t\tnormal\r\n" +
	"cash_team_loser_bonus\t\t\t1400\r\n" +
	"mp_starting_losses\t1 // half start\r\n" +
	"cash_team_loser_bonus_consecutive_rounds\t\"500\"\r\n"

var testNames = []string{models.GameSettingLossBonus, models.GameSettingLossBonusStep}

// noteNaming reports whether some note names the setting.
func noteNaming(notes []string, name string) bool {
	for _, n := range notes {
		if strings.Contains(n, name) {
			return true
		}
	}
	return false
}

func TestParseCfgSettingsNormalAndCommented(t *testing.T) {
	got, notes := parseCfgSettings([]byte(cfgFixture), testNames)
	if got[models.GameSettingLossBonus] != 1400 || got[models.GameSettingLossBonusStep] != 500 {
		t.Errorf("got %v, want 1400 and 500", got)
	}
	if len(got) != 2 || len(notes) != 0 {
		t.Errorf("got %d settings and notes %v, want the two requested and no notes", len(got), notes)
	}
}

func TestParseCfgSettingsCommentKeepsQuotedSlashes(t *testing.T) {
	// A "//" inside quotes is not a comment, so the quoted value is not an integer: absent, noted.
	body := "cash_team_loser_bonus 1400 // ok\ncash_team_loser_bonus_consecutive_rounds \"500 // not a comment\"\n"
	got, notes := parseCfgSettings([]byte(body), testNames)
	if got[models.GameSettingLossBonus] != 1400 {
		t.Errorf("base = %v, want 1400", got)
	}
	if _, ok := got[models.GameSettingLossBonusStep]; ok || !noteNaming(notes, models.GameSettingLossBonusStep) {
		t.Errorf("step = %v with notes %v, want absent and noted", got, notes)
	}
}

func TestParseCfgSettingsMissingIsNoted(t *testing.T) {
	got, notes := parseCfgSettings([]byte("cash_team_loser_bonus 1400\n"), testNames)
	if _, ok := got[models.GameSettingLossBonusStep]; ok {
		t.Errorf("missing step reported a value: %v", got)
	}
	if got[models.GameSettingLossBonus] != 1400 || !noteNaming(notes, models.GameSettingLossBonusStep) {
		t.Errorf("got %v, notes %v: want base kept and the missing step noted", got, notes)
	}
	got, notes = parseCfgSettings(nil, testNames)
	if len(got) != 0 || len(notes) != len(testNames) {
		t.Errorf("empty file: got %v, notes %v", got, notes)
	}
}

func TestParseCfgSettingsMalformedIsAbsentAndNoted(t *testing.T) {
	cases := map[string]string{
		"non-numeric":  "cash_team_loser_bonus abc\n",
		"float":        "cash_team_loser_bonus 1400.0\n",
		"no value":     "cash_team_loser_bonus\n",
		"unterminated": "cash_team_loser_bonus \"1400\n",
		"empty value":  "cash_team_loser_bonus \"\"\n",
	}
	for name, line := range cases {
		got, notes := parseCfgSettings([]byte(line+"cash_team_loser_bonus_consecutive_rounds 500\n"), testNames)
		if _, ok := got[models.GameSettingLossBonus]; ok || !noteNaming(notes, models.GameSettingLossBonus) {
			t.Errorf("%s: got %v, notes %v: want the base absent and noted", name, got, notes)
		}
		if got[models.GameSettingLossBonusStep] != 500 {
			t.Errorf("%s: the other setting was lost: %v", name, got)
		}
	}
}

func TestParseCfgSettingsExtraWordsTakeTheValue(t *testing.T) {
	got, notes := parseCfgSettings([]byte("cash_team_loser_bonus 1400 extra words\ncash_team_loser_bonus_consecutive_rounds 500\n"), testNames)
	if got[models.GameSettingLossBonus] != 1400 || len(notes) != 0 {
		t.Errorf("got %v, notes %v: want 1400 with no notes", got, notes)
	}
}

func TestParseCfgSettingsLastLineWins(t *testing.T) {
	body := "cash_team_loser_bonus 1400\ncash_team_loser_bonus 1200\ncash_team_loser_bonus_consecutive_rounds 500\ncash_team_loser_bonus_consecutive_rounds nope\n"
	got, notes := parseCfgSettings([]byte(body), testNames)
	if got[models.GameSettingLossBonus] != 1200 {
		t.Errorf("base = %v, want the last line's 1200", got)
	}
	if _, ok := got[models.GameSettingLossBonusStep]; ok || !noteNaming(notes, models.GameSettingLossBonusStep) {
		t.Errorf("a last line without a value must leave the setting absent and noted: %v %v", got, notes)
	}
}

func TestParseCfgSettingsNegativeInteger(t *testing.T) {
	got, _ := parseCfgSettings([]byte("cash_team_loser_bonus -5\ncash_team_loser_bonus_consecutive_rounds 0\n"), testNames)
	if got[models.GameSettingLossBonus] != -5 || got[models.GameSettingLossBonusStep] != 0 {
		t.Errorf("negative/zero integers: %v", got)
	}
}

func TestExtractGameSettingsMissingFileIsNoted(t *testing.T) {
	got, notes := ExtractGameSettings(t.TempDir())
	if len(got) != 0 || len(notes) == 0 {
		t.Errorf("no install file: got %v, notes %v; want nothing read and a note", got, notes)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "cfg"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, competitiveCfgRel), []byte(cfgFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	got, notes = ExtractGameSettings(dir)
	if got[models.GameSettingLossBonus] != 1400 || len(notes) != 0 {
		t.Errorf("fixture file: got %v, notes %v", got, notes)
	}
}

// TestHEBlastReachFromTree: the HE grenade's m_flRange is read through its _base chain;
// a missing or non-positive range is absent, and a fractional one rounds to the nearest unit.
func TestHEBlastReachFromTree(t *testing.T) {
	ok := map[string]any{
		"weapon_hegrenade":    map[string]any{"_base": "weapon_base_grenade"},
		"weapon_base_grenade": map[string]any{"m_flRange": []any{float64(350)}},
	}
	if reach, found := heBlastReachFromTree(ok); !found || reach != 350 {
		t.Errorf("inherited range = %d (%v), want 350", reach, found)
	}
	frac := map[string]any{"weapon_hegrenade": map[string]any{"m_flRange": 350.4}}
	if reach, found := heBlastReachFromTree(frac); !found || reach != 350 {
		t.Errorf("fractional range = %d (%v), want 350 (nearest unit)", reach, found)
	}
	for name, tree := range map[string]map[string]any{
		"missing":  {"weapon_hegrenade": map[string]any{}},
		"zero":     {"weapon_hegrenade": map[string]any{"m_flRange": 0.0}},
		"negative": {"weapon_hegrenade": map[string]any{"m_flRange": -3.0}},
	} {
		if _, found := heBlastReachFromTree(tree); found {
			t.Errorf("%s range reported a reach", name)
		}
	}
}

// TestGameSettingsRealInstall fails loudly when the installed game no longer carries the
// values the app is built on (the loss bonus amounts and the HE blast reach). Skipped
// without a CS2 install.
func TestGameSettingsRealInstall(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install")
	}
	got, notes := ExtractGameSettings(cs2)
	weapons, err := weaponsRoot(cs2)
	if err != nil {
		t.Fatalf("weapons: %v", err)
	}
	reach, found := heBlastReachFromTree(weapons)
	if found {
		got[models.GameSettingHEBlastReach] = reach
	}
	want := map[string]int{
		models.GameSettingLossBonus:     1400,
		models.GameSettingLossBonusStep: 500,
		models.GameSettingHEBlastReach:  350,
	}
	for name, v := range want {
		if got[name] != v {
			t.Errorf("%s = %d (present %v), want %d: the install changed; check the CS2 data", name, got[name], got[name] != 0, v)
		}
	}
	if len(notes) != 0 {
		t.Errorf("the install reads with notes: %v", notes)
	}
}
