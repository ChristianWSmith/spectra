// sortheaders.svelte.js: the header sort of a Profile table. The sort stack's last entry is the
// primary key (see sortRows). Choosing the primary key again flips its direction; choosing another
// column makes it the primary key in that column's default direction (the sortstate.js rule):
// `defaultDesc[key]`, and descending for a column the map does not name.
//
//   const head = sortHeaders(DEFAULT_SORT, { name: false });
//   sortRows(rows, head.stack, valueOf)
//   <SortTh ariaSort={head.ariaSort('name')} active={head.key === 'name'} desc={head.desc} onclick={() => head.onSort('name')} />

import { toggleSortStack } from '../match/panelhelpers.js';

export function sortHeaders(defaultStack, defaultDesc = {}) {
  let stack = $state(defaultStack);
  const api = {
    get stack() {
      return stack;
    },
    get key() {
      return stack[stack.length - 1].key;
    },
    get desc() {
      return stack[stack.length - 1].desc;
    },
    ariaSort: (key) => (api.key !== key ? 'none' : api.desc ? 'descending' : 'ascending'),
    onSort: (key) => {
      const last = stack[stack.length - 1];
      const next = toggleSortStack(stack, key);
      if (last.key !== key) next[next.length - 1] = { key, desc: defaultDesc[key] ?? true };
      stack = next;
    },
  };
  return api;
}
