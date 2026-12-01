// paging.svelte.js: the load-more paging of a Profile panel's table. A pager holds how
// many rows show (starts at one page of PAGE rows) and the step that adds the next page.
// The panel slices its rows with take(); LoadMore.svelte renders the button.

export const PAGE = 10;

export function createPager(size = PAGE) {
  let shown = $state(size);
  return {
    size,
    get shown() {
      return shown;
    },
    take: (rows) => rows.slice(0, shown),
    more: () => {
      shown += size;
    },
  };
}
