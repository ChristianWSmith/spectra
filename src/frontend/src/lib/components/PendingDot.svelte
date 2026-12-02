<script>
  import * as S from '../strings/index.js';
  // PendingDot: the pending marker, a read still in flight. One 6 px round dot in the CT colour,
  // styled in one place: public/style.css (.pending-dot, .pending-dot-box). Two forms:
  //   text (the default): inline, stays on its line, centred vertically, never changes layout;
  //   box (`box`): for a dot that stands alone in a box it has been given. The box fills that
  //   box and centres the dot in it, both ways.
  let { box = false } = $props();
</script>

{#if box}
  <span class="pending-dot-box"><span class="pending-dot" role="img" aria-label={S.profiles.p1PendingLabel}></span></span>
{:else}
  <span class="pending-dot" role="img" aria-label={S.profiles.p1PendingLabel}></span>
{/if}
