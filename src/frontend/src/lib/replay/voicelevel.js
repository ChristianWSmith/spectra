// voicelevel.js — the voice volume popovers' slider math (pure, no DOM).
// A player's voice level is their own slider (0..100) times their team's
// slider (0..100): a team at 50 halves every member, a player at 50 halves
// that player, and both at 50 quarter it. The result is the 0..1 gain the
// voice engine (audio.js setVolume) applies to that player's gain node.
// Out-of-range or non-numeric input clamps; a missing team slider is 100.

export const VOICE_LEVEL_MAX = 100;

export function clampPct(v, fallback = VOICE_LEVEL_MAX) {
  const n = Number(v);
  if (v == null || v === '' || Number.isNaN(n)) return fallback;
  return Math.max(0, Math.min(VOICE_LEVEL_MAX, n));
}

export function voiceLevel(playerPct, teamPct) {
  return (clampPct(playerPct) / VOICE_LEVEL_MAX) * (clampPct(teamPct) / VOICE_LEVEL_MAX);
}
