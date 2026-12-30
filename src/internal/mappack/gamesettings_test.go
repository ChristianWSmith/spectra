package mappack

import (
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

func TestParseCfgSettingsNormalAndCommented(t *testing.T) {
	got, err := parseCfgSettings([]byte(cfgFixture), testNames)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got[models.GameSettingLossBonus] != 1400 || got[models.GameSettingLossBonusStep] != 500 {
		t.Errorf("got %v, want 1400 and 500", got)
	}
	if len(got) != 2 {
		t.Errorf("got %d settings, want only the two requested: %v", len(got), got)
	}
}

func TestParseCfgSettingsCommentKeepsQuotedSlashes(t *testing.T) {
	body := "cash_team_loser_bonus 1400 // \"quoted\" 9\n" +
		"cash_team_loser_bonus_consecutive_rounds \"500 // not a comment\"\n"
	if _, err := parseCfgSettings([]byte(body), testNames); err == nil {
		t.Error("a quoted value with spaces must be malformed, not an integer")
	}
	body = "cash_team_loser_bonus \"1400\" // ok\ncash_team_loser_bonus_consecutive_rounds 500\n"
	got, err := parseCfgSettings([]byte(body), testNames)
	if err != nil || got[models.GameSettingLossBonus] != 1400 {
		t.Fatalf("quoted integer with a trailing comment: %v %v", got, err)
	}
}

func TestParseCfgSettingsMissing(t *testing.T) {
	body := "cash_team_loser_bonus 1400\n"
	_, err := parseCfgSettings([]byte(body), testNames)
	if err == nil || !strings.Contains(err.Error(), models.GameSettingLossBonusStep) {
		t.Fatalf("missing step: err = %v, want an error naming it", err)
	}
	if _, err := parseCfgSettings(nil, testNames); err == nil {
		t.Error("an empty file must be an error")
	}
}

func TestParseCfgSettingsMalformed(t *testing.T) {
	cases := map[string]string{
		"non-numeric":  "cash_team_loser_bonus abc\ncash_team_loser_bonus_consecutive_rounds 500\n",
		"float":        "cash_team_loser_bonus 1400.0\ncash_team_loser_bonus_consecutive_rounds 500\n",
		"two values":   "cash_team_loser_bonus 1400 500\ncash_team_loser_bonus_consecutive_rounds 500\n",
		"no value":     "cash_team_loser_bonus\ncash_team_loser_bonus_consecutive_rounds 500\n",
		"unterminated": "cash_team_loser_bonus \"1400\ncash_team_loser_bonus_consecutive_rounds 500\n",
		"duplicate":    "cash_team_loser_bonus 1400\ncash_team_loser_bonus 1400\ncash_team_loser_bonus_consecutive_rounds 500\n",
		"empty value":  "cash_team_loser_bonus \"\"\ncash_team_loser_bonus_consecutive_rounds 500\n",
	}
	for name, body := range cases {
		if _, err := parseCfgSettings([]byte(body), testNames); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestParseCfgSettingsNegativeInteger(t *testing.T) {
	body := "cash_team_loser_bonus -5\ncash_team_loser_bonus_consecutive_rounds 0\n"
	got, err := parseCfgSettings([]byte(body), testNames)
	if err != nil || got[models.GameSettingLossBonus] != -5 {
		t.Fatalf("negative integer: %v %v", got, err)
	}
}

// TestGameSettingsRealInstall reads the install's competitive config through the real
// extraction path. Skipped without a CS2 install.
func TestGameSettingsRealInstall(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install")
	}
	got, err := ExtractGameSettings(cs2)
	if err != nil {
		t.Fatalf("extract game settings: %v", err)
	}
	if got[models.GameSettingLossBonus] != 1400 || got[models.GameSettingLossBonusStep] != 500 {
		t.Errorf("game settings = %v, want the competitive 1400 and 500", got)
	}
	weapons, err := weaponsRoot(cs2)
	if err != nil {
		t.Fatalf("weapons: %v", err)
	}
	if reach, err := heBlastReachFromTree(weapons); err != nil || reach != 350 {
		t.Errorf("HE blast reach = %d (%v), want 350", reach, err)
	}
}

// TestHEBlastReachFromTree: the HE grenade's m_flRange is read through its _base chain and
// must be a positive whole number; a missing or fractional value is an error.
func TestHEBlastReachFromTree(t *testing.T) {
	ok := map[string]any{
		"weapon_hegrenade":    map[string]any{"_base": "weapon_base_grenade"},
		"weapon_base_grenade": map[string]any{"m_flRange": []any{float64(350)}},
	}
	if reach, err := heBlastReachFromTree(ok); err != nil || reach != 350 {
		t.Errorf("inherited range = %d (%v), want 350", reach, err)
	}
	frac := map[string]any{"weapon_hegrenade": map[string]any{"m_flRange": 350.5}}
	if _, err := heBlastReachFromTree(frac); err == nil {
		t.Error("a fractional range must be an error")
	}
	if _, err := heBlastReachFromTree(map[string]any{"weapon_hegrenade": map[string]any{}}); err == nil {
		t.Error("a missing range must be an error")
	}
	if _, err := heBlastReachFromTree(map[string]any{"weapon_hegrenade": map[string]any{"m_flRange": 0.0}}); err == nil {
		t.Error("a zero range must be an error")
	}
}
