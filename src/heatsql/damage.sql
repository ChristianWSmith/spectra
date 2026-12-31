-- Damage: where each damage event happened, at the damaged player's position (pos_x/pos_y/pos_z).
-- An event with no position is not plotted. The subject is the damaged player (the victim), so the
-- player and team filters read the victim.
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.victim AS subject_key,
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
WHERE e.match_id = :match_id AND e.kind = 'damage'
ORDER BY e.seq
