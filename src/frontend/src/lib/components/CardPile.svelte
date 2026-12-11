<script>
  // CardPile: the one card pile of the builtin views: a row of stat cards (or the Match
  // overview's top-player cards). A pile is bare: no outer box; each card is its own box.
  // `label` is the pile's own centred heading, rendered only when it is given: a pile
  // mounted under a tab or sub-tab that already carries its name draws no heading of its
  // own (the nav label is the one spelling), and an absent `label` draws no empty row
  // either. A pile with no nav label above it (one panel, one tab) passes `label`, so the
  // pile is still a named row of its view; its heading carries the name, so the pile
  // needs no aria-label to repeat it. Its cards keep their source order and share
  // ONE set of layout rules, below, so every pile reads the same whatever its panel. `cls` adds
  // the caller's hook class (a name for tests and per-view hooks); it carries no layout of its own.
  let { cls = '', label = '', children } = $props();
</script>

<div class="stat-grid card-pile {cls}">
  {#if label}
    <h2 class="card-pile-head">{label}</h2>
  {/if}
  {@render children()}
</div>

<style>
  .card-pile {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 10px;
  }
  /* The heading: a full-width line of its own (never a card-sized flex item), centred — the
     pile's section heading. It takes the panel's canonical `.panel h2` section-heading body. */
  .card-pile > .card-pile-head {
    flex: 1 1 100%;
    max-width: none;
    min-width: 0;
    margin: 0;
    text-align: center;
  }
  /* Each card (a stat cell, or a match summary card) is a flexible item: it wraps to the
     pile's width, grows to fill its row and stops at 14rem, so a lone card stays centred. */
  .card-pile > :global(*) {
    flex: 1 1 9rem;
    max-width: 14rem;
    min-width: 0;
    box-sizing: border-box;
  }
  .card-pile :global(.stat-cell) {
    height: auto;
    aspect-ratio: auto;
    min-height: 6rem;
    padding: 12px 14px;
    align-items: center;
    text-align: center;
  }
  .card-pile :global(.stat-cell:disabled) {
    cursor: default;
    opacity: 0.75;
  }
  .card-pile :global(.stat-cell.no-drill) {
    cursor: default;
  }
  .card-pile :global(.stat-cell.no-drill:hover) {
    border-color: var(--border);
  }
  .card-pile :global(.field-label) {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: center;
    gap: 6px;
  }
  .card-pile :global(.stat-value) {
    max-width: 100%;
  }
</style>
