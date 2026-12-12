package metrics

// fixtureVerdictSQL fills round_side_classes.verdict for the rows a fixture inserted with classes
// only. The verdict is stored at analyze time (analytics.buyVerdict); a fixture that writes classes
// directly must store the same verdict the rule gives, or the role metrics read it as unknown. The
// rank is the buy hierarchy pistol < eco < hero < force < full; a row whose class or opposite class is
// unknown stays NULL. Append it to a fixture statement that inserts round_side_classes rows.
const fixtureVerdictSQL = `
UPDATE round_side_classes SET verdict = (SELECT CASE
  WHEN (CASE round_side_classes.class WHEN 'pistol' THEN 0 WHEN 'eco' THEN 1 WHEN 'hero' THEN 2 WHEN 'force' THEN 3 WHEN 'full' THEN 4 END) IS NULL
    OR (CASE opp.class WHEN 'pistol' THEN 0 WHEN 'eco' THEN 1 WHEN 'hero' THEN 2 WHEN 'force' THEN 3 WHEN 'full' THEN 4 END) IS NULL THEN NULL
  WHEN (CASE round_side_classes.class WHEN 'pistol' THEN 0 WHEN 'eco' THEN 1 WHEN 'hero' THEN 2 WHEN 'force' THEN 3 WHEN 'full' THEN 4 END)
    > (CASE opp.class WHEN 'pistol' THEN 0 WHEN 'eco' THEN 1 WHEN 'hero' THEN 2 WHEN 'force' THEN 3 WHEN 'full' THEN 4 END) THEN 'favorite'
  WHEN (CASE round_side_classes.class WHEN 'pistol' THEN 0 WHEN 'eco' THEN 1 WHEN 'hero' THEN 2 WHEN 'force' THEN 3 WHEN 'full' THEN 4 END)
    < (CASE opp.class WHEN 'pistol' THEN 0 WHEN 'eco' THEN 1 WHEN 'hero' THEN 2 WHEN 'force' THEN 3 WHEN 'full' THEN 4 END) THEN 'underdog'
  ELSE 'even' END
  FROM round_side_classes AS opp
  WHERE opp.match_id = round_side_classes.match_id AND opp.round = round_side_classes.round
    AND opp.side = CASE round_side_classes.side WHEN 'ct' THEN 't' ELSE 'ct' END);
`
