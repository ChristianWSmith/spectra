// Replay's own prefs (owner ruling 2026-12-13): Replay-owned UI state lives in
// the app's kvstore prefs (a JSON file), namespaced under "replay." so the
// owner is visible in the key. Volumes and mutes are NOT here: Settings shares
// them (sfx.js MUTE_PREFS and the *_volume keys), so they stay shared prefs.

export const REPLAY_PREF = {
  skipFreeze: 'replay.skip_freeze',
  uiLayers: 'replay.ui_layers',
  dropLayers: 'replay.drop_layers',
  // The notes panel's open flag (a boolean; unset is closed).
  notesOpen: 'replay.notes_open',
  // The export popup's remembered choices (rememberedExportSettings): one JSON object.
  exportSettings: 'replay.export_settings',
};
