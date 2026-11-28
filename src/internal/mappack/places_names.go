package mappack

import (
	"bytes"
	"fmt"
	"path/filepath"
)

// placeNamesEntry is the localisation file inside pak01_dir.vpk that carries
// the zone display names.
const placeNamesEntry = "resource/csgo_english.txt"

// PlaceNames reads resource/csgo_english.txt from the CS2 pak01_dir.vpk
// (cs2 is the csgo directory) and returns the entries of its "Tokens" block
// as key -> display value. Zone keys such as "LongDoors" -> "Long Doors" are
// among them; DisplayPlaceName looks a raw place_name up in this map.
func PlaceNames(cs2 string) (map[string]string, error) {
	v, err := openVPK(filepath.Join(cs2, "pak01_dir.vpk"))
	if err != nil {
		return nil, err
	}
	defer v.close()
	data, found, err := v.read(placeNamesEntry)
	if err != nil {
		return nil, fmt.Errorf("places: read %s: %w", placeNamesEntry, err)
	}
	if !found {
		return nil, fmt.Errorf("places: %s not in pak01_dir.vpk", placeNamesEntry)
	}
	return parseLocalisationTokens(data)
}

// parseLocalisationTokens parses csgo_english.txt bytes and returns the
// string entries of the top-level "Tokens" block. A leading UTF-8 BOM is
// stripped first; parseKV does not accept one.
func parseLocalisationTokens(data []byte) (map[string]string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	root, err := parseKV(data)
	if err != nil {
		return nil, fmt.Errorf("places: parse %s: %w", placeNamesEntry, err)
	}
	// The file is { "lang" { "Language" "english" "Tokens" { ... } } }.
	lang, _ := root["lang"].(map[string]kvValue)
	tokens, _ := lang["Tokens"].(map[string]kvValue)
	if tokens == nil {
		return nil, fmt.Errorf("places: %s has no lang/Tokens block", placeNamesEntry)
	}
	out := make(map[string]string, len(tokens))
	for k, val := range tokens {
		if s, ok := val.(string); ok {
			out[k] = s
		}
	}
	return out, nil
}

// DisplayPlaceName returns the localised name for a raw place_name when names
// has one, otherwise the raw name unchanged. Pure; no I/O.
func DisplayPlaceName(raw string, names map[string]string) string {
	if s, ok := names[raw]; ok {
		return s
	}
	return raw
}
