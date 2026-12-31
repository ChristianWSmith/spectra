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
  e.attacker AS subject_key,
  e.id AS event_id,
  e.tick,
  e.seq,
  e.kind AS event_kind,
  e.attacker,
  COALESCE((SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.attacker), '') AS attacker_name,
  e.victim,
  COALESCE((SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.victim), '') AS victim_name,
  e.weapon,
  e.headshot,
  e.wallbang,
  e.through_smoke,
  e.attacker_blind,
  e.dmg,
  e.pos_x AS victim_x,
  e.pos_y AS victim_y,
  e.pos_z AS victim_z,
  e.apos_x AS attacker_x,
  e.apos_y AS attacker_y,
  e.apos_z AS attacker_z
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'kill'
ORDER BY e.seq
