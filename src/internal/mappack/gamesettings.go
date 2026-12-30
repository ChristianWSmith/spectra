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
// optional sign. Anything else (a float, a word, an empty value) is not a value.
var cfgIntegerPattern = regexp.MustCompile(`^-?[0-9]+$`)

// ExtractGameSettings reads the competitive convars (models.CfgSettingKeys) from the CS2
// install's gamemode_competitive.cfg (cs2 is the csgo directory). A setting the file does
// not give a usable value for is ABSENT from the result, never guessed, and is named in
// notes: the rest of the read still stands (the game files change under CS2 updates). A
// missing file leaves every setting absent.
func ExtractGameSettings(cs2 string) (values map[string]int, notes []string) {
	path := filepath.Join(cs2, competitiveCfgRel)
	raw, err := os.ReadFile(path)
	if err != nil {
		return map[string]int{}, []string{fmt.Sprintf("game settings: %s could not be read (%v); the loss bonus amounts stay unknown", competitiveCfgRel, err)}
	}
	return parseCfgSettings(raw, models.CfgSettingKeys)
}

// parseCfgSettings returns the integer value of each named setting in a Valve cfg body and a
// note for each one without a usable value. Lines are "name value" pairs separated by
// whitespace; a value may be quoted; text after the value is ignored; "//" starts a comment
// (outside quotes); CRLF line endings are accepted. Lines naming no requested setting are
// ignored. The game executes a cfg top to bottom, so when a setting is given more than once
// the LAST line decides: a last line without an integer value leaves the setting absent.
func parseCfgSettings(body []byte, names []string) (map[string]int, []string) {
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}
	out := make(map[string]int, len(names))
	for _, line := range strings.Split(string(body), "\n") {
		text := strings.TrimSpace(stripCfgComment(strings.TrimRight(line, "\r")))
		fields := strings.Fields(text)
		if len(fields) == 0 || !want[fields[0]] {
			continue
		}
		name := fields[0]
		delete(out, name) // the last line decides, so a bad one clears an earlier value
		if len(fields) < 2 {
			continue
		}
		raw := fields[1]
		if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
			raw = raw[1 : len(raw)-1]
		}
		if !cfgIntegerPattern.MatchString(raw) {
			continue
		}
		v, err := strconv.Atoi(raw)
		if err != nil {
			continue
		}
		out[name] = v
	}
	var notes []string
	for _, n := range names {
		if _, ok := out[n]; !ok {
			notes = append(notes, fmt.Sprintf("game settings: %s has no usable integer value in %s; it stays unknown", n, competitiveCfgRel))
		}
	}
	return out, notes
}

// The weapon data entry whose m_flRange is the HE blast reach.
const (
	heGrenadeEntry = "weapon_hegrenade"
	heRangeKey     = "m_flRange"
)

// heBlastReachFromTree returns the HE grenade's m_flRange from the decoded weapon data,
// walking the _base chain, as a whole number of world units. A missing or non-positive
// range is absent (ok false). A fractional range is rounded to the nearest unit: the stored
// game value is an integer, and the blast reach is only drawn as a circle, so the unit
// rounding is below what a replay shows.
func heBlastReachFromTree(root map[string]any) (reach int, ok bool) {
	v, found := resolveWeaponNumber(root, heGrenadeEntry, heRangeKey)
	if !found {
		return 0, false
	}
	r := math.Round(v)
	if r <= 0 {
		return 0, false
	}
	return int(r), true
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
