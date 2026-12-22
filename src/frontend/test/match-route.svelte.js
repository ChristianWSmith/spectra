// The route state the match-view harness reads (match-view.harness.svelte): the
// driver (match-panels.dom.mjs) writes `route.tab` the way App's route does, so it
// can leave the Match view and come back without remounting it.
export const route = $state({ tab: '' });
