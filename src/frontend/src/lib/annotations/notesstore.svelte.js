// The match's annotation list as the sidebar and the replay read it: the records in order, the
// load state, and a refresh on spectra:annotations-changed for this match. A component owns one
// store (createNotes) and calls destroy() when it goes; the store holds no DOM.
import { getMatchAnnotations, onAnnotationsChanged } from './api.js';
import { compareRecords, refusalCode, refusalText } from './records.js';
import { annotations } from '../strings/annotations.js';

// Every record the store holds carries its annotator: `annotator` = { uuid, nickname, local }, and
// `foreign` is true for another annotator's note (read-only: no edit, no draw, no add to it).
// `records` is every annotator's notes on the match in the store's order; `own` is this install's
// alone (the export and its length estimate); `foreignSets` lists the other annotators' sets, one
// per UUID, so two bundles that share a nickname stay two sets.
//
// createNotes(matchId) → { records, own, foreignSets, status, error, unidentified, reload(), destroy() }.
// status: 'loading' | 'ready' | 'error'. A refusal match_unidentified sets unidentified (the match
// cannot hold notes); any other failure is status 'error' with its player-facing text.
export function createNotes(matchId) {
  let records = $state([]);
  let own = $state([]);
  let foreignSets = $state([]);
  let status = $state('loading');
  let error = $state('');
  let unidentified = $state(false);
  let seq = 0;
  let alive = true;

  async function reload() {
    const my = ++seq;
    try {
      const res = await getMatchAnnotations(matchId);
      if (!alive || my !== seq) return;
      const me = res?.document?.annotatorUuid ?? '';
      const meNick = res?.document?.annotatorNickname ?? '';
      const ownList = (res?.records ?? []).map((r) => ({ ...r, foreign: false, annotator: { uuid: me, nickname: meNick, local: true } }));
      const sets = (res?.others ?? []).map((set) => {
        const annotator = { uuid: set.document.annotatorUuid, nickname: set.document.annotatorNickname, local: false };
        return { annotator, count: set.records.length, records: set.records.map((r) => ({ ...r, foreign: true, annotator })) };
      });
      own = ownList.slice().sort(compareRecords);
      foreignSets = sets.map(({ annotator, count }) => ({ annotator, count }));
      records = [...ownList, ...sets.flatMap((s) => s.records)].sort(compareRecords);
      unidentified = false;
      error = '';
      status = 'ready';
    } catch (e) {
      if (!alive || my !== seq) return;
      unidentified = refusalCode(e) === 'match_unidentified';
      error = unidentified ? '' : refusalText(e, annotations.loadFailed);
      status = 'error';
    }
  }

  const off = onAnnotationsChanged((data) => {
    if (!alive) return;
    if (Array.isArray(data.matchIds) && data.matchIds.map(Number).includes(Number(matchId))) reload();
  });
  reload();

  return {
    get records() {
      return records;
    },
    get own() {
      return own;
    },
    get foreignSets() {
      return foreignSets;
    },
    get status() {
      return status;
    },
    get error() {
      return error;
    },
    get unidentified() {
      return unidentified;
    },
    reload,
    destroy() {
      alive = false;
      off();
    },
  };
}
