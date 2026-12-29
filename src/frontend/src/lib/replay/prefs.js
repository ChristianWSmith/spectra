// Replay's own prefs (owner ruling 2026-12-13): Replay-owned UI state lives in
// the app's kvstore prefs (a JSON file), namespaced under "replay." so the
// owner is visible in the key. Volumes and mutes are NOT here: Settings shares
// them (sfx.js MUTE_PREFS and the *_volume keys), so they stay shared prefs.
import { getPrefFresh, setPref } from '../services.js';
import { savedFilterStore } from './savedfilters.js';

export const REPLAY_PREF = {
  skipFreeze: 'replay.skip_freeze',
  uiLayers: 'replay.ui_layers',
  dropLayers: 'replay.drop_layers',
  // The export popup's remembered choices (rememberedExportSettings): one JSON object.
  exportSettings: 'replay.export_settings',
};

// The saved landmark filters: read uncached, since a save or delete is re-listed at once.
export const replaySavedFilters = savedFilterStore({ read: getPrefFresh, write: setPref });
