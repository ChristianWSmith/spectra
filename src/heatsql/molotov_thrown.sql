-- Molotov or incendiary grenade thrown: where the grenade was thrown from (the thrower's position at the throw), the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade_throw' AND e.weapon IN ('Molotov', 'Incendiary Grenade')
ORDER BY e.seq
