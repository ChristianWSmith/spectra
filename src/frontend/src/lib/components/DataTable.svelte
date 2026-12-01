<script>
  // DataTable — the one scrolling data table a panel shows: a table-scroll wrapper around a
  // data-table. `thead` and `tbody` are snippets holding the rows of each section (a <tr> and
  // its cells, nothing else); `tfoot` is an optional snippet for a footer section.
  // `class` adds classes to the table, `wrapClass` to the wrapper; any other attribute
  // (a title) goes on the table.
  let { thead, tbody, tfoot = null, class: cls = '', wrapClass = '', ...rest } = $props();
</script>

<div class={'table-scroll' + (wrapClass ? ' ' + wrapClass : '')}>
  <table class={'data-table' + (cls ? ' ' + cls : '')} {...rest}>
    <thead>{@render thead()}</thead>
    <tbody>{@render tbody()}</tbody>
    {#if tfoot}<tfoot>{@render tfoot()}</tfoot>{/if}
  </table>
</div>
