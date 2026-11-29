// profilescopeactive.svelte.js: the Profile's active scope, for the Profile's
// builtin panels. The surface context stays {matchId, steamId, round}, so the
// Profile view (PlayerProfile.svelte) sets the scope here from the route query,
// and a panel that shows a window-versus-baseline value reads it. Nothing here
// computes anything: it only carries the scope the route already holds.
import { PROFILE_SCOPE_DEFAULTS } from './profilescope.js';

export const activeProfileScope = $state({ value: { ...PROFILE_SCOPE_DEFAULTS } });
