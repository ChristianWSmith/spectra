// Tests for lib/replay/exportCallout.js: the note callout's wrap, layout and painter.
// Run: node --test src/lib/replay/exportCallout.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { wrapText, layoutCallout, paintNoteCallout, PANEL_SHARE } from './exportCallout.js';

// A character is half its font size wide: a stable, font-free measure.
const measure = (t, px) => t.length * px * 0.5;
const W = 1920;
const H = 1080;

test('wrapText breaks on words, breaks a long word by character, and keeps line feeds', () => {
  const m = (t) => t.length;
  assert.deepEqual(wrapText('aa bb cc', 5, m), ['aa bb', 'cc']);
  assert.deepEqual(wrapText('abcdefgh', 3, m), ['abc', 'def', 'gh']);
  assert.deepEqual(wrapText('a\n\nb', 10, m), ['a', '', 'b']);
  assert.deepEqual(wrapText('', 10, m), ['']);
});

test('the panel sits on the right of the frame, a share of its width, full height', () => {
  const l = layoutCallout({ width: W, height: H, text: 'hello', sizes: [], measure });
  assert.equal(l.panel.w, Math.round(W * PANEL_SHARE));
  assert.equal(l.panel.x, W - l.panel.w);
  assert.equal(l.panel.h, H);
  assert.equal(l.lines.length, 1);
  assert.ok(l.lines[0].x >= l.panel.x);
});

test('text that fits is drawn at the frame font size', () => {
  const l = layoutCallout({ width: W, height: H, text: 'a short note', sizes: [], measure });
  assert.equal(l.font, H / 50);
});

test('a very long note shrinks its text and stays inside the frame', () => {
  const text = 'word '.repeat(40000);
  const l = layoutCallout({ width: W, height: H, text, sizes: [], measure });
  assert.ok(l.font < H / 50, 'the text shrinks');
  assert.ok(l.lines.length > 1);
  const last = l.lines[l.lines.length - 1];
  assert.ok(last.y + l.lineHeight <= H, 'the last line is inside the frame');
  assert.ok(l.lines.every((ln) => ln.x >= l.panel.x && ln.x < W));
});

test('a picture is never drawn larger than its own size', () => {
  const l = layoutCallout({ width: W, height: H, text: 'x', sizes: [{ w: 100, h: 50 }], measure });
  assert.equal(l.images[0].w, 100);
  assert.equal(l.images[0].h, 50);
});

test('many pictures all lay out inside the frame, none dropped, scaled to fit', () => {
  const sizes = Array.from({ length: 120 }, () => ({ w: 2560, h: 1440 }));
  const l = layoutCallout({ width: W, height: H, text: 'many', sizes, measure });
  assert.equal(l.images.length, 120);
  for (const im of l.images) {
    assert.ok(im.x >= l.panel.x - 1e-9 && im.x + im.w <= W + 1e-9, 'inside the panel width');
    assert.ok(im.y >= 0 && im.y + im.h <= H + 1e-6, 'inside the frame height');
    assert.ok(im.w > 0 && im.h > 0, 'still visible');
  }
});

test('text and pictures together stay inside the frame', () => {
  const sizes = [{ w: 1600, h: 900 }, { w: 800, h: 1200 }];
  const l = layoutCallout({ width: W, height: H, text: 'caption '.repeat(200), sizes, measure });
  const lastLine = l.lines[l.lines.length - 1];
  assert.ok(lastLine.y + l.lineHeight <= l.images[0].y + 1e-6, 'pictures sit below the text');
  for (const im of l.images) assert.ok(im.y + im.h <= H + 1e-6);
});

// A fake 2D context: records what is painted, measures by the same font-free rule.
function fakeCtx() {
  const calls = { fillText: [], drawImage: [], fillRect: 0, save: 0, restore: 0, setTransform: [] };
  return {
    font: '10px x',
    fillStyle: '',
    strokeStyle: '',
    lineWidth: 1,
    calls,
    measureText(t) {
      return { width: measure(t, parseFloat(this.font)) };
    },
    save() {
      calls.save += 1;
    },
    restore() {
      calls.restore += 1;
    },
    setTransform(...m) {
      calls.setTransform.push(m);
    },
    fillRect() {
      calls.fillRect += 1;
    },
    strokeRect() {},
    fillText(t) {
      calls.fillText.push(t);
    },
    drawImage(img, x, y, w, h) {
      calls.drawImage.push({ img, x, y, w, h });
    },
  };
}

test('paintNoteCallout draws the text and each picture once, releasing each picture', async () => {
  const ctx = fakeCtx();
  const opened = [];
  const images = [
    { sha256: 'a'.repeat(64), width: 400, height: 300 },
    { sha256: 'b'.repeat(64), width: 300, height: 300 },
  ];
  const openImage = async (sha) => {
    const img = { naturalWidth: 400, naturalHeight: 300, released: false, sha };
    img.release = () => {
      img.released = true;
    };
    opened.push(img);
    return img;
  };
  const res = await paintNoteCallout(ctx, { width: W, height: H, dpr: 1, text: 'hi there', images, openImage });
  assert.deepEqual(res.unavailable, []);
  assert.deepEqual(ctx.calls.fillText, ['hi there']);
  assert.equal(ctx.calls.drawImage.length, 2);
  assert.equal(opened.length, 2, 'each picture is opened once');
  assert.ok(opened.every((i) => i.released), 'and released after it is drawn');
  assert.equal(ctx.calls.save, ctx.calls.restore);
});

test('a picture that cannot be opened is drawn as a grey box and named in unavailable', async () => {
  const ctx = fakeCtx();
  const images = [{ sha256: 'c'.repeat(64), width: 100, height: 100 }];
  const res = await paintNoteCallout(ctx, { width: W, height: H, text: '', images, openImage: async () => null });
  assert.deepEqual(res.unavailable, ['c'.repeat(64)]);
  assert.equal(ctx.calls.drawImage.length, 0);
  assert.ok(ctx.calls.fillRect >= 2, 'the panel and the placeholder are filled');
});

test('the export frame is painted through the device scale', async () => {
  const ctx = fakeCtx();
  await paintNoteCallout(ctx, { width: 960, height: 540, dpr: 2, text: 'x', images: [], openImage: async () => null });
  assert.deepEqual(ctx.calls.setTransform[0], [2, 0, 0, 2, 0, 0]);
});
