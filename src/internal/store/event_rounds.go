package store

import (
	"database/sql"
	"fmt"
)

// RoundTable is one table whose rows carry a round the RoundAttribution derivation
// attributes: the import stores the round that was open at dispatch (observed_round)
// and analysis writes the attributed round (round).
type RoundTable struct {
	// Name is the table.
	Name string
	// Key is the row key the update writes by (events.seq, chat.id, the rowid of the
	// tables with no key column).
	Key string
	// Kind is the column the kill and damage exception reads ("" = no kind column:
	// every row is attributed by its tick alone).
	Kind string
}

// RoundTables are the four round-carrying tables, in the order the derivation writes them.
var RoundTables = []RoundTable{
	{Name: "events", Key: "seq", Kind: "kind"},
	{Name: "generic_events", Key: "rowid"},
	{Name: "chat", Key: "id"},
	{Name: "sound_events", Key: "rowid"},
}

// RoundRow is one stored row's round facts: its key, its tick, its kind ("" when the
// table has none) and the round that was open when it was dispatched.
type RoundRow struct {
	Key      int64
	Tick     int
	Kind     string
	Observed int
}

// RoundRowsTx reads every imported row of one round table for one match, in key order.
// A row with no observed round (observed_round 0: a row written outside the importer,
// such as a test seed) is not an import fact, so it is left to keep its stored round.
func RoundRowsTx(tx *sql.Tx, t RoundTable, matchID int64) ([]RoundRow, error) {
	kind := "''"
	if t.Kind != "" {
		kind = t.Kind
	}
	q := fmt.Sprintf(`SELECT %s, tick, %s, observed_round FROM %s WHERE match_id = ? AND observed_round > 0 ORDER BY %s`, t.Key, kind, t.Name, t.Key)
	rows, err := tx.Query(q, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the %s rounds: %w", t.Name, err)
	}
	defer func() { _ = rows.Close() }()
	var out []RoundRow
	for rows.Next() {
		var r RoundRow
		if err := rows.Scan(&r.Key, &r.Tick, &r.Kind, &r.Observed); err != nil {
			return nil, fmt.Errorf("couldn't read the %s rounds: %w", t.Name, err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the %s rounds: %w", t.Name, err)
	}
	return out, nil
}

// RoundStartTicksTx maps each stored round number of one match to its start tick.
func RoundStartTicksTx(tx *sql.Tx, matchID int64) (map[int]int, error) {
	rows, err := tx.Query(`SELECT number, start_tick FROM rounds WHERE match_id = ?`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the round starts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int]int{}
	for rows.Next() {
		var n, start int
		if err := rows.Scan(&n, &start); err != nil {
			return nil, fmt.Errorf("couldn't read the round starts: %w", err)
		}
		out[n] = start
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the round starts: %w", err)
	}
	return out, nil
}

// ReplaceRoundsTx writes the attributed round of every row of one round table for one
// match (its round column). rounds[i] belongs to the row rows[i].
func ReplaceRoundsTx(tx *sql.Tx, t RoundTable, matchID int64, rows []RoundRow, rounds []int) error {
	if len(rounds) != len(rows) {
		return fmt.Errorf("couldn't save the %s rounds: %d rounds for %d rows", t.Name, len(rounds), len(rows))
	}
	stmt, err := tx.Prepare(fmt.Sprintf(`UPDATE %s SET round = ? WHERE match_id = ? AND %s = ?`, t.Name, t.Key))
	if err != nil {
		return fmt.Errorf("couldn't save the %s rounds: %w", t.Name, err)
	}
	defer func() { _ = stmt.Close() }()
	for i, r := range rows {
		if _, err := stmt.Exec(rounds[i], matchID, r.Key); err != nil {
			return fmt.Errorf("couldn't save the %s rounds: %w", t.Name, err)
		}
	}
	return nil
}
