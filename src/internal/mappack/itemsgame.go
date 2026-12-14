package mappack

import (
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// itemsGameEntry is the item definition file inside pak01_dir.vpk. It is KeyValues TEXT (not a
// compiled vdata resource), and it holds each item's purchase restriction as a used_by_classes
// block on the item or on its prefab chain (verified against a real install 2026-12-13: the
// AK-47 prefab carries terrorists only, the MP9 counter-terrorists only, the flashbang both).
const itemsGameEntry = "scripts/items/items_game.txt"

// Keys of the KeyValues blocks the side read touches.
const (
	igKeyItemsGame   = "items_game"
	igKeyItems       = "items"
	igKeyPrefabs     = "prefabs"
	igKeyName        = "name"
	igKeyPrefab      = "prefab"
	igKeyUsedBy      = "used_by_classes"
	igClassTerror    = "terrorists"
	igClassCounterT  = "counter-terrorists"
	igPrefabMaxDepth = 16
)

// igBlock is one parsed KeyValues block: its scalar keys and its child blocks. A key that
// repeats keeps every block (items_game.txt repeats its "items" and "prefabs" sections).
type igBlock struct {
	values map[string]string
	blocks map[string][]*igBlock
}

// parseItemsGameKV parses KeyValues text into its root block (the file's top-level keys). Quoted strings
// and braces are the only tokens; a // comment runs to the end of its line.
func parseItemsGameKV(text string) (*igBlock, error) {
	toks, err := igTokens(text)
	if err != nil {
		return nil, err
	}
	pos := 0
	root, err := parseIGBlock(toks, &pos, false)
	if err != nil {
		return nil, err
	}
	return root, nil
}

// igTokens splits KeyValues text into quoted strings and the two braces.
func igTokens(text string) ([]string, error) {
	var toks []string
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '/' && i+1 < len(text) && text[i+1] == '/':
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case c == '{' || c == '}':
			toks = append(toks, string(c))
			i++
		case c == '"':
			end := strings.IndexByte(text[i+1:], '"')
			if end < 0 {
				return nil, fmt.Errorf("items_game: unterminated string at byte %d", i)
			}
			toks = append(toks, text[i+1:i+1+end])
			i += end + 2
		default:
			return nil, fmt.Errorf("items_game: unexpected %q at byte %d", c, i)
		}
	}
	return toks, nil
}

// parseIGBlock reads key/value pairs and child blocks until the closing brace (or the end of
// the tokens for the root block).
func parseIGBlock(toks []string, pos *int, nested bool) (*igBlock, error) {
	b := &igBlock{values: map[string]string{}, blocks: map[string][]*igBlock{}}
	for *pos < len(toks) {
		t := toks[*pos]
		if t == "}" {
			if !nested {
				return nil, fmt.Errorf("items_game: unbalanced closing brace")
			}
			*pos++
			return b, nil
		}
		if t == "{" {
			return nil, fmt.Errorf("items_game: block without a key")
		}
		key := t
		*pos++
		if *pos >= len(toks) {
			return nil, fmt.Errorf("items_game: key %q has no value", key)
		}
		if toks[*pos] == "{" {
			*pos++
			child, err := parseIGBlock(toks, pos, true)
			if err != nil {
				return nil, err
			}
			b.blocks[key] = append(b.blocks[key], child)
			continue
		}
		b.values[key] = toks[*pos]
		*pos++
	}
	if nested {
		return nil, fmt.Errorf("items_game: block is never closed")
	}
	return b, nil
}

// equipmentSidesFromText reads items_game.txt and returns, for every loadout item (the canonical
// ids of keys: models.EquipmentKeys, its values the game entry keys), the side that may BUY it: "t", "ct", or "" for both sides. An
// item whose entry is not in the file is an error (the layout changed; nothing is estimated).
func equipmentSidesFromText(text []byte, keys map[string]string) (map[string]string, error) {
	root, err := parseItemsGameKV(string(text))
	if err != nil {
		return nil, err
	}
	top := firstBlock(root, igKeyItemsGame)
	if top == nil {
		return nil, fmt.Errorf("items_game: no %s block", igKeyItemsGame)
	}
	// Every items and prefabs section is one table: a name is defined once in the file.
	items := map[string]*igBlock{}
	prefabs := map[string]*igBlock{}
	for _, sec := range top.blocks[igKeyItems] {
		for _, entries := range sec.blocks {
			for _, e := range entries {
				if n := e.values[igKeyName]; n != "" {
					items[n] = e
				}
			}
		}
	}
	for _, sec := range top.blocks[igKeyPrefabs] {
		for name, entries := range sec.blocks {
			if len(entries) > 0 {
				prefabs[name] = entries[0]
			}
		}
	}
	out := make(map[string]string, len(models.EquipmentKeys))
	for canonical, entry := range keys {
		item, ok := items[entry]
		if !ok {
			return nil, fmt.Errorf("items_game: no item entry for %s (%s)", canonical, entry)
		}
		side, ok := itemSide(item, prefabs, 0)
		if !ok {
			return nil, fmt.Errorf("items_game: no used_by_classes for %s (%s)", canonical, entry)
		}
		out[canonical] = side
	}
	return out, nil
}

// itemSide resolves an item's purchase side: its own used_by_classes block, else the first one
// on its prefab chain. A block with both classes (or neither) is "" (both sides).
func itemSide(item *igBlock, prefabs map[string]*igBlock, depth int) (string, bool) {
	if depth > igPrefabMaxDepth {
		return "", false
	}
	if used := firstBlock(item, igKeyUsedBy); used != nil {
		return sideOfUsedBy(used), true
	}
	for _, parent := range strings.Fields(item.values[igKeyPrefab]) {
		p, ok := prefabs[parent]
		if !ok {
			continue
		}
		if side, found := itemSide(p, prefabs, depth+1); found {
			return side, true
		}
	}
	return "", false
}

// sideOfUsedBy maps a used_by_classes block to the side that may buy: "t" for a terrorists-only
// item, "ct" for counter-terrorists-only, "" for both (or neither) of them.
func sideOfUsedBy(used *igBlock) string {
	t := used.values[igClassTerror] == "1"
	ct := used.values[igClassCounterT] == "1"
	switch {
	case t && !ct:
		return "t"
	case ct && !t:
		return "ct"
	}
	return ""
}

// firstBlock returns the first child block under key, nil when there is none.
func firstBlock(b *igBlock, key string) *igBlock {
	if list := b.blocks[key]; len(list) > 0 {
		return list[0]
	}
	return nil
}
