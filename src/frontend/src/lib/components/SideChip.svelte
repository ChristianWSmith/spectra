<script>
  // SideChip: THE CT/T side chip, drawn the same in the economy, rounds, profile and picker views.
  // Owner ruling (2026-12-09): T and CT stay capitalized on chips; every other chip is lowercase.
  // The chip text is the catalog word for the side (or '?' when no side is known); `label`
  // overrides it. The colour comes from `.chip.side.ct` / `.chip.side.t` in style.css.
  import * as S from '../strings/index.js';
  let { side = '', label = undefined, title = undefined, class: extra = '', ...rest } = $props();
  const text = $derived(label ?? (side === 'ct' ? S.match.sideCt : side === 't' ? S.match.sideT : '?'));
</script>

<span class="chip keep-case side {side} {extra}" {title} {...rest}>{text}</span>
