<script>
  // DataTable — the one scrolling data table a panel shows: a table-scroll wrapper around a
  // data-table. `thead` and `tbody` are snippets holding the rows of each section (a <tr> and
  // its cells, nothing else); `tfoot` is an optional snippet for a footer section; `lead` is an
  // optional snippet before the head (a caption, a colgroup). A table
  // with several body sections (one tbody per TeamBlock) passes `sections` instead of
  // `tbody`: the snippet holds the tbody elements themselves.
  // `class` adds classes to the table, `wrapClass` to the wrapper; any other attribute
  // (a title) goes on the table.
  let { thead, tbody = null, sections = null, tfoot = null, lead = null, class: cls = '', wrapClass = '', ...rest } = $props();
</script>

<div class={'table-scroll' + (wrapClass ? ' ' + wrapClass : '')}>
  <table class={'data-table' + (cls ? ' ' + cls : '')} {...rest}>
    {#if lead}{@render lead()}{/if}
    <thead>{@render thead()}</thead>
    {#if sections}
      {@render sections()}
    {:else}
      <tbody>{@render tbody()}</tbody>
    {/if}
    {#if tfoot}<tfoot>{@render tfoot()}</tfoot>{/if}
  </table>
</div>
