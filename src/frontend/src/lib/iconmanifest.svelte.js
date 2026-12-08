// liveIconManifest: the icon manifest as reactive state that re-reads itself
// when the extracted CS2 data changes (services.js onAssetsChanged). Every
// holder of a manifest (the Library's map logos, the builtin match/econ/
// profile panels) reads `.value` instead of loading it once: a view mounted
// before a first-run extraction would otherwise keep the pre-extraction
// empty manifest until restart.
//
// `.value` is null until the first load resolves; after that it is always a
// normalized manifest (the empty one when icons are not extracted). The
// fetch itself is replay/icons.js loadIconManifest (session memo); this
// module only holds the answer and refreshes it. The sequence guard keeps an
// older in-flight load from overwriting a newer one.
import { onAssetsChanged } from './services.js';
import { loadIconManifest } from './replay/icons.js';

const state = $state({ value: null });
let started = false;
let seq = 0;

function load() {
  const mine = ++seq;
  return loadIconManifest().then((m) => {
    if (mine === seq) state.value = m;
    return m;
  });
}

// Returns the shared reactive holder: read `holder.value` in templates and
// effects. Each call (each consumer's mount) asks for a load: the session memo
// in loadIconManifest makes that free while the answer is current, and a view
// mounted after a fresh start never shows an older answer. The first call
// also subscribes to the extraction signal, for the page's lifetime (the
// holder is a singleton).
export function liveIconManifest() {
  if (!started) {
    started = true;
    onAssetsChanged(() => {
      load();
    });
  }
  load();
  return state;
}
