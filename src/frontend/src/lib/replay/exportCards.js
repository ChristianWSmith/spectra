// exportCards.js — the export's player cards: a canvas port of the theater-mode
// card columns (components/TeamColumn.svelte + PlayerCard.svelte, laid out by
// style.css .tc-col and the theater rules), painted onto the export frame.
//
// Why a port: the live cards are DOM, so a canvas capture never sees them. The
// export paints them in the renderer's paint path (renderer.setPostPaint), after
// the stage, at the frame's own tick, into the side insets the export reserves
// (exportHost: sideInsets = EXPORT_CARD_COLUMN_INSET per side when playerCards is
// on). The rows are the same model the live view uses (replay/cardmodel.js), so
// a card's values can never disagree with the DOM card at the same tick.
//
// Not drawn (deliberately): the theater un-fullscreen button, the per-card and
// per-team mute and hide buttons (interactive controls; their state is not a
// picture), the voice popovers, and the icon glyphs of the follow marker. The
// mute state is not drawn either: the export's own voice settings decide it.
//
// Pure except paintCardColumns, which only calls the 2D context it is given
// (node-testable with a fake context). No DOM globals here.

import { CARD_GROUP_BACKDROP, cardListFor, deadOverlayIcon, deadOverlayRect, firstPayloadFrames } from './cardmodel.js';
import { speakingAt } from './voiceindex.js';
import { createLiveStatsCursor, liveStatsIncremental } from './livestats.js';
import { armorChip, adrText, ammoText, carriesC4, heldItemOf, hpBand, hpPct, mainAmmoText, mainOf, moneyText, statsPending, statsText, utilityOf, weaponName } from './playercard.js';
import { DASH } from '../fmt.js';
import { HIDDEN_TEAM_RED } from './playercolor.js';
import { hiddenFinalSideOf, teamIdentityRole } from '../teams.js';
import * as S from '../strings/index.js';

// --- Geometry (CSS px: the export lays out a 1080-px-high frame at every size, exportLayout) ---
// The theater values, from style.css and TeamColumn/PlayerCard:
//   .tc-col width 214px, the column sits 8px in from the stage edge; the export
//   reserves that band per side: 214 + 2 * 8.
export const CARD_COLUMN_WIDTH = 214;
export const CARD_COLUMN_EDGE = 8;
export const EXPORT_CARD_COLUMN_INSET = CARD_COLUMN_WIDTH + 2 * CARD_COLUMN_EDGE;

// The card font: .pc-card is 0.86em of the app font, the app is 15px (medium).
const BASE_PX = 15;
const CARD_FONT = BASE_PX * 0.86;
const TEAM_NAME_PX = BASE_PX * 0.85; // --fs-section
const COLUMN_PAD = 10; // .tc-cards padding
const COLUMN_HEAD_H = TEAM_NAME_PX * 1.3 + 4; // .tc-head line + its 4px bottom padding
const CARD_GAP = 12; // .tc-cards gap
const CARD_PAD_X = 6;
const CARD_PAD_TOP = 4;
const CARD_PAD_BOTTOM = 5;
const ROW_GAP = 3; // .pc-card gap
const HEAD_H = CARD_FONT * 1.6 + 4; // .pc-head: calc(1.6em + 4px)
const HP_H = CARD_FONT * 1.5; // .pc-hp-row
const WEAPON_H = CARD_FONT * 1.5; // .pc-weapon-row
const ECON_H = 2 * 15 + 2; // .pc-econ: calc(2 * 15px + 2px)
const STATS_H = CARD_FONT * 0.86 * 1.4; // .pc-stats: 1.4em of its own 0.86em font
const ICON_PX = 15; // .pc-ico
const MONEY_CH = 7; // .pc-money min-width: 7ch (the account ceiling, no reflow)
const ECON_GAP = 6; // .pc-econ gap
const C4_CELL_W = 18; // the C4 badge cell (fixed, as the live card's cell)
const KIT_CELL_W = 22; // the defuse kit badge cell
const UTIL_COUNT_GAP = 1; // .pc-nade gap before the count
const UTIL_COUNT_SCALE = 0.72; // .pc-count font-size in em of the card font
const UTIL_LINE_GAP = 2; // .pc-util row gap
const BAR_H = 5;
const DEAD_OPACITY = 0.55; // .pc-dead
const RING_INNER = 2; // .pc-card.pc-color box-shadow spreads
const RING_OUTER = 3;
const CARD_RADIUS = 4; // --radius-md
// The team group (.tc-col) background: --stage-bg at CARD_GROUP_BACKDROP.alpha, on
// a CARD_GROUP_BACKDROP.radius corner. The DOM theater column uses the same values.
const COLUMN_RADIUS = CARD_GROUP_BACKDROP.radius;
const COLUMN_ALPHA = CARD_GROUP_BACKDROP.alpha;

// CARD_HEIGHT — every row has a fixed height (the live card's invariant: nothing
// resizes the stack), so the card height is a constant.
export const CARD_HEIGHT =
  1 + CARD_PAD_TOP + HEAD_H + ROW_GAP + HP_H + ROW_GAP + WEAPON_H + ROW_GAP + ECON_H + ROW_GAP + STATS_H + CARD_PAD_BOTTOM + 1;

// layoutCardColumns(size) → { left, right } column rects + card rects, all in
// CSS px. Pure: the paint and the tests read the same geometry.
//   size: { cssW, cssH }
// Each column: { x, y, w, h, head: {x,y,w,h}, cards: [{x,y,w,h}] } — the card
// count is taken from the layout passed to paintCardColumns (layout.left.cards).
export function columnGeometry(size, count) {
  const { cssW, cssH } = size;
  const w = CARD_COLUMN_WIDTH;
  const h = COLUMN_PAD + COLUMN_HEAD_H + COLUMN_PAD + count * CARD_HEIGHT + Math.max(0, count - 1) * CARD_GAP + COLUMN_PAD;
  const top = Math.max(CARD_COLUMN_EDGE, (cssH - h) / 2);
  const make = (x) => {
    const cards = [];
    let y = top + COLUMN_PAD + COLUMN_HEAD_H + COLUMN_PAD;
    for (let i = 0; i < count; i++) {
      cards.push({ x: x + COLUMN_PAD, y, w: w - 2 * COLUMN_PAD, h: CARD_HEIGHT });
      y += CARD_HEIGHT + CARD_GAP;
    }
    return { x, y: top, w, h, head: { x: x + COLUMN_PAD, y: top + COLUMN_PAD, w: w - 2 * COLUMN_PAD, h: COLUMN_HEAD_H }, cards };
  };
  return {
    left: make(CARD_COLUMN_EDGE),
    right: make(Math.max(0, cssW - CARD_COLUMN_EDGE - w)),
  };
}

// cardColumnTop(layout, cssH) → the stage y where the painted columns start (both
// columns share one top: paintCardColumns sizes them from the taller column). The
// kill feed's floor in the export: a feed row may not reach below it.
export function cardColumnTop(layout, cssH) {
  const count = Math.max(layout.left.cards.length, layout.right.cards.length);
  return columnGeometry({ cssW: 0, cssH }, count).left.y;
}

// cardColumnBottom(layout, cssH) → the stage y where the painted columns end (the
// taller column sets the shared height). The chat's floor in the export: a chat
// row may not rise above it.
export function cardColumnBottom(layout, cssH) {
  const count = Math.max(layout.left.cards.length, layout.right.cards.length);
  const left = columnGeometry({ cssW: 0, cssH }, count).left;
  return left.y + left.h;
}

// --- Source: the card rows for one frame ---------------------------------------
// createExportCardSource(opts) → { at(frame, tick) } returning the layout the
// painter draws: { left, right } each { teamName, side, finalSide, cards } with
// the cards as PlayerCard props (cardmodel.js) plus the export's extras.
//   opts.data           the replay data (masks, ticks, slots)
//   opts.players        roster rows
//   opts.cardGroups     { left: slots, right: slots } (the view's column split)
//   opts.teamNames      { left, right } display names
//   opts.sideIndex      sides.js index (teamSide, roundOfTick)
//   opts.connected      (slot, tick) => boolean (the card presence rule)
//   opts.stateIndex     buildStateIndex output or null
//   opts.world          world (kitEv) or null
//   opts.analysisStats  statsFromStream doc or null
//   opts.speakIdx       speaking index or null
//   opts.cardIcons      Map<name, HTMLImageElement|null>: the export's own preload (exportHost loadExportCardIcons); optional
//   opts.cardState      the card mute / follow / voice inputs (exportSceneOverrides)
//   opts.teamTintOf     (slot) => 'hidden' | 'shown' | null, the composed team tint (composer.js); each card carries its tint
export function createExportCardSource(opts) {
  const { data, players, cardGroups, teamNames, sideIndex, connected, teamTintOf = null } = opts;
  const masks = data && data.masks;
  const firstPayload = firstPayloadFrames(masks, (data && data.slots && data.slots.length) || 0);
  const cursor = createLiveStatsCursor();
  // The card model's mute / follow / voice inputs come from the composed scene
  // inputs (exportHost.js exportSceneOverrides), never from the export settings
  // directly.
  const cardState = opts.cardState || {};
  const { voiceMutedAll = false, teamMuted = {}, voiceMute = {}, volumes = {}, followSlot = null } = cardState;
  const kitEv = opts.world ? opts.world.kitEv : null;
  const steamIds = (players || []).map((p) => (p && p.steamId != null ? String(p.steamId) : ''));

  function sideOfColumn(teamKey, frame) {
    const tick = data && data.ticks ? data.ticks[frame] : undefined;
    if (!sideIndex) return '';
    return sideIndex.teamSide(teamKey, Number.isFinite(tick) ? sideIndex.roundOfTick(tick) : null) || '';
  }

  return {
    at(frame, tick) {
      const statsMap = liveStatsIncremental(cursor, opts.analysisStats || null, { tick, steamIds });
      const ctx = {
        players,
        frame,
        tick,
        connected,
        masks,
        firstPayload,
        stateIndex: opts.stateIndex || null,
        kitAt: kitEv ? (sid, t) => kitEv.hasKitAt(sid, t) : null,
        statsOf: (sid) => statsMap.get(sid) ?? null,
        speakingOf: (sid) => (opts.speakIdx ? speakingAt(opts.speakIdx, sid, tick) : false),
        voiceMutedAll,
        teamMuted,
        voiceMute,
        volumes,
        followSlot,
      };
      const column = (slots, col, teamKey, finalSide) => ({
        teamName: (teamNames && teamNames[col]) || '',
        finalSide,
        side: sideOfColumn(teamKey, frame),
        // The column's team tint (every slot of a column is the same team): the team name's colour follows it.
        tint: teamTintOf && slots && slots.length ? teamTintOf(slots[0]) : null,
        cards: cardListFor(slots || [], col, ctx).map(({ slot, ...props }) => ({
          ...props,
          icons: opts.cardIcons || null,
          tint: teamTintOf ? teamTintOf(slot) : null,
        })),
      });
      return {
        left: column(cardGroups ? cardGroups.left : [], 'left', 'ct', 'ct'),
        right: column(cardGroups ? cardGroups.right : [], 'right', 't', 't'),
      };
    },
  };
}

// --- Tokens ---------------------------------------------------------------------
// cardTokens(getVar) → the colours and font the painter reads. getVar(name) is
// the live CSS token source (documentElement's computed custom properties in the
// webview; a stub in tests). Every value has a fallback equal to the dark theme.
const TOKEN_FALLBACK = {
  panel: '#181818',
  border: '#3c3c3c',
  muted: '#989898',
  divider: 'rgba(255, 255, 255, 0.08)',
  inset: 'rgba(0, 0, 0, 0.25)',
  ct: '#5aa9e6',
  t: '#e6a35a',
  teamA: '#94cd2b',
  teamB: '#ef3cb3',
  success: '#4caf7d',
  text: '#cccccc',
  replayAmber: '#fbac18',
  replayAmber55: 'rgba(251, 172, 24, 0.55)',
  danger: '#ee6e6e',
  stageBg: '#0a0d12',
  // The app's base face (style.css: font-family on the root).
  font: "'Noto Sans', sans-serif",
};
const TOKEN_VAR = {
  panel: '--panel',
  border: '--border',
  muted: '--muted',
  divider: '--divider',
  inset: '--inset',
  ct: '--ct',
  t: '--t',
  teamA: '--team-a',
  teamB: '--team-b',
  success: '--success',
  text: '--text',
  replayAmber: '--replay-amber',
  replayAmber55: '--replay-amber-55',
  danger: '--danger',
  stageBg: '--stage-bg',
};
export function cardTokens(getVar = () => '') {
  const out = {};
  for (const k of Object.keys(TOKEN_VAR)) {
    const v = String(getVar(TOKEN_VAR[k]) || '').trim();
    out[k] = v || TOKEN_FALLBACK[k];
  }
  // The face is the app's base family (no token), so it is the fixed value.
  out.font = TOKEN_FALLBACK.font;
  return out;
}

// mixHex(side, panel, share) — color-mix(in srgb, side share%, panel): the
// card tint. A non-hex operand falls back to the panel (never a guessed side).
export function mixHex(side, panel, share) {
  const a = hexRgb(side);
  const b = hexRgb(panel);
  if (!a || !b) return panel;
  const m = (x, y) => Math.round(x * share + y * (1 - share));
  return `rgb(${m(a[0], b[0])}, ${m(a[1], b[1])}, ${m(a[2], b[2])})`;
}
function hexRgb(v) {
  const m = /^#([0-9a-f]{6})$/i.exec(String(v || '').trim());
  if (!m) return null;
  const n = parseInt(m[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

// --- Paint ----------------------------------------------------------------------
function roundRectPath(c, x, y, w, h, r) {
  const rr = Math.max(0, Math.min(r, w / 2, h / 2));
  c.beginPath();
  c.moveTo(x + rr, y);
  c.arcTo(x + w, y, x + w, y + h, rr);
  c.arcTo(x + w, y + h, x, y + h, rr);
  c.arcTo(x, y + h, x, y, rr);
  c.arcTo(x, y, x + w, y, rr);
  c.closePath();
}

// paintCardColumns(c, layout, size, tokens, opts?)
//   c        a 2D context (already sized; the painter sets its own transform)
//   layout   createExportCardSource(...).at(frame, tick)
//   size     { cssW, cssH } — the frame's CSS size
//   tokens   cardTokens(...)
//   opts.dpr device pixel ratio (default 1)
// Returns the geometry it drew (for tests).
export function paintCardColumns(c, layout, size, tokens, opts = {}) {
  const dpr = opts.dpr || 1;
  const geo = columnGeometry(size, Math.max(layout.left.cards.length, layout.right.cards.length));
  c.save();
  c.setTransform(dpr, 0, 0, dpr, 0, 0);
  try {
    paintColumn(c, layout.left, geo.left, tokens, opts);
    paintColumn(c, layout.right, geo.right, tokens, opts);
  } finally {
    c.restore();
  }
  return geo;
}

function paintColumn(c, col, g, tokens, opts) {
  // .tc-col background (--stage-bg) and radius.
  roundRectPath(c, g.x, g.y, g.w, g.h, COLUMN_RADIUS);
  c.save();
  c.globalAlpha *= COLUMN_ALPHA;
  c.fillStyle = tokens.stageBg;
  c.fill();
  c.restore();
  // .tc-name: the team's name in its identity colour (team-a for the CT finish,
  // team-b for T), ellipsised to the head's width.
  c.save();
  c.font = `600 ${TEAM_NAME_PX}px ${tokens.font}`;
  c.textBaseline = 'middle';
  c.textAlign = 'left';
  c.fillStyle = teamNameColour(col, tokens);
  c.fillText(fitText(c, col.teamName || '', g.head.w), g.head.x, g.head.y + g.head.h / 2);
  c.restore();
  col.cards.forEach((card, i) => paintCard(c, card, g.cards[i], col.side, tokens, opts));
}

// teamNameColour(col, tokens): the hidden-team rule (teams.js teamIdentityRole, the live TeamColumn and
// the canvas score line too). No team hidden: the team identity colour, as before. The hidden team:
// HIDDEN_TEAM_RED. The shown team: the side colour of the side it is on at this frame.
function teamNameColour(col, tokens) {
  const role = teamIdentityRole(col.finalSide, hiddenFinalSideOf(col.finalSide, col.tint));
  if (role === 'hidden') return HIDDEN_TEAM_RED;
  if (role === 'shown') return col.side === 'ct' ? tokens.ct : col.side === 't' ? tokens.t : tokens.muted;
  return col.finalSide === 'ct' ? tokens.teamA : col.finalSide === 't' ? tokens.teamB : tokens.muted;
}

// fitText(c, text, maxW): the text, ellipsised with "…" to fit (the .pc-name
// text-overflow rule). Measures with the context's current font.
function fitText(c, text, maxW) {
  const s = String(text);
  if (!c.measureText || c.measureText(s).width <= maxW) return s;
  let lo = 0;
  let hi = s.length;
  while (lo < hi) {
    const mid = Math.ceil((lo + hi) / 2);
    if (c.measureText(s.slice(0, mid) + '…').width <= maxW) lo = mid;
    else hi = mid - 1;
  }
  return s.slice(0, lo) + '…';
}

// One card, top to bottom: head (side tint, name, live dot, follow marker, dead
// chip or "no state"), HP row (value, bar, armor chip and value), weapon row,
// econ row (money, utility, C4, kit), stats row. Dead dims the whole card.
function paintCard(c, p, r, side, tokens, opts) {
  c.save();
  if (p.dead) c.globalAlpha *= DEAD_OPACITY;
  // The team tint while a team is hidden (hide-colours): the hidden team's card is HIDDEN_TEAM_RED,
  // the shown team's takes its player colour and has no ring; no tint = the side colour as before.
  const tint = p.tint || null;
  const tintColour = tint === 'hidden' ? HIDDEN_TEAM_RED : tint === 'shown' && p.playerColor ? p.playerColor : null;
  const sideColour = tintColour ?? (side === 'ct' ? tokens.ct : side === 't' ? tokens.t : null);
  // .pc-card background: the side mixed over the panel at 14%, the panel when the side is unknown.
  const body = sideColour ? mixHex(sideColour, tokens.panel, 0.14) : tokens.panel;

  // The teammate-colour ring: a dark casing 3px out, the colour 2px out. Not while a team is hidden.
  if (p.playerColor && !tint) {
    roundRectPath(c, r.x - RING_OUTER, r.y - RING_OUTER, r.w + 2 * RING_OUTER, r.h + 2 * RING_OUTER, CARD_RADIUS + RING_OUTER);
    c.fillStyle = 'rgba(0, 0, 0, 0.55)';
    c.fill();
    roundRectPath(c, r.x - RING_INNER, r.y - RING_INNER, r.w + 2 * RING_INNER, r.h + 2 * RING_INNER, CARD_RADIUS + RING_INNER);
    c.fillStyle = p.playerColor;
    c.fill();
  }
  roundRectPath(c, r.x, r.y, r.w, r.h, CARD_RADIUS);
  c.fillStyle = body;
  c.fill();
  c.lineWidth = 1;
  c.strokeStyle = p.follow ? tokens.replayAmber55 : tokens.border;
  roundRectPath(c, r.x + 0.5, r.y + 0.5, r.w - 1, r.h - 1, CARD_RADIUS);
  c.stroke();

  // The dead overlay (the DOM's .pc-dead-skull): the skull, or the suicide icon when
  // the skull is absent. Centred on the card, over the card. It is drawn at full alpha (the DOM's
  // .pc-dead-skull sits outside the dimmed card), so the dead dim above does not reach it.
  const skull = p.dead ? deadOverlayIcon((n) => iconFor(n, p.icons)) : null;
  if (skull) {
    const o = deadOverlayRect(r);
    c.save();
    c.globalAlpha = 1;
    c.drawImage(skull, o.x, o.y, o.size, o.size);
    c.restore();
  }

  const x0 = r.x + 1 + CARD_PAD_X;
  const innerW = r.w - 2 * (1 + CARD_PAD_X);
  const right = x0 + innerW;
  const font = (weight, px) => `${weight} ${px}px ${tokens.font}`;
  c.textBaseline = 'middle';
  c.textAlign = 'left';

  // Head.
  const headY = r.y + 1 + CARD_PAD_TOP;
  const headMid = headY + HEAD_H / 2;
  const name = p.player && (p.player.name || p.player.steamId) ? String(p.player.name || p.player.steamId) : DASH;
  let cursor = x0;
  let tail = right;
  c.font = font(600, CARD_FONT);
  if (p.dead) {
    const label = S.common.playerCardDeadLabel;
    c.font = font(600, CARD_FONT * 0.9);
    const w = c.measureText(label).width + 8;
    tail -= w;
    roundRectPath(c, tail, headMid - 8, w, 16, 3);
    c.fillStyle = mixHex(tokens.danger, tokens.panel, 0.2);
    c.fill();
    c.fillStyle = tokens.danger;
    c.fillText(label, tail + 4, headMid);
    c.font = font(600, CARD_FONT);
    tail -= 4;
  } else if (p.state == null) {
    const label = S.common.playerCardNoStateLabel;
    c.font = `italic ${CARD_FONT * 0.72}px ${tokens.font}`;
    const w = c.measureText(label).width;
    tail -= w;
    c.fillStyle = tokens.muted;
    c.fillText(label, tail, headMid);
    c.font = font(600, CARD_FONT);
    tail -= 4;
  }
  if (p.follow) {
    tail -= 10;
    c.beginPath();
    c.arc(tail + 4, headMid, 3, 0, Math.PI * 2);
    c.strokeStyle = tokens.muted;
    c.lineWidth = 1.2;
    c.stroke();
    tail -= 4;
  }
  if (p.speaking) {
    tail -= 9;
    c.beginPath();
    c.arc(tail + 3.5, headMid, 3.5, 0, Math.PI * 2);
    c.fillStyle = tokens.danger;
    c.fill();
    tail -= 2;
  }
  c.fillStyle = tokens.text;
  c.font = font(600, CARD_FONT);
  c.fillText(fitText(c, name, Math.max(0, tail - cursor)), cursor, headMid);

  // HP row: value, bar, armor chip (icon or text) and its value.
  const state = p.state;
  const hp = state ? state.hp : null;
  const band = hpBand(hp);
  const rowY = (y, h) => y + h / 2;
  let y = headY + HEAD_H + ROW_GAP;
  c.font = font(600, CARD_FONT);
  c.fillStyle = band === 'unknown' ? tokens.muted : tokens.text;
  const hpText = hp == null ? DASH : String(hp);
  const hpW = c.measureText('000').width;
  c.textAlign = 'right';
  c.fillText(hpText, x0 + hpW, rowY(y, HP_H));
  c.textAlign = 'left';
  const chip = armorChip(state);
  const armorVal = state && state.armor != null ? String(state.armor) : DASH;
  const armorValW = c.measureText('000').width;
  const chipText = chip && chip.text ? chip.text : '';
  const chipW = iconOrTextWidth(c, chip && chip.icon, p.icons, chipText, tokens);
  const barX = x0 + hpW + 6;
  const barR = right - chipW - 6 - armorValW - 6;
  const barY = rowY(y, HP_H) - BAR_H / 2;
  roundRectPath(c, barX, barY, Math.max(24, barR - barX), BAR_H, 3);
  c.fillStyle = band === 'unknown' ? tokens.divider : tokens.inset;
  c.fill();
  const pct = hpPct(hp);
  if (pct != null) {
    const fill = band === 'high' ? tokens.success : band === 'mid' ? tokens.replayAmber : tokens.danger;
    c.fillStyle = fill;
    c.fillRect(barX, barY, (Math.max(24, barR - barX) * pct) / 100, BAR_H);
  }
  // armor chip + value, right-pinned.
  c.textAlign = 'right';
  c.fillStyle = tokens.text;
  c.font = font(600, CARD_FONT);
  c.fillText(armorVal, right, rowY(y, HP_H));
  c.textAlign = 'left';
  drawIconOrText(c, chip && chip.icon, p.icons, chipText, right - armorValW - 6 - chipW, rowY(y, HP_H), tokens, body);

  // Weapon row: the gun chip (or the held item, or the main gun with the held
  // item after it). The ammo is right-pinned and never yields.
  y += HP_H + ROW_GAP;
  const held = heldItemOf(state);
  const main = held ? mainOf(state) : null;
  const ammo = held ? (main ? mainAmmoText(state) : DASH) : state ? ammoText(state) : DASH;
  const weapon = held ? main : weaponName(state);
  c.font = font(600, CARD_FONT);
  c.textAlign = 'right';
  c.fillStyle = tokens.text;
  c.fillText(ammo, right, rowY(y, WEAPON_H));
  c.textAlign = 'left';
  let wx = x0;
  if (weapon) {
    wx += drawIconOrText(c, weapon, p.icons, weapon, wx, rowY(y, WEAPON_H), tokens, body, { fallbackSize: 0.82, lineSized: true }) + 4;
  }
  if (held) {
    wx += drawIconOrText(c, held, p.icons, held, wx, rowY(y, WEAPON_H), tokens, body, { fallbackSize: 0.82, lineSized: true }) + 4;
  }

  // Econ row: money, then the utility (wrapped like the live .pc-util), then the
  // C4 and kit cells at the right edge: the live order and gaps (.pc-econ gap 6px).
  // The utility never reaches the money: its left bound is the money cell's right
  // edge plus the gap, and when the row is too full the gaps give way first, then
  // the icons shrink, and the last resort clips at that bound.
  y += WEAPON_H + ROW_GAP;
  const rowMid = rowY(y, ECON_H);
  const money = moneyText(state);
  c.font = font(600, CARD_FONT);
  c.textAlign = 'left';
  c.fillStyle = tokens.text;
  c.fillText(money, x0, rowMid);
  const moneyCellW = Math.max(c.measureText(money).width, c.measureText('0').width * MONEY_CH);
  const utilLeft = x0 + moneyCellW + ECON_GAP;
  let edge = right;
  let kitX = null;
  let c4X = null;
  if (p.kit === true) {
    kitX = edge - KIT_CELL_W;
    edge = kitX - ECON_GAP;
  }
  if (carriesC4(state ? state.inventory : null)) {
    c4X = edge - C4_CELL_W;
    edge = c4X - ECON_GAP;
  }
  const utilRight = edge;
  const util = utilityOf(state ? state.inventory : null);
  let utilItems = util == null || util.length === 0 ? [{ text: DASH, muted: true }] : util.map((u) => ({ text: u.name, icon: u.name, count: u.count }));
  const utilMaxW = utilRight - utilLeft;
  const widthsOf = (items) => (scale) => items.map((it) => utilItemWidth(c, it, p.icons, tokens, scale));
  let plan = fitUtilRow(widthsOf(utilItems), utilMaxW);
  if (!plan.fits) {
    // Too full even with the gaps and icons at their least: the name-only items
    // (no picture) end with an ellipsis, so the cut is at the end, never the start.
    c.font = `600 ${CARD_FONT * 0.82}px ${tokens.font}`;
    utilItems = utilItems.map((it) => (it.icon && iconFor(it.icon, p.icons) ? it : { ...it, text: fitText(c, it.text, utilMaxW) }));
    plan = fitUtilRow(widthsOf(utilItems), utilMaxW);
  }
  const boxH = ICON_PX * plan.scale;
  const blockH = plan.lines.length * boxH + (plan.lines.length - 1) * UTIL_LINE_GAP;
  let lineTop = rowMid - blockH / 2;
  c.save();
  if (!plan.fits) {
    c.beginPath();
    c.rect(utilLeft, rowMid - ECON_H / 2, utilRight - utilLeft, ECON_H);
    c.clip();
  }
  plan.lines.forEach((line) => {
    const widths = line.map((i) => plan.widths[i]);
    let x = utilRight - (widths.reduce((a, w) => a + w, 0) + plan.gap * (line.length - 1));
    const mid = lineTop + boxH / 2;
    line.forEach((i, k) => {
      drawUtilItem(c, utilItems[i], p.icons, tokens, body, x, mid, plan.scale);
      x += widths[k] + plan.gap;
    });
    lineTop += boxH + UTIL_LINE_GAP;
  });
  c.restore();
  if (c4X != null) {
    c.textAlign = 'left';
    drawIconOrText(c, 'C4', p.icons, 'C4', c4X, rowMid, tokens, body, { fallbackSize: 0.82 });
  }
  if (kitX != null) {
    c.textAlign = 'left';
    drawIconOrText(c, 'Defuse Kit', p.icons, S.common.playerCardKitLabel, kitX, rowMid, tokens, body, { fallbackSize: 0.82 });
  }

  // Stats row.
  y += ECON_H + ROW_GAP;
  const stats = p.stats;
  c.font = font(600, CARD_FONT * 0.86);
  c.textAlign = 'left';
  c.fillStyle = tokens.text;
  const statsLine = statsPending(stats) ? `K/D/A · ADR ${adrText(stats)}` : statsText(stats);
  c.fillText(fitText(c, statsLine, innerW), x0, rowY(y, STATS_H));
  c.restore();
}


// The loaded icon image for a canonical name, or null (→ the text fallback).
// Only decoded images count: the export preloads every manifest icon before
// the first frame (exportHost loadExportCardIcons), so a null here means the
// icon is genuinely absent or failed to load, and that is reported there.
// (The live card's manifest URLs are <img> sources in the DOM; a canvas can
// only draw a decoded image, so a URL is never a drawable value here.)
function iconFor(name, icons) {
  if (!name || !icons) return null;
  const img = typeof icons.get === 'function' ? icons.get(name) : icons[name];
  if (!img || img.complete === false || img.naturalWidth === 0) return null;
  return img;
}
// The drawn box of a picture, the ONE rule for layout and paint alike. A firearm or
// a held item (opts.lineSized) keeps its aspect at 1.5em, the line's subject. A badge
// is a square box (opts.box, default 15 px: .pc-ico) with the picture contained in it,
// so the layout width is the box width whatever the picture's aspect.
function iconBox(img, opts = {}) {
  if (opts.lineSized) {
    const h = CARD_FONT * 1.5;
    const w = img.naturalWidth && img.naturalHeight ? (h * img.naturalWidth) / img.naturalHeight : h;
    return { w: w || h, h, contained: false };
  }
  const box = opts.box ?? ICON_PX;
  return { w: box, h: box, contained: true };
}
function drawPicture(c, img, x, midY, opts) {
  const box = iconBox(img, opts);
  if (!box.contained) {
    c.drawImage(img, x, midY - box.h / 2, box.w, box.h);
    return box.w;
  }
  const ar = img.naturalWidth && img.naturalHeight ? img.naturalWidth / img.naturalHeight : 1;
  const dw = ar >= 1 ? box.w : box.w * ar;
  const dh = ar >= 1 ? box.w / ar : box.w;
  c.drawImage(img, x + (box.w - dw) / 2, midY - dh / 2, dw, dh);
  return box.w;
}
function iconOrTextWidth(c, name, icons, text, tokens, opts = {}) {
  const img = name ? iconFor(name, icons) : null;
  if (img) return iconBox(img, opts).w;
  c.font = `600 ${CARD_FONT * (opts.fallbackSize || 1)}px ${tokens.font}`;
  return c.measureText(text || '').width;
}
// drawIconOrText(...) → drawn width. An image is drawn at its box; with no image the
// canonical text is drawn (the mandatory fallback).
function drawIconOrText(c, name, icons, text, x, midY, tokens, body, opts = {}) {
  const img = name ? iconFor(name, icons) : null;
  if (img) return drawPicture(c, img, x, midY, opts);
  if (!text) return 0;
  c.font = `600 ${CARD_FONT * (opts.fallbackSize || 1)}px ${tokens.font}`;
  c.fillStyle = tokens.text;
  c.fillText(text, x, midY);
  return c.measureText(text).width;
}

// One utility entry: its picture (or its name when there is none) and the count
// badge after it. The count is shown with an icon too, as the live card's .pc-count.
function utilItemWidth(c, it, icons, tokens, scale) {
  const w = it.icon ? iconOrTextWidth(c, it.icon, icons, it.text, tokens, { box: ICON_PX * scale, fallbackSize: 0.82 }) : iconOrTextWidth(c, null, icons, it.text, tokens, { fallbackSize: 0.82 });
  if (!(it.count > 1)) return w;
  c.font = `600 ${CARD_FONT * UTIL_COUNT_SCALE}px ${tokens.font}`;
  return w + UTIL_COUNT_GAP + c.measureText(utilCountText(it)).width;
}
function utilCountText(it) {
  return `\u00d7${it.count}`;
}
function drawUtilItem(c, it, icons, tokens, body, x, midY, scale) {
  c.textAlign = 'left';
  c.fillStyle = it.muted ? tokens.muted : tokens.text;
  const w = drawIconOrText(c, it.icon || null, icons, it.text, x, midY, tokens, body, { box: ICON_PX * scale, fallbackSize: 0.82 });
  if (!(it.count > 1)) return w;
  c.font = `600 ${CARD_FONT * UTIL_COUNT_SCALE}px ${tokens.font}`;
  c.fillStyle = tokens.muted;
  c.fillText(utilCountText(it), x + w + UTIL_COUNT_GAP, midY);
  return w;
}

// The util's wrap, as the live .pc-util lays it out: items in a row with `gap`
// between them, a new line when the next item does not fit, lines right-aligned.
export function wrapUtilLines(widths, maxW, gap) {
  const lines = [];
  let cur = [];
  let curW = 0;
  widths.forEach((w, i) => {
    const next = cur.length ? curW + gap + w : w;
    if (cur.length && next > maxW) {
      lines.push(cur);
      cur = [i];
      curW = w;
    } else {
      cur.push(i);
      curW = next;
    }
  });
  if (cur.length) lines.push(cur);
  return lines;
}
// fitUtilRow(widthsAt, maxW): the first plan that keeps the util within two lines
// (the .pc-econ height) and within maxW. widthsAt(scale) gives the item widths at an
// icon scale. Order of give-way: the gap shrinks first (5, 2, 0 px), then the icons
// (scale 1 down to 0.6). When nothing fits, the last plan comes back with fits false.
export const UTIL_GAPS = [5, 2, 0];
export const UTIL_SCALES = [1, 0.9, 0.8, 0.7, 0.6];
export function fitUtilRow(widthsAt, maxW, maxLines = 2) {
  let last = null;
  for (const scale of UTIL_SCALES) {
    const widths = widthsAt(scale);
    for (const gap of UTIL_GAPS) {
      const lines = wrapUtilLines(widths, maxW, gap);
      last = { scale, gap, lines, widths, fits: false };
      const fits = lines.length <= maxLines && lines.every((l) => l.reduce((a, i) => a + widths[i], 0) + gap * (l.length - 1) <= maxW);
      if (fits) return { ...last, fits: true };
    }
  }
  return last;
}
