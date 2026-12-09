<script>
  // MetricTd — the numeric table cell every built-in table uses for one stored value:
  // a `td.num` whose body is a MetricCell. `pres` is the cell presentation, `format`
  // turns its value into text, `title` is the cell's tooltip (a failed metric's error,
  // say), and `cls` is a class for the cell (a best-in-column mark, say).
  // The formula belongs on the column header.
  import MetricCell from './MetricCell.svelte';

  let { pres, format, title = null, cls = '' } = $props();
  // The cell's tooltip: the caller's title, else the presentation's own reason (its state title).
  const tip = $derived(title || pres.title || '');
</script>

<td class="num {cls}" title={tip || undefined}>
  <MetricCell {pres} {format} />
</td>

<style>
  /* The marks a cell takes from its caller: best (the column's best, a dot at the right edge) and the
     favourable / unfavourable sign colours. Global, because a table's own styles cannot reach a cell's
     scope. */
  :global(td.num.best) {
    position: relative;
    padding-right: 1.1rem;
  }
  :global(td.num.best::after) {
    content: '';
    position: absolute;
    right: 0.35rem;
    top: 50%;
    width: 6px;
    height: 6px;
    margin-top: -3px;
    border-radius: 50%;
    background: var(--success);
  }
  :global(td.num.cmp-good) {
    color: var(--success);
  }
  :global(td.num.cmp-bad) {
    color: var(--danger);
  }
</style>
