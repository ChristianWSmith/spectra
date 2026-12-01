<script>
  // CardPile: the one card pile of the builtin views: a row of stat cards (or the Match
  // overview's top-player cards). A pile is bare: no outer box and no heading; each card is
  // its own box. Its cards keep their source order and share ONE set of layout rules, below,
  // so every pile reads the same whatever its panel. `cls` adds the caller's hook class (a
  // name for tests and per-view hooks); it carries no layout of its own. `label`, when given,
  // names the pile for assistive tech (role group): a pile has no heading, so the catalog's
  // heading of that card row stays its accessible name.
  let { cls = '', label = '', children } = $props();
</script>

<div class="stat-grid card-pile {cls}" role={label ? 'group' : undefined} aria-label={label || undefined}>
  {@render children()}
</div>

<style>
  .card-pile {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 10px;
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
