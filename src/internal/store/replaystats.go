package store

import "fmt"

// ScoreKill is one live kill's stored credit (kill_credit joined to its event):
// the three scoreboard fold inputs the replay's live K/D/A reads. CountsAsKill
// and CountsAsDeath are the stored flags; Assister is the assist credit when
// AssistKind is "plain" (a flash assist credits nobody on the scoreboard).
type ScoreKill struct {
	Seq           int
	Tick          int
	Attacker      string
	Victim        string
	Assister      string
	CountsAsKill  bool
	CountsAsDeath bool
	AssistKind    string
}

// ScoreDamage is one counted damage event (damage_credit counts = 1, live):
// the capped damage the scoreboard's DMG and ADR sum, by attacker.
type ScoreDamage struct {
	Seq      int
	Tick     int
	Attacker string
	Amount   int
}

// ScoreKills returns the live kills of one match with their stored credit, in
// seq order. This is the scoreboard's k CTE (killsCountedCTEOver) read whole:
// the rule (which kills count, who is credited) stays in kill_credit.
func (s *Store) ScoreKills(matchID int64) ([]ScoreKill, error) {
	rows, err := s.rdb().Query(`SELECT e.seq, e.tick, e.attacker, e.victim, e.assister,
		kc.counts_as_kill, kc.counts_as_death, kc.assist_kind
		FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq
		WHERE e.match_id = ? ORDER BY e.seq`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the kill credit: %w", err)
	}
	defer rows.Close()
	var out []ScoreKill
	for rows.Next() {
		var k ScoreKill
		if err := rows.Scan(&k.Seq, &k.Tick, &k.Attacker, &k.Victim, &k.Assister,
			&k.CountsAsKill, &k.CountsAsDeath, &k.AssistKind); err != nil {
			return nil, fmt.Errorf("couldn't load the kill credit: %w", err)
		}
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the kill credit: %w", err)
	}
	return out, nil
}

// ScoreDamages returns the counted live damage of one match in seq order: the
// scoreboard's edmg CTE (damageCountedCTEOver: dc.counts = 1, post-match rows
// out) read whole.
func (s *Store) ScoreDamages(matchID int64) ([]ScoreDamage, error) {
	rows, err := s.rdb().Query(`SELECT e.seq, e.tick, e.attacker, dc.capped_dmg
		FROM events e JOIN damage_credit dc ON dc.match_id = e.match_id AND dc.seq = e.seq
		WHERE e.match_id = ? AND e.kind = 'damage' AND e.post_match = 0 AND dc.counts = 1
		ORDER BY e.seq`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the counted damage: %w", err)
	}
	defer rows.Close()
	var out []ScoreDamage
	for rows.Next() {
		var d ScoreDamage
		if err := rows.Scan(&d.Seq, &d.Tick, &d.Attacker, &d.Amount); err != nil {
			return nil, fmt.Errorf("couldn't load the counted damage: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the counted damage: %w", err)
	}
	return out, nil
}
