<script>
  // MarkIcon: the picture of a telestration tool's mark, drawn the way draw.js draws it, so the
  // toolbar shows what a click on the tool makes. Its colour is the colour the mark would take
  // (the draw mode's colour), and a label shows its sample character: a number shows "1" and a
  // letter "A". The icon is decorative: the button that holds it names the tool. The shapes are
  // fixed markup written here (no user text), so they are set as HTML.
  import { LABEL_TEXT, LABEL_SAMPLE } from '../annotations/draw.js';

  const LINE = 'fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"';
  const LABEL_FONT = `font-size="13" font-weight="bold" font-family="sans-serif" text-anchor="middle" dominant-baseline="central"`;
  const SHAPES = {
    line: `<line x1="4" y1="20" x2="20" y2="4" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" />`,
    arrow: `<line x1="4" y1="20" x2="15" y2="9" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" />` +
      `<path d="M20 4 L17.5 11.4 L12.6 6.5 Z" fill="currentColor" stroke="currentColor" stroke-width="1" stroke-linejoin="round" />`,
    circle: `<circle cx="12" cy="12" r="8" ${LINE} />`,
    cross: `<path d="M6 6 L18 18 M18 6 L6 18" ${LINE} />`,
    square: `<rect x="5" y="5" width="14" height="14" ${LINE} />`,
    triangle: `<path d="M12 4 L20 19 L4 19 Z" ${LINE} />`,
    number: `<circle cx="12" cy="12" r="9" fill="currentColor" /><text x="12" y="12.5" fill="${LABEL_TEXT}" ${LABEL_FONT}>${LABEL_SAMPLE.number}</text>`,
    letter: `<circle cx="12" cy="12" r="9" fill="currentColor" /><text x="12" y="12.5" fill="${LABEL_TEXT}" ${LABEL_FONT}>${LABEL_SAMPLE.letter}</text>`,
  };

  let { tool, colour = 'currentColor' } = $props();
</script>

<svg class="mark-icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false" style="color: {colour}">
  {@html SHAPES[tool] ?? ''}
</svg>

<style>
  .mark-icon {
    width: 22px;
    height: 22px;
    display: block;
    overflow: visible;
  }
</style>
