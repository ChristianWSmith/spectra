package mappack

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// competitiveCfgRel is the competitive mode's config, relative to the csgo directory (the
// loose file the install ships; read-only).
var competitiveCfgRel = filepath.Join("cfg", "gamemode_competitive.cfg")

// cfgIntegerPattern is the one value shape a read setting may take: a whole number, with an
// optional sign. Anything else (a float, a word, an empty value) is malformed.
var cfgIntegerPattern = regexp.MustCompile(`^-?[0-9]+$`)

// ExtractGameSettings reads the competitive game settings (gameSettingsNames) from the CS2
// install's gamemode_competitive.cfg (cs2 is the csgo directory). A missing file, a missing
// setting or a malformed one is an error: the extraction never guesses an amount.
func ExtractGameSettings(cs2 string) (map[string]int, error) {
	path := filepath.Join(cs2, competitiveCfgRel)
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("game settings: read %s: %w", path, err)
	}
	return parseCfgSettings(raw, models.CfgSettingKeys)
}

// The weapon data entry whose m_flRange is the HE blast reach.
const (
	heGrenadeEntry = "weapon_hegrenade"
	heRangeKey     = "m_flRange"
)

// heBlastReachFromTree returns the HE grenade's m_flRange from the decoded weapon data,
// walking the _base chain. It must be a positive whole number of world units: anything else
// is an error, never a rounded or defaulted reach.
func heBlastReachFromTree(root map[string]any) (int, error) {
	v, ok := resolveWeaponNumber(root, heGrenadeEntry, heRangeKey)
	if !ok {
		return 0, fmt.Errorf("weapons: %s has no %s", heGrenadeEntry, heRangeKey)
	}
	if v <= 0 || v != math.Trunc(v) {
		return 0, fmt.Errorf("weapons: %s %s = %v is not a positive whole number", heGrenadeEntry, heRangeKey, v)
	}
	return int(v), nil
}

// parseCfgSettings returns the integer value of each named setting in a Valve cfg body.
// Lines are "name value" pairs separated by whitespace; a value may be quoted; "//" starts a
// comment (outside quotes); CRLF line endings are accepted. Lines naming no requested setting
// are ignored. A requested setting that is absent, given twice, or whose line is not exactly
// "name value" with an integer value is an error.
func parseCfgSettings(body []byte, names []string) (map[string]int, error) {
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}
	out := make(map[string]int, len(names))
	for i, line := range strings.Split(string(body), "\n") {
		text := strings.TrimSpace(stripCfgComment(strings.TrimRight(line, "\r")))
		if text == "" {
			continue
		}
		fields := strings.Fields(text)
		if !want[fields[0]] {
			continue
		}
		name := fields[0]
		if len(fields) != 2 {
			return nil, fmt.Errorf("game settings: line %d: %s needs one value, got %q", i+1, name, text)
		}
		raw := fields[1]
		if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
			raw = raw[1 : len(raw)-1]
		}
		if !cfgIntegerPattern.MatchString(raw) {
			return nil, fmt.Errorf("game settings: line %d: %s has no integer value (%q)", i+1, name, fields[1])
		}
		v, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("game settings: line %d: %s: %w", i+1, name, err)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("game settings: %s is set twice", name)
		}
		out[name] = v
	}
	for _, n := range names {
		if _, ok := out[n]; !ok {
			return nil, fmt.Errorf("game settings: %s is not in gamemode_competitive.cfg", n)
		}
	}
	return out, nil
}

// stripCfgComment removes a trailing "//" comment that is not inside a quoted string.
func stripCfgComment(line string) string {
	quoted := false
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '"':
			quoted = !quoted
		case !quoted && line[i] == '/' && i+1 < len(line) && line[i+1] == '/':
			return line[:i]
		}
	}
	return line
}
