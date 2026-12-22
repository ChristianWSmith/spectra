<script>
  // The mount the match-panels driver uses for the Match view's tab routing: the
  // real views/Match.svelte, with routeTab read from the shared route state
  // (match-route.svelte.js). Changing route.tab is what App's route does on a
  // navigation, so the driver can leave the view and return to it in place.
  import Match from '../src/lib/views/Match.svelte';
  import { route } from './match-route.svelte.js';

  let { id, nav } = $props();
</script>

<Match {id} {nav} routeTab={route.tab} />
