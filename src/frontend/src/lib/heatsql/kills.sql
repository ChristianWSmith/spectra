-- Kills: where each kill happened. A kill is plotted where the killer stood when it
-- happened (the attacker's own position, apos_x/apos_y/apos_z), and the event's
-- position is used when the killer's is not recorded. A kill with no position at all
-- is not plotted. The subject is the killer, so the player filter and the team
-- filter read the killer.
SELECT e.match_id,
  e.round,
  CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_x ELSE e.pos_x END AS x,
  CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_y ELSE e.pos_y END AS y,
  CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_z ELSE e.pos_z END AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'kill'
ORDER BY e.seq
