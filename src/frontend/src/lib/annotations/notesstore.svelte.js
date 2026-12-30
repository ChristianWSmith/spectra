// The match's annotation list as the sidebar and the replay read it: the records in order, the
// load state, and a refresh on spectra:annotations-changed for this match. A component owns one
// store (createNotes) and calls destroy() when it goes; the store holds no DOM.
import { getMatchAnnotations, onAnnotationsChanged } from './api.js';
import { compareRecords, refusalCode, refusalText } from './records.js';
import { annotations } from '../strings/annotations.js';

// createNotes(matchId) → { records, status, error, unidentified, reload(), destroy() }.
// status: 'loading' | 'ready' | 'error'. A refusal match_unidentified sets unidentified (the match
// cannot hold notes); any other failure is status 'error' with its player-facing text.
export function createNotes(matchId) {
  let records = $state([]);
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
      records = (res?.records ?? []).slice().sort(compareRecords);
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
