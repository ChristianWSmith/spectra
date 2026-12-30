package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// ContentSHA256 returns a match's content hash (match_content_identity): the
// SHA-256 of the decompressed demo stream the import read. ErrNotFound when the
// match has no identity row.
func (s *Store) ContentSHA256(matchID int64) (string, error) {
	var sum string
	err := s.queryRow(`SELECT content_sha256 FROM match_content_identity WHERE match_id = ?`, matchID).Scan(&sum)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", ErrNotFound
	case err != nil:
		return "", fmt.Errorf("couldn't read the match's content identity: %w", err)
	}
	return sum, nil
}
