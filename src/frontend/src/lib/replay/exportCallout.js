// exportCallout — the paused note callout of "Export video": a canvas painter for the
// text and images of one note, laid out in a panel on the right of the frame.
//
// The note's marks are not painted here: the renderer draws them on the map (world
// coordinates, high-visibility outlines), at the held frame. This module paints the
// rest of the moment: the commentary and the pictures, which are DOM in the live
// replay and so have to be drawn onto the canvas to be captured.
//
// Layout (layoutCallout, pure):
//   - the panel is PANEL_SHARE of the frame's width, the full height, on the right;
//   - the commentary is plain text, wrapped on words (a word longer than the line
//     breaks by character) and split at line feeds;
//   - images sit below the text in a grid of one or two columns; each keeps its
//     aspect and is never drawn larger than its own size;
//   - nothing is dropped to make room. The text shrinks only when it would take more
//     than TEXT_SHARE of the panel's height; the images then shrink, uniformly, to
//     fit what is left. Every note therefore lays out inside the frame, and a very
//     long note or one with many pictures is drawn small, not cut off.
//
// Memory (paintNoteCallout): images are opened one at a time and released right
// after they are drawn, so a note with many large pictures holds one decoded image
// at a time. The layout uses the sizes stored with each picture, so nothing is
// decoded to lay the note out.

// The panel's share of the frame width.
export const PANEL_SHARE = 0.36;
// The most of the panel's height the text may take before it shrinks.
export const TEXT_SHARE = 0.6;
// Line height as a multiple of the font size.
const LINE_HEIGHT = 1.35;
// The smallest text scale the shrink search tries. It is a floor for the search's
// arithmetic, not a size limit: any text fits at it.
const MIN_TEXT_SCALE = 0.05;
const FONT_FAMILY = 'system-ui, "Segoe UI", sans-serif';
const PANEL_FILL = '#0a0d12';
const TEXT_FILL = '#e6eaf0';
const PLACEHOLDER_FILL = '#2a3240';

// wrapText(text, maxWidth, measure) → the lines (strings). measure(str) is the width of a
// string at the caller's font. Line feeds start a new line; an empty paragraph is a blank line.
export function wrapText(text, maxWidth, measure) {
  const lines = [];
  for (const para of String(text ?? '').split('\n')) {
    if (para === '') {
      lines.push('');
      continue;
    }
    let line = '';
    for (const word of para.split(' ')) {
      if (word === '') continue;
      const candidate = line === '' ? word : `${line} ${word}`;
      if (measure(candidate) <= maxWidth) {
        line = candidate;
        continue;
      }
      if (line !== '') lines.push(line);
      line = '';
      if (measure(word) <= maxWidth) {
        line = word;
        continue;
      }
      // A word wider than the line breaks by character.
      let piece = '';
      for (const ch of [...word]) {
        if (piece !== '' && measure(piece + ch) > maxWidth) {
          lines.push(piece);
          piece = ch;
        } else {
          piece += ch;
        }
      }
      line = piece;
    }
    lines.push(line);
  }
  return lines;
}

// gridLayout(sizes, g, cellW, cols, gap) → { h, items } for the images at image scale g:
// each image is min(cellW, its width · g) wide, keeps its aspect, and sits in its
// column; a row is as tall as its tallest image; gaps scale with g too.
function gridLayout(sizes, g, cellW, cols, gap) {
  const gg = gap * g;
  const items = [];
  let y = 0;
  let rowH = 0;
  for (let i = 0; i < sizes.length; i++) {
    const { w, h } = sizes[i];
    const dw = Math.min(cellW, w * g);
    const dh = w > 0 ? (dw * h) / w : 0;
    const col = i % cols;
    if (col === 0 && i > 0) {
      y += rowH + gg;
      rowH = 0;
    }
    items.push({ index: i, x: col * (cellW + gg), y, w: dw, h: dh });
    rowH = Math.max(rowH, dh);
  }
  const h = sizes.length ? y + rowH : 0;
  return { h, items };
}

// layoutCallout({ width, height, text, sizes, measure, base }) → {
//   panel: { x, y, w, h }, pad, lineHeight, font, lines: [{ text, x, y }],
//   images: [{ index, x, y, w, h }]
// }
// width and height are CSS px of the frame. sizes are the images' natural sizes, in
// the note's order. measure(text, fontPx) is the text width at a font size. base is the
// font size at scale 1 (default: a fiftieth of the frame's height).
export function layoutCallout({ width, height, text = '', sizes = [], measure, base = height / 50 }) {
  const panelW = Math.round(width * PANEL_SHARE);
  const panelX = width - panelW;
  const pad = base * 0.6;
  const gap = base * 0.5;
  const innerW = panelW - 2 * pad;
  const availH = height - 2 * pad;
  const cols = sizes.length >= 2 ? 2 : 1;
  const cellW = cols === 2 ? (innerW - gap) / 2 : innerW;

  const textAt = (s) => {
    const font = base * s;
    const lines = text === '' ? [] : wrapText(text, innerW, (t) => measure(t, font));
    return { font, lines, h: lines.length * font * LINE_HEIGHT };
  };
  let tl = textAt(1);
  if (tl.h > availH * TEXT_SHARE) {
    let lo = MIN_TEXT_SCALE;
    let hi = 1;
    for (let i = 0; i < 24; i++) {
      const mid = (lo + hi) / 2;
      if (textAt(mid).h <= availH * TEXT_SHARE) lo = mid;
      else hi = mid;
    }
    tl = textAt(lo);
  }
  const textH = tl.h;
  const hasText = tl.lines.length > 0;
  const hasImages = sizes.length > 0;
  const room = availH - textH - (hasText && hasImages ? gap : 0);

  let g = 1;
  if (hasImages && gridLayout(sizes, 1, cellW, cols, gap).h > room) {
    let lo = 0;
    let hi = 1;
    for (let i = 0; i < 40; i++) {
      const mid = (lo + hi) / 2;
      if (gridLayout(sizes, mid, cellW, cols, gap).h <= room) lo = mid;
      else hi = mid;
    }
    g = lo;
  }
  const grid = hasImages ? gridLayout(sizes, g, cellW, cols, gap) : { h: 0, items: [] };
  const total = textH + (hasText && hasImages ? gap * g : 0) + grid.h;
  const top = pad + Math.max(0, (availH - total) / 2);
  const lineHeight = tl.font * LINE_HEIGHT;
  const imageTop = top + textH + (hasText && hasImages ? gap * g : 0);
  return {
    panel: { x: panelX, y: 0, w: panelW, h: height },
    pad,
    lineHeight,
    font: tl.font,
    lines: tl.lines.map((t, i) => ({ text: t, x: panelX + pad, y: top + i * lineHeight })),
    images: grid.items.map((it) => ({ index: it.index, x: panelX + pad + it.x, y: imageTop + it.y, w: it.w, h: it.h })),
  };
}

// openImageElement(url) → Promise<img | null>: the picture as an <img> element, loaded (null
// when it fails). The element's release() drops its source, so its decoded bitmap can go.
export function openImageElement(url) {
  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => {
      img.release = () => {
        img.src = '';
      };
      resolve(img);
    };
    img.onerror = () => resolve(null);
    img.src = url;
  });
}

// paintNoteCallout(ctx, opts) — paints the note's panel onto ctx. ctx is the overlay
// canvas's 2D context, cleared by the caller; the painter sets dpr as its transform.
//   opts: { width, height, dpr, text, images, highVis, openImage }
//   images           the note's pictures in order: { sha256, width, height } (the stored
//                    size, which the layout uses before anything is decoded)
//   openImage(sha)   → Promise<{ naturalWidth?, naturalHeight?, release?() } | null>: the
//                    picture as a drawable (null when it cannot be loaded). Each picture
//                    is opened when it is drawn and released right after.
// A picture that cannot be opened is drawn as a grey box, and its hash is returned in
// `unavailable`, so the caller can say so.
export async function paintNoteCallout(ctx, { width, height, dpr = 1, text = '', images = [], highVis = false, openImage }) {
  const unavailable = [];
  const measure = (t, px) => {
    ctx.font = `${px}px ${FONT_FAMILY}`;
    return ctx.measureText(t).width;
  };
  const sizes = images.map((im) => (im.width > 0 && im.height > 0 ? { w: im.width, h: im.height } : { w: 4, h: 3 }));
  const layout = layoutCallout({ width, height, text, sizes, measure });

  ctx.save();
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  const p = layout.panel;
  ctx.fillStyle = PANEL_FILL;
  ctx.fillRect(p.x, p.y, p.w, p.h);
  if (highVis) {
    const lw = Math.max(2, layout.font / 4);
    ctx.lineWidth = lw;
    ctx.strokeStyle = '#ffffff';
    ctx.strokeRect(p.x + lw / 2, lw / 2, p.w - lw, p.h - lw);
    ctx.strokeStyle = '#000000';
    ctx.strokeRect(p.x + lw * 1.5, lw * 1.5, p.w - lw * 3, p.h - lw * 3);
  }
  ctx.fillStyle = TEXT_FILL;
  ctx.textBaseline = 'top';
  ctx.font = `${layout.font}px ${FONT_FAMILY}`;
  for (const line of layout.lines) {
    if (line.text !== '') ctx.fillText(line.text, line.x, line.y);
  }
  ctx.imageSmoothingQuality = 'high';
  for (const item of layout.images) {
    const sha = images[item.index].sha256;
    const img = await openImage(sha);
    if (img) {
      ctx.drawImage(img, item.x, item.y, item.w, item.h);
      if (img.release) img.release();
    } else {
      unavailable.push(sha);
      ctx.fillStyle = PLACEHOLDER_FILL;
      ctx.fillRect(item.x, item.y, item.w, item.h);
      ctx.fillStyle = TEXT_FILL;
    }
  }
  ctx.restore();
  return { unavailable, layout };
}
