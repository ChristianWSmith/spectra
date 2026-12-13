// Replay's saved landmark filter presets (Replay-owned UI state, owner ruling
// 2026-12-13): one JSON list in the kvstore prefs, never SQLite and never the
// replay sidecar. Each row is { id, name, filterJson, createdAt }; ids are
// positive integers that only grow within the list, and the list is returned
// newest first. Names are unique. Storage is injected (read and write over
// one key) so the rules are testable without the Wails bindings.

export const SAVED_FILTERS_KEY = 'replay.saved_filters';

function normalize(raw) {
  if (!Array.isArray(raw)) return [];
  return raw.filter(
    (r) =>
      r &&
      Number.isInteger(r.id) &&
      r.id > 0 &&
      typeof r.name === 'string' &&
      typeof r.filterJson === 'string' &&
      typeof r.createdAt === 'string',
  );
}

// savedFilterStore(kv): kv = { read(key) -> Promise<any>, write(key, value) -> Promise }.
// read must not be served from a stale cache: list() follows save() at once.
export function savedFilterStore(kv) {
  const load = async () => normalize(await kv.read(SAVED_FILTERS_KEY));

  return {
    async list() {
      const rows = await load();
      return rows.sort((a, b) => b.id - a.id);
    },
    async save(name, filterJson) {
      if (!name) throw new Error('give the filter a name');
      const rows = await load();
      if (rows.some((r) => r.name === name)) throw new Error(`a filter named "${name}" already exists`);
      const id = rows.reduce((max, r) => Math.max(max, r.id), 0) + 1;
      const row = { id, name, filterJson, createdAt: new Date().toISOString() };
      await kv.write(SAVED_FILTERS_KEY, [...rows, row]);
      return row;
    },
    async remove(id) {
      const rows = await load();
      if (!rows.some((r) => r.id === id)) throw new Error('that saved filter is already gone');
      await kv.write(
        SAVED_FILTERS_KEY,
        rows.filter((r) => r.id !== id),
      );
    },
  };
}
