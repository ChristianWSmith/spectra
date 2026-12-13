// Replay's saved landmark filter presets: the list, save and delete rules over
// one injected kvstore key (Replay-owned prefs; see lib/replay/prefs.js).
// Run: node --test src/lib/replay/savedfilters.test.js (from frontend/).
import test from 'node:test';
import assert from 'node:assert/strict';
import { savedFilterStore, SAVED_FILTERS_KEY } from './savedfilters.js';

function memoryKV(initial) {
  const data = new Map(initial !== undefined ? [[SAVED_FILTERS_KEY, initial]] : []);
  return {
    data,
    read: async (key) => data.get(key),
    write: async (key, value) => {
      data.set(key, JSON.parse(JSON.stringify(value)));
    },
  };
}

test('an empty or unreadable pref lists nothing', async () => {
  assert.deepEqual(await savedFilterStore(memoryKV()).list(), []);
  assert.deepEqual(await savedFilterStore(memoryKV('garbage')).list(), []);
  const kv = memoryKV([{ id: 'x', name: 'bad id', filterJson: '{}', createdAt: 'now' }, null]);
  assert.deepEqual(await savedFilterStore(kv).list(), [], 'rows with a non-integer id or no fields are dropped');
});

test('save stores a row under the Replay key and list returns newest first', async () => {
  const kv = memoryKV();
  const store = savedFilterStore(kv);
  const a = await store.save('smokes on A', '{"cats":["smoke"]}');
  const b = await store.save('opening deaths', '{"kind":"kill"}');
  assert.equal(a.id, 1);
  assert.equal(b.id, 2);
  assert.equal(a.name, 'smokes on A');
  assert.equal(a.filterJson, '{"cats":["smoke"]}');
  assert.ok(!Number.isNaN(Date.parse(a.createdAt)), 'createdAt is an ISO timestamp');
  assert.equal(kv.data.get(SAVED_FILTERS_KEY).length, 2, 'the list is one JSON array in the pref');
  assert.deepEqual(
    (await store.list()).map((r) => r.name),
    ['opening deaths', 'smokes on A'],
  );
});

test('names are unique and an empty name is refused', async () => {
  const store = savedFilterStore(memoryKV());
  await store.save('dup', '{}');
  await assert.rejects(store.save('dup', '{}'), /already exists/);
  await assert.rejects(store.save('', '{}'), /give the filter a name/);
  assert.equal((await store.list()).length, 1);
});

test('remove deletes one row; the next id is one past the highest remaining id', async () => {
  const store = savedFilterStore(memoryKV());
  const a = await store.save('a', '{}');
  await store.save('b', '{}');
  await store.remove(a.id);
  assert.deepEqual(
    (await store.list()).map((r) => r.name),
    ['b'],
  );
  const c = await store.save('c', '{}');
  assert.equal(c.id, 3);
  await assert.rejects(store.remove(a.id), /already gone/);
});
