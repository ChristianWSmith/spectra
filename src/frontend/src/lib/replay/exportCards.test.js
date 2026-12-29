// exportCards.js — the export's canvas player cards: the card source (rows at a frame),
// the column geometry inside the reserved insets, and the paint through a fake 2D context.
// Run: node --test src/lib/replay/exportCards.test.js
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  createExportCardSource,
  columnGeometry,
  cardColumnTop,
  cardColumnBottom,
  paintCardColumns,
  cardTokens,
  mixHex,
  fitUtilRow,
  wrapUtilLines,
  EXPORT_CARD_COLUMN_INSET,
  CARD_COLUMN_WIDTH,
} from './exportCards.js';
import { moneyText } from './playercard.js';
import { deadOverlayRect } from './cardmodel.js';

const PLAYERS = [
  { steamId: '100', name: 'Ana', color: 2 },
  { steamId: '101', name: 'Ben', color: 0 },
  { steamId: '200', name: 'Cy', color: null },
];

// Frame 0: all alive. Frame 1: slot 1 (Ben) dead.
const DATA = {
  ticks: [1000, 1010],
  slots: PLAYERS,
  masks: [0b111, 0b101],
};

const SIDES = {
  teamSide: (teamKey) => (teamKey === 'ct' ? 'ct' : 't'),
  roundOfTick: () => 1,
};

function source(extra = {}) {
  return createExportCardSource({
    data: DATA,
    players: PLAYERS,
    cardGroups: { left: [0, 1], right: [2] },
    teamNames: { left: 'Alpha', right: 'Beta' },
    sideIndex: SIDES,
    connected: () => true,
    stateIndex: null,
    world: null,
    analysisStats: null,
    speakIdx: null,
    cardState: { voiceMutedAll: false, teamMuted: {}, voiceMute: {}, volumes: {}, followSlot: null },
    ...extra,
  });
}

test('the export card source builds the two columns of PlayerCard rows at the frame', () => {
  const layout = source().at(0, 1000);
  assert.equal(layout.left.teamName, 'Alpha');
  assert.equal(layout.left.finalSide, 'ct');
  assert.equal(layout.left.side, 'ct', 'the column side is the side the team held at the playhead');
  assert.equal(layout.right.side, 't');
  // Left column in card order: Ana (yellow) before Ben (blue).
  assert.deepEqual(
    layout.left.cards.map((c) => c.player.name),
    ['Ana', 'Ben'],
  );
  assert.equal(layout.right.cards.length, 1);
  assert.equal(layout.left.cards[0].alive, true);
  assert.equal(layout.left.cards[0].playerColor, '#ECDF41');
  assert.equal(layout.right.cards[0].playerColor, null, 'an unknown colour draws no ring');
});

test('the source reads aliveness from the frame, so a dead player turns dead on that frame', () => {
  const src = source();
  const dead = src.at(1, 1010).left.cards.find((c) => c.player.name === 'Ben');
  assert.equal(dead.alive, false);
  assert.equal(dead.dead, true);
  const alive = src.at(0, 1000).left.cards.find((c) => c.player.name === 'Ben');
  assert.equal(alive.dead, false);
});

test('the follow marker and the voice mute come from the card state (exportSceneOverrides)', () => {
  const src = source({ cardState: { voiceMutedAll: true, teamMuted: {}, voiceMute: {}, volumes: {}, followSlot: 1 } });
  const layout = src.at(0, 1000);
  const ben = layout.left.cards.find((c) => c.player.name === 'Ben');
  assert.equal(ben.follow, true);
  assert.equal(layout.left.cards[0].muted, true);
});

test('columns sit inside the reserved insets on both sides of the frame', () => {
  const size = { cssW: 1920, cssH: 1080 };
  const g = columnGeometry(size, 5);
  assert.equal(g.left.w, CARD_COLUMN_WIDTH);
  assert.ok(g.left.x >= 0);
  assert.ok(g.left.x + g.left.w <= EXPORT_CARD_COLUMN_INSET, 'the left column stays in the left inset');
  assert.ok(g.right.x >= size.cssW - EXPORT_CARD_COLUMN_INSET, 'the right column stays in the right inset');
  assert.ok(g.right.x + g.right.w <= size.cssW);
  // Vertically centred: equal space above and below (no clamp at this height).
  const topGap = g.left.y;
  const bottomGap = size.cssH - (g.left.y + g.left.h);
  assert.ok(Math.abs(topGap - bottomGap) < 0.001);
});

test('the export insets are the theater band: a 214px column with an 8px edge each side', () => {
  assert.equal(EXPORT_CARD_COLUMN_INSET, 230);
});

// --- Paint through a fake 2D context -----------------------------------------------

function fakeContext() {
  const calls = [];
  const points = []; // every coordinate the painter placed, as {x, y}
  const at = (x, y) => points.push({ x, y });
  const ctx = {
    calls,
    points,
    font: '',
    fillStyle: '',
    strokeStyle: '',
    textAlign: 'left',
    textBaseline: 'alphabetic',
    lineWidth: 1,
    globalAlpha: 1,
    measureText(text) {
      return { width: String(text).length * 6 };
    },
    save() {},
    restore() {},
    setTransform() {},
    beginPath() {},
    closePath() {},
    moveTo(x, y) {
      at(x, y);
    },
    lineTo(x, y) {
      at(x, y);
    },
    arcTo(x1, y1, x2, y2) {
      at(x1, y1);
      at(x2, y2);
    },
    arc(x, y) {
      at(x, y);
    },
    fill() {
      calls.push('fill');
    },
    stroke() {
      calls.push('stroke');
    },
    fillRect(x, y, w, h) {
      at(x, y);
      at(x + w, y + h);
      calls.push('fillRect');
    },
    fillText(text, x, y) {
      at(x, y);
      calls.push(`text:${text}`);
    },
    drawImage(img, x, y, w, h) {
      at(x, y);
      at(x + w, y + h);
      calls.push('drawImage');
    },
  };
  return ctx;
}

const TOKENS = cardTokens(() => '');

test('paint draws the columns inside the insets and never outside them (no un-fullscreen button)', () => {
  const size = { cssW: 1920, cssH: 1080 };
  const layout = source().at(1, 1010);
  const c = fakeContext();
  const geo = paintCardColumns(c, layout, size, TOKENS, { dpr: 1 });
  assert.ok(c.points.length > 0);
  const boxes = [geo.left, geo.right].map((col) => ({ x0: col.x, y0: col.y, x1: col.x + col.w, y1: col.y + col.h }));
  const slack = 2; // the 1px card rings and arc caps sit a hair outside their boxes
  for (const p of c.points) {
    const inside = boxes.some((b) => p.x >= b.x0 - slack && p.x <= b.x1 + slack && p.y >= b.y0 - slack && p.y <= b.y1 + slack);
    assert.ok(inside, `a draw call at (${p.x}, ${p.y}) falls outside both card columns`);
  }
  // The theater un-fullscreen button sat at the stage's top-left corner (8px, 8px).
  // Nothing may be drawn there: the columns are centred, so the corner is clear.
  assert.ok(geo.left.y > 40, 'the column does not reach the corner the button occupies');
  for (const p of c.points) assert.ok(!(p.x < 60 && p.y < 60), 'nothing is drawn at the top-left corner');
});

test('paint writes the card fields: names, the HP value, the money, and the dead chip', () => {
  const layout = source().at(1, 1010);
  const c = fakeContext();
  paintCardColumns(c, layout, { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
  const texts = c.calls.filter((x) => x.startsWith('text:')).map((x) => x.slice(5));
  assert.ok(texts.includes('Ana'));
  assert.ok(texts.includes('Ben'));
  assert.ok(texts.includes('Alpha'), 'the team name heads its column');
  assert.ok(texts.includes('dead'), 'the DEAD chip is drawn for the dead card');
  assert.ok(texts.includes('—'), 'unknown values render the dash, never a zero');
});

test('with no cards the columns paint only their backgrounds and empty team names', () => {
  const layout = { left: { teamName: '', finalSide: '', side: '', cards: [] }, right: { teamName: '', finalSide: '', side: '', cards: [] } };
  const c = fakeContext();
  paintCardColumns(c, layout, { cssW: 800, cssH: 600 }, TOKENS, { dpr: 1 });
  assert.deepEqual(c.calls.filter((x) => x !== 'fill'), ['text:', 'text:']);
});

test('mixHex tints the side over the panel at the given share, and falls back to the panel', () => {
  assert.equal(mixHex('#ffffff', '#000000', 0.5), 'rgb(128, 128, 128)');
  assert.equal(mixHex('rgba(0,0,0,0.2)', '#181818', 0.14), '#181818', 'a non-hex side never guesses a tint');
});

test('cardTokens reads the theme variables and falls back to the dark theme', () => {
  const t = cardTokens((name) => (name === '--ct' ? ' #123456 ' : ''));
  assert.equal(t.ct, '#123456');
  assert.equal(t.panel, '#181818');
  assert.equal(t.replayAmber55, 'rgba(251, 172, 24, 0.55)');
});

// --- Round 2: the team group background, and the icon images -----------------
// A context that records, per fill, the alpha it was painted with and the path
// it filled (the rounded-rect moves and arcs), and every drawImage's image.
function recordingContext() {
  const c = fakeContext();
  const fills = [];
  const images = [];
  let path = [];
  const alphas = [];
  c.save = () => alphas.push(c.globalAlpha);
  c.restore = () => {
    c.globalAlpha = alphas.pop();
  };
  c.beginPath = () => {
    path = [];
  };
  c.moveTo = (x, y) => path.push(['M', x, y]);
  c.arcTo = (x1, y1, x2, y2) => path.push(['A', x1, y1, x2, y2]);
  c.fill = () => fills.push({ alpha: c.globalAlpha, fillStyle: c.fillStyle, path: path.slice() });
  c.drawImage = (img, x, y, w, h) => images.push({ img, x, y, w, h, alpha: c.globalAlpha });
  return { c, fills, images };
}

test('the team group background is half opaque and has a rounded corner', () => {
  const size = { cssW: 1920, cssH: 1080 };
  const layout = source().at(1, 1010);
  const { c, fills } = recordingContext();
  const geo = paintCardColumns(c, layout, size, TOKENS, { dpr: 1 });
  // The first fill of each column is its group background (the stage colour).
  const bg = fills.filter((f) => f.fillStyle === TOKENS.stageBg);
  assert.equal(bg.length, 2, 'one group background per column');
  for (const f of bg) assert.equal(f.alpha, 0.5, 'the group background is at 50% opacity');
  // The rounded rect starts its path one corner radius in from the column's
  // top-left corner: a 4px radius (--radius-md), so the corner is a curve.
  const [left] = bg;
  assert.deepEqual(left.path[0], ['M', geo.left.x + 4, geo.left.y]);
  assert.ok(left.path.some((seg) => seg[0] === 'A'), 'the corners are arcs, not right angles');
});

function oneCardLayout(state, icons) {
  const card = {
    player: { name: 'Ana', steamId: '100' },
    slot: 0,
    state,
    dead: false,
    follow: false,
    speaking: false,
    kit: false,
    stats: null,
    playerColor: null,
    icons,
  };
  return {
    left: { teamName: 'Alpha', finalSide: 'ct', side: 'ct', cards: [card] },
    right: { teamName: '', finalSide: '', side: '', cards: [] },
  };
}

// hide-colours: a team tint on a card (the export's teamTintOf, or the live TeamColumn tint).
// The hidden team's card body is HIDDEN_TEAM_RED mixed over the panel and has no player-colour
// ring; the shown team's body is its player colour with no ring; no tint keeps the side colour
// and the ring.
test('a team tint: the hidden card is red with no ring, the shown card its player colour with no ring', () => {
  const withTint = (tint) => {
    const layout = oneCardLayout({ hp: 100, armor: 0, helmet: false, weapon: 'AK-47', money: 0, inventory: [] }, null);
    layout.left.cards[0].playerColor = '#ECDF41';
    layout.left.cards[0].tint = tint;
    return layout;
  };
  const fillsOf = (layout) => {
    const { c, fills } = recordingContext();
    paintCardColumns(c, layout, { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
    return fills.map((f) => f.fillStyle);
  };
  const ring = '#ECDF41';
  assert.ok(fillsOf(withTint(null)).includes(ring), 'control: the player-colour ring draws with no tint');
  const hidden = fillsOf(withTint('hidden'));
  assert.ok(hidden.includes(mixHex('#DF1C1B', TOKENS.panel, 0.14)), 'the hidden card body is red over the panel');
  assert.ok(!hidden.includes(ring), 'the hidden card has no player-colour ring');
  const shown = fillsOf(withTint('shown'));
  assert.ok(shown.includes(mixHex(ring, TOKENS.panel, 0.14)), 'the shown card body takes its player colour');
  assert.ok(!shown.includes(ring), 'the shown card has no player-colour ring');
});

// The speaking glow: the live card's pc-live dot (PlayerCard.svelte, 7px, var(--danger))
// after the name. The export paints the same dot from the same speakingAt rule, so a
// talking player's card has one more danger-filled circle than a silent one.
test('a talking player gets the danger dot on the export card; a silent one does not', () => {
  const idx = { fromTick: 1000, toTick: 1010, buckets: 1, counts: new Map([['100', [1]]]) };
  const talking = source({ speakIdx: idx }).at(0, 1000);
  assert.equal(talking.left.cards[0].speaking, true, 'Ana is talking at the tick');
  assert.equal(talking.left.cards[1].speaking, false, 'Ben is silent');
  const dots = (layout) => {
    const { c, fills } = recordingContext();
    paintCardColumns(c, layout, { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
    return fills.filter((f) => f.fillStyle === TOKENS.danger).length;
  };
  const silent = source().at(0, 1000);
  assert.equal(dots(talking), dots(silent) + 1, 'one extra danger dot for the talking card');
});

test('a card draws the decoded icon image for its weapon and armor, not the text fallback', () => {
  const ak = { naturalWidth: 88, naturalHeight: 32, complete: true };
  const helmet = { naturalWidth: 30, naturalHeight: 30, complete: true };
  const icons = new Map([
    ['AK-47', ak],
    ['Kevlar + Helmet', helmet],
  ]);
  const { c, images } = recordingContext();
  const texts = [];
  c.fillText = (text) => texts.push(text);
  paintCardColumns(c, oneCardLayout({ hp: 100, armor: 100, helmet: true, weapon: 'AK-47', money: 800, inventory: [] }, icons), { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
  assert.ok(images.some((i) => i.img === ak), 'the weapon icon is drawn');
  assert.ok(images.some((i) => i.img === helmet), 'the armor icon is drawn');
  assert.ok(!texts.includes('AK-47'), 'the weapon name is not drawn as text when its icon loaded');
});

test('a card with no decoded icon falls back to the canonical text, and an undecoded image is not drawn', () => {
  const pending = { naturalWidth: 0, naturalHeight: 0, complete: false };
  const icons = new Map([['AK-47', pending]]);
  const { c, images } = recordingContext();
  const texts = [];
  c.fillText = (text) => texts.push(text);
  paintCardColumns(c, oneCardLayout({ hp: 100, armor: 0, helmet: false, weapon: 'AK-47', money: 0, inventory: [] }, icons), { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
  assert.equal(images.length, 0, 'an undecoded image is never drawn');
  assert.ok(texts.includes('AK-47'), 'the weapon name is the text fallback');
});

// The dead skull overlay: a dead card draws the loaded skull icon in the rect
// deadOverlayRect gives for that card; an alive card, or a dead card with no
// loaded skull, draws nothing extra.
test('a dead card draws the skull icon centred on it; an alive card or a missing skull draws none', () => {
  const skull = { naturalWidth: 40, naturalHeight: 40, complete: true };
  const dead = (icons) => {
    const layout = oneCardLayout({ hp: 100, armor: 0, helmet: false, weapon: null, money: 0, inventory: [] }, icons);
    layout.left.cards[0].dead = true;
    return layout;
  };
  const alive = oneCardLayout({ hp: 100, armor: 0, helmet: false, weapon: null, money: 0, inventory: [] }, new Map([['skull', skull]]));
  const run = (layout) => {
    const { c, images, fills } = recordingContext();
    const geo = paintCardColumns(c, layout, { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
    return { images, fills, card: geo.left.cards[0] };
  };

  const withSkull = run(dead(new Map([['skull', skull]])));
  const o = deadOverlayRect(withSkull.card);
  const hit = withSkull.images.find((i) => i.img === skull);
  assert.ok(hit, 'the skull icon is drawn on the dead card');
  assert.ok(Math.abs(hit.x - o.x) < 1e-9 && Math.abs(hit.y - o.y) < 1e-9, 'drawn at the overlay corner');
  assert.ok(Math.abs(hit.w - o.size) < 1e-9 && Math.abs(hit.h - o.size) < 1e-9, 'drawn at the overlay size');
  // Full opacity: the card's dead dim (DEAD_OPACITY) must not reach the skull, while the dimmed body still paints dim.
  assert.equal(hit.alpha, 1, 'the skull is drawn at alpha 1 on a dead card');
  assert.ok(withSkull.fills.some((f) => f.alpha < 1), 'the dead card body is still dimmed');

  assert.ok(!run(alive).images.some((i) => i.img === skull), 'an alive card draws no skull');
  assert.ok(!run(dead(new Map())).images.some((i) => i.img === skull), 'a dead card with neither icon loaded draws none');
});

// The overlay falls back to the suicide icon when the skull is not loaded, and
// the skull wins when both are loaded (deadOverlayIcon, shared with the DOM card).
test('a dead card with no skull draws the suicide icon in the same rect; the skull wins when both load', () => {
  const skull = { naturalWidth: 40, naturalHeight: 40, complete: true };
  const suicide = { naturalWidth: 40, naturalHeight: 40, complete: true };
  const layout = oneCardLayout({ hp: 100, armor: 0, helmet: false, weapon: null, money: 0, inventory: [] }, new Map([['suicide', suicide]]));
  layout.left.cards[0].dead = true;
  const { c, images } = recordingContext();
  const geo = paintCardColumns(c, layout, { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
  const card = geo.left.cards[0];
  const o = deadOverlayRect(card);
  const hit = images.find((i) => i.img === suicide);
  assert.ok(hit, 'the suicide icon is drawn on a dead card with no skull');
  assert.ok(Math.abs(hit.x - o.x) < 1e-9 && Math.abs(hit.y - o.y) < 1e-9 && Math.abs(hit.w - o.size) < 1e-9, 'drawn in the overlay rect');

  const both = oneCardLayout({ hp: 100, armor: 0, helmet: false, weapon: null, money: 0, inventory: [] }, new Map([['skull', skull], ['suicide', suicide]]));
  both.left.cards[0].dead = true;
  const rec2 = recordingContext();
  paintCardColumns(rec2.c, both, { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
  assert.ok(rec2.images.some((i) => i.img === skull), 'the skull is drawn when loaded');
  assert.ok(!rec2.images.some((i) => i.img === suicide), 'the suicide icon is not drawn when the skull is');
});

// The kill feed's floor in the export (exportHost setFeedFloor): the top of the
// painted columns, the same geometry paintCardColumns draws. A feed row must
// end above it, so the floor is the painted top, not a re-derived one.
test('cardColumnTop is the top the columns are painted at (the feed floor)', () => {
  const size = { cssW: 1920, cssH: 1080 };
  const layout = source().at(1, 1010);
  const geo = paintCardColumns(fakeContext(), layout, size, TOKENS, { dpr: 1 });
  assert.equal(cardColumnTop(layout, size.cssH), geo.left.y);
  assert.equal(cardColumnTop(layout, size.cssH), geo.right.y);
});

// The chat's floor in the export (exportHost setChatFloor): the bottom of the
// painted columns, so a chat row's top may not rise above it.
test('cardColumnBottom is the bottom the columns are painted to (the chat floor)', () => {
  const size = { cssW: 1920, cssH: 1080 };
  const layout = source().at(1, 1010);
  const geo = paintCardColumns(fakeContext(), layout, size, TOKENS, { dpr: 1 });
  assert.equal(cardColumnBottom(layout, size.cssH), geo.left.y + geo.left.h);
  assert.equal(cardColumnBottom(layout, size.cssH), geo.right.y + geo.right.h);
});

// The hidden-team rule on the team name (teams.js teamIdentityRole): the hidden team's name is red,
// the shown team's name takes the side colour of the side it is on; nothing hidden keeps the team colour.
test('the team name follows the hidden-team rule: hidden red, shown in its side colour, else the team colour', () => {
  const firstNameFill = (tint) => {
    const layout = oneCardLayout({ hp: 100, armor: 0, helmet: false, weapon: 'AK-47', money: 0, inventory: [] }, null);
    layout.left.tint = tint;
    const { c } = recordingContext();
    let first = null;
    c.fillText = () => {
      if (first === null) first = c.fillStyle;
    };
    paintCardColumns(c, layout, { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
    return first;
  };
  assert.equal(firstNameFill(null), TOKENS.teamA, 'no team hidden: the team identity colour, as before');
  assert.equal(firstNameFill('hidden'), '#DF1C1B', 'the hidden team is red');
  assert.equal(firstNameFill('shown'), TOKENS.ct, 'the shown team takes the side colour of the side it is on (this layout column is on CT)');
});

// --- The utility row: drawn widths, the live wrap, and no overlap with the money ----

test('wrapUtilLines puts items on a line while they fit and wraps the rest, as the live .pc-util does', () => {
  assert.deepEqual(wrapUtilLines([15, 15, 15], 40, 5), [[0, 1], [2]]);
  assert.deepEqual(wrapUtilLines([15, 15, 15], 100, 5), [[0, 1, 2]]);
});

test('fitUtilRow keeps full size and gap when the row fits on one line', () => {
  const plan = fitUtilRow(() => [15, 15, 15], 100);
  assert.equal(plan.fits, true);
  assert.equal(plan.scale, 1);
  assert.equal(plan.gap, 5);
  assert.equal(plan.lines.length, 1);
});

test('fitUtilRow gives the gap way before the icons: a tighter gap that holds two lines wins', () => {
  const plan = fitUtilRow(() => [15, 15, 15, 15], 32);
  assert.equal(plan.fits, true);
  assert.equal(plan.scale, 1);
  assert.equal(plan.gap, 2);
  assert.deepEqual(plan.lines, [[0, 1], [2, 3]]);
});

test('fitUtilRow shrinks the icons only after every gap has been tried at full size', () => {
  // At full size no gap holds two per line (15+15 > 20). At 0.9 none does either, and
  // at 0.6 (9 px icons) the first gap that holds two per line is 2 px.
  const plan = fitUtilRow((scale) => [15 * scale, 15 * scale, 15 * scale, 15 * scale], 20);
  assert.equal(plan.fits, true);
  assert.equal(plan.scale, 0.6);
  assert.equal(plan.gap, 2);
});

test('fitUtilRow reports a row that cannot fit, so the painter clips it at the money', () => {
  assert.equal(fitUtilRow(() => [100], 20).fits, false);
});

// A recording context: every drawImage and fillText with its x, and the text align.
function placedContext() {
  const { c } = recordingContext();
  const placed = [];
  c.rect = () => {};
  c.clip = () => {};
  c.drawImage = (img, x, y, w) => placed.push({ kind: 'img', img, x, w });
  c.fillText = (text, x) => placed.push({ kind: 'text', text: String(text), x });
  return { c, placed };
}
const picture = (w, h) => ({ naturalWidth: w, naturalHeight: h, complete: true });

test('a utility with a count draws its icon and then the count, which the text fallback keeps too', () => {
  const smoke = picture(30, 30);
  const icons = new Map([['Smoke Grenade', smoke]]);
  const { c, placed } = placedContext();
  paintCardColumns(c, oneCardLayout({ hp: 100, armor: 0, helmet: false, weapon: null, money: 800, inventory: ['Smoke Grenade', 'Smoke Grenade'] }, icons), { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
  const img = placed.find((p) => p.kind === 'img' && p.img === smoke);
  const count = placed.find((p) => p.kind === 'text' && p.text === '\u00d72');
  assert.ok(img, 'the grenade icon is drawn');
  assert.ok(count, 'the x2 count is drawn with the icon');
  assert.equal(img.w, 15, 'a utility icon is a 15 px box, whatever its aspect');
  assert.ok(Math.abs(count.x - (img.x + 15 + 1)) < 0.001, 'the count sits one px after the icon');
});

test('the drawn width of a utility item is its icon box, so the next item advances by the drawn width, not the text width', () => {
  const flash = picture(30, 30);
  const smoke = picture(30, 30);
  const icons = new Map([['Flashbang', flash], ['Smoke Grenade', smoke]]);
  const { c, placed } = placedContext();
  paintCardColumns(c, oneCardLayout({ hp: 100, armor: 0, helmet: false, weapon: null, money: 0, inventory: ['Flashbang', 'Smoke Grenade'] }, icons), { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
  const f = placed.find((p) => p.kind === 'img' && p.img === flash);
  const s = placed.find((p) => p.kind === 'img' && p.img === smoke);
  assert.ok(f && s, 'both grenades are drawn');
  assert.ok(Math.abs(s.x - f.x - (15 + 5)) < 0.001, 'the next grenade is 5 px after the first 15 px icon, not its text width');
});

test('a full buy (five grenades, C4, kit, $16000) never draws over the money', () => {
  const pictures = new Map();
  const names = ['Smoke Grenade', 'HE Grenade', 'Flashbang', 'Incendiary Grenade', 'Decoy Grenade'];
  for (const n of names) pictures.set(n, picture(40, 20));
  pictures.set('C4', picture(20, 20));
  pictures.set('Defuse Kit', picture(20, 20));
  const money = moneyText({ money: 16000 });
  const inventory = [...names, 'C4'];
  const state = { hp: 100, armor: 100, helmet: true, weapon: 'AK-47', money: 16000, inventory };
  const card = { ...oneCardLayout(state, pictures).left.cards[0], kit: true };
  const layout = { left: { teamName: 'Alpha', finalSide: 'ct', side: 'ct', cards: [card] }, right: { teamName: '', finalSide: '', side: '', cards: [] } };
  const { c, placed } = placedContext();
  paintCardColumns(c, layout, { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
  const moneyDraw = placed.find((p) => p.kind === 'text' && p.text === money);
  assert.ok(moneyDraw, 'the money is drawn');
  // The money cell is 7 "0" glyphs wide (6 px each in the fake), then the 6 px econ gap.
  const utilLeft = moneyDraw.x + 7 * 6 + 6;
  const econ = placed.filter((p) => p !== moneyDraw && p.kind === 'img' && p.img !== undefined && [...pictures.values()].includes(p.img) && p.img !== undefined);
  const utilOnly = econ.filter((p) => names.some((n) => pictures.get(n) === p.img));
  for (const p of utilOnly) assert.ok(p.x >= utilLeft - 0.001, `a utility picture at ${p.x} starts before ${utilLeft}`);
  assert.ok(utilOnly.length >= 5, 'every grenade is drawn, in one or two lines');
});

test('a name-only utility that is too long for the row ends with an ellipsis, never cut at its start', () => {
  const { c, placed } = placedContext();
  // Wider glyphs than the default fake, so the names cannot fit two lines.
  c.measureText = (t) => ({ width: String(t).length * 12 });
  const icons = new Map();
  const long = 'Incendiary Grenade';
  const inv = [long, 'Decoy Grenade', 'HE Grenade', 'Smoke Grenade', 'Flashbang', 'C4'];
  paintCardColumns(c, oneCardLayout({ hp: 100, armor: 0, helmet: false, weapon: null, money: 16000, inventory: inv }, icons), { cssW: 1920, cssH: 1080 }, TOKENS, { dpr: 1 });
  const texts = placed.filter((p) => p.kind === 'text').map((p) => p.text);
  assert.ok(!texts.includes(long), 'the full name does not fit the row, so it is shortened');
  assert.ok(texts.some((t) => t.endsWith('…') && t.startsWith('Ince')), `a shortened name ends with an ellipsis: ${texts.join(' | ')}`);
});
