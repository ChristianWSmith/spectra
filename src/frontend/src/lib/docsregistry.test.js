// Registry pins for the docs content model (lib/docs/registry.js —
// design §7.1.2): validation throws, order, anchor stability and the
// shipped user guide's section shape. Importing the manuals is the same
// side-effect import the popup uses. Run from frontend/:
//   node --test src/lib/docsregistry.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { registerDoc, getDoc, listDocs, sectionAnchor } from './docs/registry.js';
import './docs/manuals/index.js'; // registers the shipped user guide

const doc = (id, sections) => ({
  id,
  title: `Title of ${id}`,
  sections: sections || [{ id: 'one', title: 'One' }],
});

test('registerDoc rejects malformed documents (throws on every violation)', () => {
  assert.throws(() => registerDoc(null), /document object/);
  assert.throws(() => registerDoc({ id: 'Not Kebab!', title: 'x', sections: [{ id: 'a', title: 'A' }] }), /kebab/);
  assert.throws(() => registerDoc({ id: 'OK-Caps', title: 'x', sections: [{ id: 'a', title: 'A' }] }), /kebab/);
  assert.throws(() => registerDoc({ id: 'no-title', sections: [{ id: 'a', title: 'A' }] }), /title/);
  assert.throws(() => registerDoc({ id: 'empty', title: 'x', sections: [] }), /at least one section/);
  assert.throws(
    () => registerDoc({ id: 'bad-sec', title: 'x', sections: [{ id: 'Not Kebab', title: 'A' }] }),
    /section id must be kebab-case/,
  );
  assert.throws(
    () => registerDoc({ id: 'sec-no-title', title: 'x', sections: [{ id: 'a' }] }),
    /section "a" .* needs a title/,
  );
  assert.throws(
    () => registerDoc({ id: 'dup-sec', title: 'x', sections: [{ id: 'a', title: 'A' }, { id: 'a', title: 'B' }] }),
    /duplicate section id "a"/,
  );
  // Duplicate document id: the same id registered twice.
  registerDoc(doc('dup-doc'));
  assert.throws(() => registerDoc(doc('dup-doc')), /duplicate document id "dup-doc"/);
  // N3 tier validation: `parent` must be a kebab id of a SIBLING section
  // that is itself a major (the contents list is two tiers, no deeper).
  assert.throws(
    () => registerDoc({ id: 'bad-parent', title: 'x', sections: [{ id: 'a', title: 'A', parent: 'Not Kebab' }] }),
    /parent must be kebab-case/,
  );
  assert.throws(
    () => registerDoc({ id: 'ghost-parent', title: 'x', sections: [{ id: 'a', title: 'A', parent: 'missing' }] }),
    /is not a section/,
  );
  assert.throws(
    () =>
      registerDoc({
        id: 'deep-parent',
        title: 'x',
        sections: [
          { id: 'top', title: 'Top' },
          { id: 'mid', title: 'Mid', parent: 'top' },
          { id: 'deep', title: 'Deep', parent: 'mid' },
        ],
      }),
    /is not a major/,
  );
  // …and a well-formed two-tier document registers (its tiers pass
  // through untouched — a minor's parent survives normalization).
  registerDoc({
    id: 'tiered-doc',
    title: 'Tiers',
    sections: [
      { id: 'chapter', title: 'Chapter' },
      { id: 'leaf', title: 'Leaf', parent: 'chapter' },
    ],
  });
  assert.equal(getDoc('tiered-doc').sections[1].parent, 'chapter');
});

test('getDoc returns the registered document and undefined on a miss', () => {
  registerDoc(doc('lookup-doc'));
  assert.equal(getDoc('lookup-doc').id, 'lookup-doc');
  assert.equal(getDoc('never-registered'), undefined);
});

test('listDocs is registration order; a second manual changes its length (the switcher condition)', () => {
  const before = listDocs().length;
  registerDoc(doc('second-manual'));
  const after = listDocs();
  assert.equal(after.length, before + 1);
  assert.deepEqual(
    after.map((d) => d.id).slice(-2),
    ['lookup-doc', 'second-manual'],
    'registration order, not alphabetical',
  );
});

test('section anchors compose from HAND-AUTHORED ids only — never from titles', () => {
  // Re-pointed with the tab split (2026-12-11): the Builder `?` target
  // lives in the metric-builder TAB, so its anchor composes from that
  // doc id (openDocs('metric-language') resolves the tab at runtime —
  // the id inputs are what stay stable).
  assert.equal(sectionAnchor('metric-builder', 'metric-language'), 'doc-metric-builder-metric-language');
  // Pure: exactly two id inputs, so rewording a title cannot move an
  // anchor (the Builder `?` deep target stays stable by construction).
  assert.equal(sectionAnchor.length, 2);
  assert.equal(sectionAnchor('a-b', 'c-d'), 'doc-a-b-c-d');
});

test('the placeholder flag survives the round-trip as a boolean', () => {
  registerDoc({
    id: 'roundtrip-doc',
    title: 'Round trip',
    sections: [
      { id: 'real', title: 'Real', blocks: 'text' },
      { id: 'soon', title: 'Soon', placeholder: true },
      { id: 'plain', title: 'Plain', placeholder: false },
    ],
  });
  const sections = getDoc('roundtrip-doc').sections;
  assert.equal(sections[0].placeholder, false, 'absent normalizes to false');
  assert.equal(sections[1].placeholder, true);
  assert.equal(sections[2].placeholder, false);
  assert.equal(sections[0].blocks, 'text');
  assert.equal(sections[1].blocks, '', 'a placeholder carries no blocks');
});

// The shipped guide's TWELVE tabs, in strip order (registration order =
// tab order; user-guide.js registers them this way).
const TAB_IDS = [
  'overview',
  'library',
  'match',
  'profiles',
  'maps',
  'utility-library',
  'reports-builder',
  'component-builder',
  'metric-builder',
  'analysis-primitives',
  'sql-console',
  'settings',
];
// listDocs() also holds the throwaway documents the validation tests
// register above — the shipped tabs are the ones TAB_IDS names.
const shipped = () => listDocs().filter((d) => TAB_IDS.includes(d.id));

test('the shipped guide: twelve tabs in strip order, every section real content', () => {
  const tabs = shipped();
  assert.deepEqual(
    tabs.map((d) => d.id),
    TAB_IDS,
    'registration order = strip order: Overview first, then the app dock (main rail, then the power-user folder), Settings last',
  );
  assert.deepEqual(
    tabs.map((d) => d.title),
    [
      'Overview',
      'Library',
      'Match',
      'Profiles',
      'Maps',
      'Utility library',
      'Reports builder',
      'Component builder',
      'Metric builder',
      'Analysis primitives',
      'SQL console',
      'Settings',
    ],
    'the tab titles mirror the nav labels (docslockstep pins them against NAV_ACTIONS)',
  );
  // Re-pinned 2026-11-14 (user-manual content onboarding): 22 → 26
  // entries — the researched draft replaced all eight placeholders and
  // added its four derived sections (lead rulings 2026-11-14: accept all
  // four), so the guide is now 12 written guide sections + the 14
  // metric-language chapter. The draft's ids won where the old shipped
  // placeholders differed (import → importing-demos, match →
  // understanding-a-match; the titles followed), and Introduction leads.
  // 26 → 27 (w21, reports-builder): the Reports builder gained its own
  // section beside `reports`, taking the written count to 13.
  // 27 → 28 (2026-11-18, metrics Phase 7): the metric-language chapter
  // gained its `partitions` section (the partition option's manual
  // home).
  // 28 → 29 (C3, components): the Component builder gained its own
  // section beside `reports-builder`.
  // 2026-12-31 (levels): the Component builder gained `component-kinds` (majors 58 → 59, written 71 → 72).
  // 27 → 29 written sections (manual lookup, 2026-11-24): the metric chapter
  // gains `metric-helpers` (its minors 11 → 12) and the Component builder
  // gains `component-helpers` beside it (majors 16 → 17).
  // 13 minors (macros: the metric chapter's macro-form section, after built-in-metrics).
  // 29 → 27 written sections (B5, retire the grammar): the metric
  // chapter drops the sugar sections (player-anchor, operators,
  // combining-sources, partitions, denominators) and gains save-gate
  // and freshness, so its minors go 14 → 11.
  // 2026-12-21 (guide pass 2): the tabs that had a single section (Library, Profiles,
  // Maps, Settings, Reports builder, Analysis primitives, SQL console) and the Component
  // builder were split at their `#` headings into real sections. Section ids of the first
  // section in each tab are unchanged (the `?` targets); new sections carry new ids.
  // 2026-12-11 (guide tabs): one document → one per tab — the FLAT order
  // below is the tabs concatenated, so this pins the tab order AND each
  // tab's section order in one list. Two sections moved tab, both
  // deliberate (lead rulings): `reports` lives in the Match tab (its `?`
  // from Match's per-tab help resolves there) and `settings` closes the
  // strip (last in the app dock). Section ids never changed.
  assert.deepEqual(
    tabs.flatMap((d) => d.sections.map((s) => s.id)),
    [
      'introduction',
      'getting-started',
      'importing-demos',
      'library',
      'library-table',
      'library-filtering',
      'library-actions',
      'library-problems',
      'understanding-a-match',
      'match-analysis',
      'replay',
      'reports',
      'profiles',
      'profile-overview',
      'profile-aim',
      'profile-utility',
      'profile-positioning',
      'profile-combat',
      'profile-economy',
      'profile-others',
      'profile-matches',
      'profile-reports',
      'maps',
      'map-overview',
      'map-economy',
      'map-xvy',
      'map-positioning',
      'map-reports',
      'utility-library',
      'reports-builder',
      'reports-editor',
      'reports-preview',
      'reports-builtins',
      'reports-placeholders',
      'component-builder',
      'component-builtins',
      'component-kinds',
      'component-editor',
      'component-views',
      'component-read-api',
      'component-helpers',
      'metric-builder',
      'metric-cancel',
      'metric-language',
      'writing-an-expression',
      'sources',
      'metric-helpers',
      'save-gate',
      'scope',
      'freshness',
      'missing-data',
      'metric-references',
      'previewing',
      'built-in-metrics',
      'macros',
      'worked-examples',
      'common-errors',
      'analysis-summary',
      'zone-sets',
      'zone-editing',
      'analysis-parameters',
      'visibility-sampling',
      'buy-thresholds',
      'sql-console',
      'sql-schema',
      'sql-statement',
      'sql-results',
      'sql-saved',
      'sql-history',
      'settings',
      'settings-data',
      'settings-plugins',
    ],
    'the strip order, then each tab\'s sections in order (the old single document\'s order, split at the tab boundaries)',
  );
  const all = tabs.flatMap((d) => d.sections);
  const real = all.filter((s) => !s.placeholder);
  assert.equal(real.length, 72, 'every section is written (72 across the twelve tabs; the Component builder gained component-kinds (2026-12-31: tab group, subtab group, content group); 71 before that; the Utility library tab adds its one section; 2026-12-21 second guide pass split the single-section tabs into real sections; Analysis primitives: Combat and Visibility sampling and Buy thresholds split out of Parameters)');
  // The Builder `?` deep target must exist as a section (App's
  // openDocs('metric-language') composes its anchor from this id).
  assert.ok(
    all.some((s) => s.id === 'metric-language'),
    'the metric-language section (Builder ? deep target) must keep its id',
  );
  // Every placeholder section carries NO prose — only the fixed note
  // the renderer prints lives beside its title (the guide ships none
  // today; this stays the invariant for any section that falls back).
  for (const s of all.filter((p) => p.placeholder)) {
    assert.equal(s.blocks, '', `${s.id} must not smuggle content`);
  }
  // Every real section parses to at least one block of real content.
  for (const s of real) {
    assert.ok(s.blocks.length > 0, `${s.id} has no content`);
  }
});

test('every shipped tab is exactly two tiers: majors/minors partition it, every minor hangs off a major', () => {
  // N3 (2026-11-14): the contents list is TWO levels deep — the owner's
  // model: the guide sections plus `metric-language` are MAJORS,
  // the metric chapter's other sections are MINORS under it (so
  // Denominators is a subheading of Metric language, not a peer of The
  // replay). The body renderer is deliberately tier-agnostic (every
  // section keeps its <h2>), so THIS is the pin on the tier data.
  // Scoped per TAB since the guide split (2026-12-11): registration
  // enforces that a parent is a SIBLING (same tab), and the metric
  // chapter's minors moved WITH metric-language into the metric-builder
  // tab — the tier data itself did not change.
  let majors = 0;
  let minors = 0;
  for (const d of shipped()) {
    const docMajors = d.sections.filter((s) => s.parent === undefined);
    const docMinors = d.sections.filter((s) => s.parent !== undefined);
    // Partition: the two classes cover the tab's set exactly.
    assert.equal(
      docMajors.length + docMinors.length,
      d.sections.length,
      `${d.id}: no section is unclassified or double-counted`,
    );
    majors += docMajors.length;
    minors += docMinors.length;
    // Every minor's parent exists, IS a major of the SAME tab, precedes
    // it in document order (TOC order must stay body order — the
    // driver's index pins line the two lists up), and every minor hangs
    // off the SAME chapter.
    for (const m of docMinors) {
      const idx = d.sections.findIndex((s) => s.id === m.parent);
      assert.ok(idx >= 0, `${d.id}/${m.id}: parent "${m.parent}" exists`);
      assert.equal(d.sections[idx].parent, undefined, `${d.id}: ${m.parent} is a major`);
      assert.ok(idx < d.sections.indexOf(m), `${d.id}/${m.id} follows its parent`);
      assert.equal(m.parent, 'metric-language', `${d.id}/${m.id} hangs off the metric chapter`);
    }
    // No depth beyond two: no minor's parent may itself be a minor
    // (registration enforces this too — registerDoc rejects a nested
    // parent, this pins the shipped data against the same rule).
    const minorIds = new Set(docMinors.map((s) => s.id));
    for (const m of docMinors) {
      assert.equal(minorIds.has(m.parent), false, `${d.id}: ${m.parent} must not itself be a minor`);
    }
  }
  // The model's counts: 57 majors (every guide section, including the
  // 2026-12-21 splits of the single-section tabs and the Analysis primitives
  // split of Combat / Visibility sampling / Buy thresholds, plus the metric
  // chapter's `metric-language`) and the metric chapter's 13 minors.
  assert.equal(majors, 59, 'the guide sections (after the 2026-12-21 tab splits, and component-kinds on 2026-12-31) + Metric language');
  assert.equal(minors, 13, "the metric chapter's other sections");
});
