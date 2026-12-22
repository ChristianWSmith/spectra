// Hand-rolled hash router: deep-navigable URLs without a router
// dependency. parseHash is pure (hash string → route object) so the route
// table is unit-testable headlessly; App.svelte owns the hashchange
// wiring and the view switch.
//
//   #/maps                   the map directory (Maps pillar)
//   #/map/:name              one map's page (name = a map id, MAP_RE)
//   #/library                default (also: "", "#", unknown hashes)
//   #/match/:id              the match view, Overview tab (the default)
//   #/match/:id/<tab-slug>   any match tab — slug = tab name lowercased
//                            (MATCH_TABS below is the canonical list;
//                            Match.svelte's tab bar consumes it too)
//   #/match/:id/<tab-slug>/<sub-slug>
//                            a tab with sub-tabs (MATCH_SUBTABS below)
//                            names its sub-tab as a third segment, e.g.
//                            #/match/:id/aim/weapons. No segment, or an
//                            unknown one, is the tab's default sub-tab.
//   #/match/:id/round/:n     round numbers can be negative (a pre-
//                            reprocess match's knife/warmup rows still
//                            carry negative indices), so the round
//                            segment allows "-?"; ?back=<path> remembers the
//                            originating view for the return trip
//   #/player/:steamid        17-digit Steam id
//                            ?back=<path> the origin
//   #/replay/:id             the Replay landmark feed — its durable
//                            event-navigation context rides the query
//                            (parseLandmarkFilter in lib/replay/
//                            landmarks.js): cat/roundFrom/roundTo/
//                            player/weapon/distMin/distMax/hs/bbox
//                            plus side (side AT the event's round) and
//                            team (start-side identity) — the heatmap
//                            mirror keys, both '' = unconstrained — and
//                            tick (THE position: ?tick= is the
//                            only "where to jump" instruction — applied
//                            on entry and re-applied only for a distinct
//                            value while the keep-alive instance lives,
//                            nav.entrySeekTick), loop (initial loop
//                            range "<fromTick>,<toTick>" — ticks,
//                            entry-only), sel (selected landmark) and
//                            back (origin path). The round scope
//                            (roundFrom/roundTo) is FEED FILTER state:
//                            it never moves the playhead, at mount or
//                            mid-session — a scope-only URL lands at
//                            the pref-aware default position with its
//                            filter intact (a watch/drill link stamps
//                            ?tick= beside its scope). The loop range
//                            is the SECOND, independent entry promise —
//                            nav.entryLoopRange → applied in startEngine
//                            (bounds, then arm), re-armed only for a
//                            distinct range, and dropped from the URL
//                            when the user edits a bound.
//   #/utility-library[?pin]  the Utility library (one table; its kind filter is view state)
//   #/builder | #/sql | #/profiles | #/reportbuilder | #/componentbuilder | #/zones[?map&set] | #/settings
//
// Legacy raw-event routes resolve to the canonical Replay landmark feed
// with the equivalent scope (the Timeline tab, the Match Chat tab and the
// Context tab no longer exist as tabs):
//   #/match/:id/timeline           → #/replay/:id
//   #/match/:id/chat               → #/replay/:id   (Q3a: the chat feed
//                                     is gone — a legacy chat link lands
//                                     on the default event browser)
//   #/match/:id/context            → #/replay/:id?cat=connects (the only
//                                     survivor of chat,connects,team_changes)
//
// Prefix routes (builder/reportbuilder/componentbuilder/zones/sql/profiles/explorer/
// settings) match with startsWith, so "#/settings/foo" is still Settings;
// every other shape falls through to the library default.

// Canonical match-tab list (display order). Shared by Match.svelte's tab
// bar and the route table so a deep link can never drift from the tabs
// that exist: slug = tab.toLowerCase(). Raw/Timeline/Chat/Context are not
// tabs — their content lives in Replay's landmark feed, and their legacy
// slugs redirect to #/replay/:id above instead of parsing as tabs. Details
// (the import details and diagnostics) and Reports are tabs of the match view.
import { MAP_RE } from './profilescope.js';

// UTILITY_KINDS: the Utility library's kind tabs, in tab order ("fire" is molotov and incendiary).
export const UTILITY_KINDS = ['flash', 'smoke', 'he', 'fire', 'decoy'];

export const MATCH_TABS = [
  'Overview',
  'Scoreboard',
  'Rounds',
  'Economy',
  'Combat',
  'Utility',
  'Positioning',
  'Aim',
  'Reports',
];

// MATCH_TAB_SECTIONS — the match tab → user-guide section mapping (the
// header `?` on the Match view targets the section of the tab you are
// on; the sidebar/nav equivalents live in docslockstep.test.js). It
// sits HERE, beside the tab list it keys, because the view consumes
// it: ONE spelling, so the button's target and the lockstep contract
// cannot drift apart (docslockstep.test.js imports this table and
// still pins that its keys are exactly MATCH_TABS and that every value
// is a registered guide section). Coverage decision (lockstep
// adoption, 2026-11-14): the analysis tabs are deliberately
// covered by the ONE `match-analysis` section, the match shell tabs by
// `understanding-a-match`, and the Reports tab by `reports` (the Aim tab, M11, and the Positioning tab, M9, are analysis tabs).
export const MATCH_TAB_SECTIONS = {
  Overview: 'understanding-a-match',
  Scoreboard: 'understanding-a-match',
  Rounds: 'understanding-a-match',
  Economy: 'match-analysis',
  Combat: 'match-analysis',
  Utility: 'match-analysis',
  Positioning: 'match-analysis',
  Aim: 'match-analysis',
  Reports: 'reports',
};

// MATCH_SUBTABS — each match tab's sub-tab ids, in display order (the first
// is the default). A tab absent from this table has no sub-tabs. The ids
// are the URL's third segment; MatchTabs.svelte renders the same ids.
export const MATCH_SUBTABS = Object.freeze({
  Scoreboard: ['scoreboard'],
  Rounds: ['rounds', 'grid'],
  Economy: ['overview', 'rounds'],
  Combat: ['killTags', 'openings', 'trades', 'duels', 'clutches'],
  Utility: ['summary', 'charts', 'log'],
  Positioning: ['heatmaps', 'zones'],
  Aim: ['encounters', 'weapons'],
});

// matchTabSlug is the URL segment for a tab; matchTabFromSlug is its
// inverse (null for anything that is not a tab).
export function matchTabSlug(tab) {
  return String(tab).toLowerCase();
}

export function matchTabFromSlug(slug) {
  return MATCH_TABS.find((t) => matchTabSlug(t) === slug) || null;
}

// matchSubSlug is the URL segment for a sub-tab id (lowercased, so the
// segment is always [a-z]+); matchSubFromSlug is its inverse for a tab: the
// sub-tab id, or null when the tab has no such sub-tab (unknown segments
// fall back to the default sub-tab).
export function matchSubSlug(sub) {
  return String(sub).toLowerCase();
}

export function matchSubFromSlug(tab, slug) {
  const list = MATCH_SUBTABS[tab];
  return (list && list.find((id) => matchSubSlug(id) === slug)) || null;
}

// buildHash renders a path + query object back into a hash string
// ("path?k=v"). Values are URL-encoded except "/" (the ?back= origin
// paths stay readable: back=match/5/rounds). Keys with undefined/null
// values are dropped (unset); an explicit "" survives — "?cat=" is the
// meaningful "no categories" state.
export function buildHash(path, query) {
  const parts = [];
  for (const [k, v] of Object.entries(query || {})) {
    if (v == null) continue;
    // Readable URLs: "/" (back= origin paths) and "," (cat lists and the
    // ?loop= "<from>,<to>" range) are legal in query values and stay
    // raw; everything else encodes.
    const val = encodeURIComponent(String(v)).replace(/%2F/g, '/').replace(/%2C/g, ',');
    parts.push(`${k}=${val}`);
  }
  return parts.length ? `${path}?${parts.join('&')}` : path;
}

// legacyTabRedirect: the canonical hash for a legacy Weapons link, or null.
// The Weapons tab was merged into Aim's Weapons sub-tab (CR3-070), so
// #/match/:id/weapons[?query] becomes #/match/:id/aim/weapons[?query], which
// opens Aim with its Weapons sub-tab selected. App.svelte replaces the hash
// with it (no history entry) before it parses the route.
export function legacyTabRedirect(hash) {
  const m = String(hash).replace(/^#/, '').match(/^(\/match\/\d+)\/weapons(\?.*)?$/);
  return m ? `#${m[1]}/aim/weapons${m[2] || ''}` : null;
}

export function parseHash(hash) {
  const raw = hash.replace(/^#/, '') || '/library';
  // Split "path?query": only the query-carrying routes attach a `query`
  // key (query-less hashes keep the exact shape their tests pin).
  const qi = raw.indexOf('?');
  const path = qi >= 0 ? raw.slice(0, qi) : raw;
  const query =
    qi >= 0 ? Object.fromEntries(new URLSearchParams(raw.slice(qi + 1))) : null;
  // Merges the parsed query onto the route (a route-supplied default,
  // e.g. the legacy chat/context redirects' cat, is overridden by real
  // query params); routes without params keep their exact shape.
  const withQuery = (route) => {
    if (!query || Object.keys(query).length === 0) return route;
    return { ...route, query: { ...(route.query || {}), ...query } };
  };

  // A round is no longer a page: it opens on the Rounds tab, expanded in place. The old
  // #/match/:id/round/:n link lands there with the round asked open. Round numbers can be
  // negative (a knife or warmup row), so the segment allows "-?"; checked before the tab
  // segment so "round" never reads as a tab slug.
  let m = path.match(/^\/match\/(\d+)\/round\/(-?\d+)$/);
  if (m) return withQuery({ name: 'match', id: Number(m[1]), tab: 'Rounds', query: { round: Number(m[2]) } });

  // Legacy raw-event tabs → the canonical Replay landmark feed with the
  // equivalent scope (checked before the tab segment: they are not tabs).
  // A query on the legacy URL wins over the mapped default.
  m = path.match(/^\/match\/(\d+)\/timeline$/);
  if (m) return withQuery({ name: 'replay', id: Number(m[1]) });
  // Q3a: `chat` and `team_changes` are no longer filter categories, so
  // these legacy tabs map to what still exists — /chat to the plain feed
  // (its whole scope is gone) and /context to `connects` (the one
  // category of its old trio that survived the gameplay-only ruling).
  m = path.match(/^\/match\/(\d+)\/chat$/);
  if (m) return withQuery({ name: 'replay', id: Number(m[1]) });
  m = path.match(/^\/match\/(\d+)\/context$/);
  if (m)
    return withQuery({
      name: 'replay',
      id: Number(m[1]),
      query: { cat: 'connects', ...(query || {}) },
    });

  // The Heatmaps tab is folded into Positioning (owner decision 2026-11-29): its old
  // #/match/:id/heatmaps link lands on Positioning, where the heatmaps now sit.
  m = path.match(/^\/match\/(\d+)\/heatmaps$/);
  if (m) return withQuery({ name: 'match', id: Number(m[1]), tab: 'Positioning' });

  // The Weapons tab is merged into Aim's Weapons sub-tab (CR3-070): its old
  // #/match/:id/weapons link lands on the Aim tab (see legacyTabRedirect, which
  // App.svelte uses to rewrite the hash itself).
  m = path.match(/^\/match\/(\d+)\/weapons$/);
  if (m) return withQuery({ name: 'match', id: Number(m[1]), tab: 'Aim', sub: 'weapons' });

  // Any match tab: #/match/:id/<tab-slug>[/<sub-slug>]. An unknown tab segment (or a
  // non-tab such as "raw") is not a route — it falls through to the
  // library default, same as any other unmatched shape. A sub-tab segment
  // that the tab does not have is dropped (the default sub-tab), never a
  // broken route; the sub key appears only for a valid sub-tab.
  m = path.match(/^\/match\/(\d+)\/([a-z]+)(?:\/([a-z]+))?$/);
  if (m) {
    const tab = matchTabFromSlug(m[2]);
    if (tab) {
      const sub = matchSubFromSlug(tab, m[3]);
      return withQuery(sub ? { name: 'match', id: Number(m[1]), tab, sub } : { name: 'match', id: Number(m[1]), tab });
    }
  }
  m = path.match(/^\/match\/(\d+)$/);
  if (m) return withQuery({ name: 'match', id: Number(m[1]) });
  m = path.match(/^\/player\/(\d{17})$/);
  if (m) return withQuery({ name: 'player', steamId: m[1] });
  m = path.match(/^\/replay\/(\d+)$/);
  if (m) return withQuery({ name: 'replay', id: Number(m[1]) });
  if (path.startsWith('/builder')) return withQuery({ name: 'builder' });
  // The Reports builder's own route — deliberately NOT /reports… (that
  // prefix belongs to the Reports view above; a /reports-prefixed path
  // would swallow it) and not a /reports sub-path either: it is a
  // sibling top-level view, parsed on its own name.
  if (path.startsWith('/reportbuilder')) return withQuery({ name: 'reportbuilder' });
  // The Component builder's own route, parsed on its own name like the
  // Reports builder's (a sibling top-level view, not a sub-path).
  if (path.startsWith('/componentbuilder')) return withQuery({ name: 'componentbuilder' });
  // The zone set editor (a power-user tab): its own top-level route. ?map= picks the map and ?set= the
  // zone set; both are read by the view, not here.
  if (path.startsWith('/zones')) return withQuery({ name: 'zones' });
  if (path.startsWith('/sql')) return withQuery({ name: 'sql' });
  // The Maps pillar: the map directory (exact #/maps) and one map (#/map/:name). The name is a map
  // id (profilescope.js MAP_RE, the same rule the scope's map uses); an invalid name is not a route.
  if (path === '/maps') return withQuery({ name: 'maps' });
  m = path.match(/^\/map\/([^/]+)$/);
  if (m && MAP_RE.test(m[1])) return withQuery({ name: 'map', mapName: m[1] });
  // The Utility library (a top-level view, not the Match "Utility" tab): one table. An older kind
  // segment is accepted and ignored (the kind is a filter in the view now).
  m = path.match(/^\/utility-library(?:\/([a-z]+))?$/);
  if (m) return withQuery({ name: 'utilitylibrary', kind: UTILITY_KINDS.includes(m[1]) ? m[1] : 'flash' });
  // The player directory (the sidebar's Profiles entry) — prefix route,
  // no params; a row click drills into /player/:steamid instead.
  if (path.startsWith('/profiles')) return withQuery({ name: 'profiles' });
  if (path.startsWith('/settings')) return withQuery({ name: 'settings' });
  return withQuery({ name: 'library' });
}
