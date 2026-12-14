// Pins the generic-event labeler (eventlabels.js): the shapes the import's
// labeler handled before this moved to Replay.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { labelGenericEvent } from './eventlabels.js';

test('labelGenericEvent: the known shapes and the compact fallback', () => {
  const cases = [
    ['player_team', '{"name":"donk","oldteam":"2","team":"3"}', 'donk', 'team 2 → 3'],
    ['player_team', '{"name":"donk","team":"2"}', 'donk', 'team → 2'],
    ['player_team', '{"name":"donk","userid":4}', 'donk', 'userid=4'],
    ['anything_goes', '{"userid":3,"weapon":"ak47"}', '', 'userid=3 weapon=ak47'],
    ['anything_goes', '{"name":"karrigan","userid":3}', 'karrigan', 'userid=3'],
    ['anything_goes', 'not-json', '', ''],
    ['anything_goes', '', '', ''],
    ['anything_goes', '[1,2]', '', ''],
  ];
  for (const [name, payload, who, label] of cases) {
    assert.deepEqual(labelGenericEvent(name, payload), { who, label }, `${name} ${payload}`);
  }
});

test('labelGenericEvent: server_cvar never takes a player; "name" is the convar', () => {
  assert.deepEqual(labelGenericEvent('server_cvar', '{"name":"sv_cheats","value":"0"}'), { who: '', label: 'sv_cheats = 0' });
  assert.deepEqual(labelGenericEvent('server_cvar', '{"cvarname":"mp_x","cvarvalue":"1"}'), { who: '', label: 'mp_x = 1' });
  assert.deepEqual(
    labelGenericEvent('server_cvar', '{"convars":{"b":"2","a":"1"}}'),
    { who: '', label: 'a=1, b=2' },
    'the map shape joins sorted pairs',
  );
});
