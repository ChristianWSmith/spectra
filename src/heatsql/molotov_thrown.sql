-- Molotov or incendiary grenade thrown: where the grenade was thrown from (the thrower's position at the throw), the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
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
WHERE e.match_id = :match_id AND e.kind = 'grenade_throw' AND e.weapon IN ('Molotov', 'Incendiary Grenade')
ORDER BY e.seq
