// The Spectra user guide — registered as ELEVEN documents, one per guide
// TAB (design §2.5). Registration order IS the tab order the help popup's
// strip renders: Overview first, then the order the user meets the
// destinations in the app dock — the main rail (Library, Match, Profiles,
// Maps), then the power-user folder's order (Reports builder, Component
// builder, Metric builder, Analysis primitives, SQL console), then
// Settings last (POWER_USER_LABELS in App.svelte is the folder's order).
//
// Section ids are the lockstep contract and NEVER move with a tab: every
// `?` entry point passes a section id, and the popup resolves it to its
// owning tab through registry.findDocBySection (the Builder's `?`
// deep target stays `metric-language` — App's openDocs('metric-language')
// untouched).
//
// Content: the researched sections live in ./user-guide-content.js (one
// export per tab), and the engine-verified metric-language sections are
// composed INTO the metric-builder tab from ./metric-language.js — that
// chapter's first section id (`metric-language`) is the Builder `?`
// deep target, and its minors hang off it (see docsregistry.test.js).
//
// TIERS (N3, 2026-11-14): the contents list is exactly two levels —
// MAJORS are the guide sections plus `metric-language`, MINORS are the
// metric chapter's other sections, each carrying `parent:
// 'metric-language'` in metric-language.js. The field decides the tier
// rendering; every section still renders its own <section><h2> below.
//
// The guide ships no placeholders today (every section has real prose).
// The renderer's "coming soon" path stays pinned by the registry
// round-trip test and the driver's throwaway manual; a section that runs
// thin again = drop its blocks and set `placeholder: true` — nothing
// else changes.
import { registerDoc } from '../registry.js';
import { metricLanguageSections } from './metric-language.js';
import {
  overviewSections,
  librarySections,
  matchSections,
  profilesSections,
  mapsSections,
  utilityLibrarySections,
  reportsBuilderSections,
  componentBuilderSections,
  metricBuilderSections,
  analysisPrimitivesSections,
  sqlConsoleSections,
  settingsSections,
} from './user-guide-content.js';

// One registerDoc per tab, IN STRIP ORDER (registration order = tab
// order = strip order; docslockstep.test.js pins the titles against the
// nav labels and docsregistry.test.js pins each tab's section order).
registerDoc({ id: 'overview', title: 'Overview', sections: overviewSections });
registerDoc({ id: 'library', title: 'Library', sections: librarySections });
registerDoc({ id: 'match', title: 'Match', sections: matchSections });
registerDoc({ id: 'profiles', title: 'Profiles', sections: profilesSections });
registerDoc({ id: 'maps', title: 'Maps', sections: mapsSections });
registerDoc({ id: 'utility-library', title: 'Utility library', sections: utilityLibrarySections });
registerDoc({ id: 'reports-builder', title: 'Reports builder', sections: reportsBuilderSections });
registerDoc({ id: 'component-builder', title: 'Component builder', sections: componentBuilderSections });
registerDoc({
  id: 'metric-builder',
  title: 'Metric builder',
  sections: [...metricBuilderSections, ...metricLanguageSections],
});
registerDoc({ id: 'analysis-primitives', title: 'Analysis primitives', sections: analysisPrimitivesSections });
registerDoc({ id: 'sql-console', title: 'SQL console', sections: sqlConsoleSections });
registerDoc({ id: 'settings', title: 'Settings', sections: settingsSections });
