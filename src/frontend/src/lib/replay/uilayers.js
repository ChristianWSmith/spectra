// Replay's UI-overlay pref (`ui_layers`) decoding. Pure: no Svelte, no DOM.
//
// The pref is a comma list of the ON tokens (UI_LAYER_TOKENS). Three shapes
// reach parseUiLayers from the kvstore:
//   - null / undefined: the key is absent (the Go kvstore returns nil for a
//     missing key). This is a FRESH profile, so the defaults apply.
//   - a string: the user's saved choice. "" is a real choice (everything off);
//     a token not listed is OFF.
//   - anything else (a stored non-string): not a choice this code wrote, so it
//     is treated as unset rather than String()-coerced into "all off".
export const UI_LAYER_TOKENS = ['score', 'feed', 'chat', 'ctrl', 'trails'];
export const UI_LAYER_DEFAULT_ON = 'score,feed';

export function parseUiLayers(v) {
  const saved = typeof v === 'string' ? v : UI_LAYER_DEFAULT_ON;
  const on = saved.split(',');
  return {
    hud: {
      score: on.includes('score'),
      feed: on.includes('feed'),
      chat: on.includes('chat'),
      ctrl: on.includes('ctrl'),
    },
    trails: on.includes('trails'),
  };
}
