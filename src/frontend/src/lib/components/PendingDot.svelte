<script>
  import * as S from '../strings/index.js';
  // PendingDot: the marker for a read that has no value to show. One 6 px round dot, styled in one
  // place: public/style.css (.pending-dot, .pending-dot-box, and one modifier per tone). Two forms:
  //   text (the default): inline, stays on its line, centred vertically, never changes layout;
  //   box (`box`): for a dot that stands alone in a box it has been given. The box fills that
  //   box and centres the dot in it, both ways.
  //   tone: pending (the default: grey, a read in flight, pulses), nodata (yellow, no data), failed (red),
  //   na (red, not applicable). Each tone has its own accessible label.
  let { box = false, tone = 'pending' } = $props();
  const LABEL = {
    pending: S.profiles.p1PendingLabel,
    nodata: S.components.slotNoData,
    failed: S.components.slotFailed,
    na: S.components.slotNotApplicable,
  };
  // pending is the loading tone: it alone pulses (style.css .pending-dot-loading).
  const cls = $derived(tone === 'pending' ? 'pending-dot pending-dot-loading' : `pending-dot pending-dot-${tone}`);
</script>

{#if box}
  <span class="pending-dot-box"><span class={cls} role="img" aria-label={LABEL[tone]}></span></span>
{:else}
  <span class={cls} role="img" aria-label={LABEL[tone]}></span>
{/if}
