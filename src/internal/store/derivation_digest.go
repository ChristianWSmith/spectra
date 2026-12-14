package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// MatchTableDigest is the golden-output pin's readback (analytics' derivation
// pin): a sha256 hex over the rows one match holds in one analysis table, each
// row rendered column by column and the rows sorted by that text, so the digest
// is independent of insertion and index order. The count is returned beside
// it. table must be an analysis table that names a producer (AnalysisProducers):
// the digest is a test readback, not a metric read, so it is confined to the
// tables the analytics derivations write.
func (s *Store) MatchTableDigest(table string, matchID int64) (string, int, error) {
	if c, ok := tableClasses[table]; !ok || len(c.Producers) == 0 {
		return "", 0, fmt.Errorf("table %q is not an analysis table", table)
	}
	// The matches table is keyed by its own id; every other analysis table carries match_id.
	key := "match_id"
	if table == "matches" {
		key = "id"
	}
	// A table with Owned columns is digested over those alone: its other columns
	// are ingest output (timestamps, the import's values) that no derivation writes.
	sel := "*"
	if owned := tableClasses[table].Owned; len(owned) > 0 {
		sel = strings.Join(owned, ", ")
	}
	rows, err := s.db.Query(`SELECT `+sel+` FROM `+table+` WHERE `+key+` = ?`, matchID)
	if err != nil {
		return "", 0, fmt.Errorf("couldn't read %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return "", 0, fmt.Errorf("couldn't read %s: %w", table, err)
	}
	var lines []string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return "", 0, fmt.Errorf("couldn't read %s: %w", table, err)
		}
		parts := make([]string, len(vals))
		for i, v := range vals {
			if v == nil {
				parts[i] = "NULL"
				continue
			}
			parts[i] = fmt.Sprintf("%T=%v", v, v)
		}
		lines = append(lines, strings.Join(parts, "\x1f"))
	}
	if err := rows.Err(); err != nil {
		return "", 0, fmt.Errorf("couldn't read %s: %w", table, err)
	}
	slices.Sort(lines)
	h := sha256.New()
	if _, err := fmt.Fprintf(h, "%s\n", table); err != nil {
		return "", 0, err
	}
	for _, l := range lines {
		if _, err := fmt.Fprintf(h, "%s\n", l); err != nil {
			return "", 0, err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), len(lines), nil
}
