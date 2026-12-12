<script>
  // DocsPopup — the help sheet: the canonical Dialog wearing the manual's panel shape (see the style
  // block). The guide is ELEVEN documents, one per tab (registry.listDocs — user-guide.js registers
  // them in strip order): the tab strip under the header picks the tab, the left column lists THAT
  // tab's sections, and the body renders it. The header search marks matching text in the body and
  // steps through the marks as ONE cursor over every tab — a step past a tab's last mark lands on
  // the next tab's first, skipping the tabs with no match, and a step back past the first lands on
  // the previous tab's last (as if the documents were concatenated). Escape, backdrop click, focus
  // and role come from Dialog.svelte.
  //
  // Navigation is deliberately flat inside a tab: one list of that tab's sections in document order.
  // Clicking a section (or an in-manual link) scrolls its heading into view; an id that is not in
  // the open tab resolves to its OWNING tab (registry.findDocBySection), so a bare-id prose link
  // never dead-ends. Search does NOT filter the list — it marks the body and steps through it.
  //
  // State: transient (none of it outlives the session) — the open document, the query and the
  // current section, all component $state (dialogs never restore: AGENTS "State placement"; no
  // route query, no viewstate entry). Content is generic: every manual in the registry
  // (docs/manuals/index.js self-registers them); the strip appears only when there is more than one.
  import { tick } from 'svelte';
  import Dialog from './Dialog.svelte';
  import DocBlocks from './DocBlocks.svelte';
  import { listDocs, sectionAnchor, findDocBySection } from '../docs/registry.js';
  import '../docs/manuals/index.js'; // self-registering manuals
  import * as S from '../strings/index.js'; // chrome copy (strings-audit Check B)

  let { open = false, section = null, token = 0, onClose = () => {} } = $props();

  let docs = $state([]);
  let docIdx = $state(0);
  let bodyEl = $state(null);
  // The section the list highlights: set by goTo (a click, an in-manual link, the opening section).
  let current = $state('');
  // The header search: marks the matching text in the content (the section headings and the body,
  // never the section list) and steps through the matches.
  let query = $state('');
  let searchEl = $state(null);
  let matchIdx = $state(0);
  let matchCount = $state(0);

  // The landing machinery — PLAIN variables on purpose: the effect below sets them together with
  // its trigger and reads them after the render; making them $state would re-fire the effect on its
  // own writes.
  //   pendingSection — an open request's (or a cross-tab link's) section, landed once its tab has
  //                    rendered (an open may have to SWITCH tabs first);
  //   sectionOwned   — the open's tab switch is in flight: the tab-change run that follows counts
  //                    the marks and never repositions them (the open lands on its section, not on
  //                    a search mark);
  //   walk           — a cross-tab search walk { dir, left, origin }: where the cursor looks for
  //                    the next mark. dir -1 lands on the tab's LAST mark, so a BACKWARD step
  //                    survives the reset below; left counts the tabs still to visit (the current
  //                    one included); origin is where the walk started, for the all-empty return;
  //   prevOpen / prevTok / prevNeedle — what the last effect run saw, so ONE effect can tell an
  //                    open request from a new query from a tab change.
  let pendingSection = null;
  let sectionOwned = false;
  let walk = null;
  let prevOpen = false;
  let prevTok = null; // no run yet — the first open classifies through prevOpen anyway
  let prevNeedle = '';

  const doc = $derived(docs.length ? docs[Math.min(docIdx, docs.length - 1)] : null);
  const needle = $derived(query.trim().toLowerCase());

  // Refresh the registry view on every open: manuals register as an import side effect, and one
  // registered after first paint must show up on the next open.
  $effect.pre(() => {
    if (open) docs = listDocs();
  });

  // THE landing effect — ONE effect owns every landing (an open request, a new query, a tab
  // change), so a section scroll and a match scroll can never fight over the body's scrollTop. An
  // open request (token/section — incl. the same section asked for again, the token changes)
  // resolves its section to the OWNING tab and scrolls there once the tab has rendered; a new query
  // starts in the open tab and only walks on when that tab has no mark of its own; a tab change
  // lands the search cursor (its first mark, or its LAST when the change came from a backward
  // step). The marks are rebuilt by DocBlocks after the render, so every count runs after a tick.
  $effect(() => {
    const isOpen = open;
    const tok = token;
    const target = section;
    const q = needle;
    void docIdx; // a tab change (a click, a step, a walk, an open's switch) re-runs the landing
    void doc;
    void docs;
    void bodyEl;
    if (!isOpen) {
      prevOpen = false;
      return;
    }
    // Not ready yet (the registry or the body is not there): keep the prev* flags, so this open
    // still classifies as an open when the ready run comes.
    if (!docs.length || !bodyEl || !doc) return;
    const reopened = !prevOpen;
    const isToken = reopened || tok !== prevTok;
    const isQuery = q !== prevNeedle;
    prevOpen = true;
    prevTok = tok;
    prevNeedle = q;

    // A new query starts in the tab that is open; an empty query never walks.
    if (isQuery) walk = q ? { dir: 1, left: docs.length, origin: docIdx } : null;
    if (isToken) {
      // A null request (the sidebar Help) and an unknown id both land at the guide's top — the
      // Overview tab's first section. The landing is the SECTION's; a persisted query does not
      // re-walk on open.
      walk = null;
      const owner = (target && findDocBySection(target)) || docs[0];
      const land = target && findDocBySection(target) ? target : owner.sections[0].id;
      pendingSection = land;
      const i = docs.findIndex((d) => d.id === owner.id);
      if (i !== docIdx) {
        sectionOwned = true; // the tab-change run that follows counts only
        activateTab(i);
      }
    }

    void tick().then(() => {
      if (!open) return;
      // 1) an open request (or a cross-tab in-manual link) lands on its section, once its tab has
      //    rendered. The marks are COUNTED but never repositioned — the section scroll owns the
      //    landing. (A cross-tab link sets pendingSection outside this effect; the run its tab
      //    switch triggered arrives here the same way.)
      if (pendingSection != null) {
        if (doc && doc.sections.some((s) => s.id === pendingSection)) {
          const p = pendingSection;
          pendingSection = null;
          goTo(p, false);
          matchCount = marksOf().length;
          if (matchIdx >= matchCount) matchIdx = Math.max(0, matchCount - 1);
        }
        return; // otherwise the tab switch's re-run lands it
      }
      // 2) the open's tab switch: count the new tab's marks, never reposition them.
      if (sectionOwned) {
        sectionOwned = false;
        matchCount = marksOf().length;
        if (matchIdx >= matchCount) matchIdx = Math.max(0, matchCount - 1);
        return;
      }
      // 3) a query, a tab click or a cross-tab search step: land the cursor.
      matchCount = marksOf().length;
      if (matchCount > 0) {
        matchIdx = walk && walk.dir < 0 ? matchCount - 1 : 0; // a backward step → the LAST mark
        showMatch();
        walk = null;
        return;
      }
      // No mark in this tab: a walk looks in the other tabs — in its direction, wrapping, skipping
      // the empty ones, bounded by the tab count (left counts the tabs still to visit, this one
      // included, so the walk always ends back on its origin's side).
      if (walk && walk.left > 1) {
        walk = { ...walk, left: walk.left - 1 };
        activateTab(nextTab(walk.dir));
        return;
      }
      if (walk && docIdx !== walk.origin) {
        // Every tab was tried and none matches: back to where the search started.
        const origin = walk.origin;
        walk = null;
        activateTab(origin);
        return;
      }
      walk = null;
      matchIdx = 0;
    });
  });

  // Scroll a section's heading to the top of the body. A click or an in-manual link also moves focus
  // to the heading (userInitiated). The target need not be in the OPEN tab: an in-manual link may
  // name any section id, so an id that is not here resolves to its OWNING tab — switch, then land
  // once it has rendered (the landing effect above consumes pendingSection) — so a bare-id prose
  // link can never dead-end. Never a hash change: the hash is the router.
  function goTo(sectionId, userInitiated = false) {
    if (!bodyEl || !doc) return;
    const el = bodyEl.querySelector('#' + sectionAnchor(doc.id, sectionId));
    if (el) {
      current = sectionId;
      // bodyEl is position:relative, so offsetTop is section-relative.
      bodyEl.scrollTop = Math.max(0, el.offsetTop - 8);
      if (userInitiated) el.focus(); // section headings carry tabindex="-1"
      return;
    }
    const owner = findDocBySection(sectionId);
    if (owner && owner.id !== doc.id) {
      pendingSection = sectionId;
      activateTab(docs.findIndex((d) => d.id === owner.id));
      return;
    }
    // An unknown target goes to the top of the guide (the Overview tab's first section).
    const top = docs[0];
    if (top && top.id !== doc.id) {
      pendingSection = top.sections[0].id;
      activateTab(0);
      return;
    }
    current = doc.sections[0].id;
    bodyEl.scrollTop = 0;
  }

  // The content's match marks, in document order (the section headings and the body's marks).
  function marksOf() {
    return bodyEl ? [...bodyEl.querySelectorAll('mark.doc-hit')] : [];
  }

  // Show the current match: its mark wears .current, the body scrolls to it, and its section
  // becomes the one the list highlights.
  function showMatch() {
    const marks = marksOf();
    marks.forEach((m, i) => m.classList.toggle('current', i === matchIdx));
    const el = marks[matchIdx];
    if (!el || !bodyEl) return;
    bodyEl.scrollTop = Math.max(0, el.offsetTop - 8);
    const h2 = el.closest('.doc-section')?.querySelector('h2');
    const sec = h2 && doc ? doc.sections.find((s) => sectionAnchor(doc.id, s.id) === h2.id) : null;
    if (sec) current = sec.id;
  }

  // Step to the next (dir 1) or previous (dir -1) match. Inside the tab it is one move; past either
  // end the cursor WALKS the tabs in that direction — wrapping, skipping the tabs with no mark —
  // and lands on the target tab's first mark, or its LAST mark when stepping back (the walk keeps
  // its direction, so the landing above sets matchIdx to marks.length − 1, not 0). Focus stays in
  // the search box.
  function stepMatch(dir) {
    const n = matchCount;
    if (!n) return;
    const at = matchIdx + dir;
    if (at >= 0 && at < n) {
      matchIdx = at;
      showMatch();
      return;
    }
    walk = { dir, left: docs.length, origin: docIdx };
    activateTab(nextTab(dir));
  }

  // Escape in the search box clears a non-empty query first and stops there, so Dialog's backdrop
  // never sees it. An empty box lets Escape through (Dialog closes the sheet). Enter steps to the
  // next match, Shift+Enter to the previous; neither can close the sheet.
  function onSearchKey(e) {
    if (e.key === 'Escape' && query) {
      e.preventDefault();
      e.stopPropagation();
      query = '';
    } else if (e.key === 'Enter') {
      e.preventDefault();
      e.stopPropagation();
      stepMatch(e.shiftKey ? -1 : 1);
    }
  }

  // A tab click picks a tab outright: it never inherits a search walk (with an active query the
  // landing above puts the cursor on that tab's FIRST mark — the existing reset behaviour).
  function switchTo(i) {
    walk = null;
    activateTab(i);
  }

  // stripKey — the strip's keyboard: the arrow keys (and Home/End) move the selection with the
  // roving tabindex the canonical tabs element carries (the AnalysisPrimitives strip's handler),
  // so the element's markup never strands a tab one Tab-stop away. A key pick is a deliberate tab
  // pick — switchTo, like a click (it never inherits a search walk).
  function stripKey(e, i) {
    const last = docs.length - 1;
    let next = null;
    if (e.key === 'ArrowRight') next = i >= last ? 0 : i + 1;
    else if (e.key === 'ArrowLeft') next = i <= 0 ? last : i - 1;
    else if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = last;
    if (next === null) return;
    e.preventDefault();
    switchTo(next);
    e.currentTarget.parentElement?.children[next]?.focus();
  }

  // activateTab — switch the tab BODY: the strip's active tab, that tab's contents list and
  // body, scrolled to its top. The caller — a click, a key, an open request, a search walk — lands
  // whatever comes next through the landing effect above.
  function activateTab(i) {
    docIdx = i;
    current = docs[i].sections[0].id;
    if (bodyEl) bodyEl.scrollTop = 0;
  }

  // nextTab — the neighbour of the open tab in `dir`, wrapping over the strip.
  function nextTab(dir) {
    return (((docIdx + dir) % docs.length) + docs.length) % docs.length;
  }

  // Search-hit rendering for the section headings: plain segments as text, matched segments as
  // <mark class="doc-hit">. Matching is a plain lowercase indexOf, never a regex.
  function markSegments(text, q) {
    if (!q) return [{ text, hit: false }];
    const lower = text.toLowerCase();
    const out = [];
    let from = 0;
    for (;;) {
      const at = lower.indexOf(q, from);
      if (at < 0) break;
      if (at > from) out.push({ text: text.slice(from, at), hit: false });
      out.push({ text: text.slice(at, at + q.length), hit: true });
      from = at + q.length;
    }
    if (from < text.length) out.push({ text: text.slice(from), hit: false });
    return out;
  }
</script>

{#snippet marked(text)}{#each markSegments(text, needle) as seg, i (i)}{#if seg.hit}<mark class="doc-hit">{seg.text}</mark>{:else}{seg.text}{/if}{/each}{/snippet}

{#if doc}
  <Dialog open={open} label={doc.title} backClass="doc-back" panelClass="doc-panel" {onClose}>
    <div class="doc-head">
      <h1>{doc.title}</h1>
      {#if needle}
        <button
          class="btn doc-find-btn"
          type="button"
          disabled={matchCount === 0}
          title={S.common.searchPrev}
          aria-label={S.common.searchPrev}
          onclick={() => {
            stepMatch(-1);
            searchEl?.focus();
          }}
        >
          <span class="codicon codicon-chevron-up" aria-hidden="true"></span>
        </button>
        <button
          class="btn doc-find-btn"
          type="button"
          disabled={matchCount === 0}
          title={S.common.searchNext}
          aria-label={S.common.searchNext}
          onclick={() => {
            stepMatch(1);
            searchEl?.focus();
          }}
        >
          <span class="codicon codicon-chevron-down" aria-hidden="true"></span>
        </button>
      {/if}
      <input
        class="input doc-search"
        type="search"
        placeholder={S.common.searchSections}
        aria-label={S.common.searchSections}
        bind:value={query}
        bind:this={searchEl}
        onkeydown={onSearchKey}
      />
      <button class="btn" type="button" title={S.common.closeHelp} aria-label={S.common.closeHelp} onclick={onClose}>
        <span class="codicon codicon-close" aria-hidden="true"></span>
      </button>
    </div>
    {#if docs.length > 1}
      <!-- The strip is the canonical tabs element — `div.tabs[role=tablist]` +
           `.tab`, the shape PlayerProfile and AnalysisPrimitives draw theirs in
           (the ap-tab strip's chrome: no tabpanel pairing, the owner's ruling —
           the content below keeps its exact behaviour, the strip is chrome).
           Roving tabindex + the arrow keys (that strip's handler) keep keyboard
           switching working. -->
      <div class="tabs" role="tablist" aria-label={S.common.guideTabsLabel}>
        {#each docs as d, i (d.id)}
          <button
            type="button"
            role="tab"
            class="tab"
            class:active={i === docIdx}
            aria-selected={i === docIdx}
            tabindex={i === docIdx ? 0 : -1}
            onclick={() => switchTo(i)}
            onkeydown={(e) => stripKey(e, i)}>{d.title}</button
          >
        {/each}
      </div>
    {/if}
    <div class="doc-main">
      <nav class="doc-toc" aria-label={S.common.tocLabel}>
        {#each doc.sections as s (s.id)}
          <button
            type="button"
            class="doc-toc-item"
            class:active={current === s.id}
            aria-current={current === s.id ? 'true' : undefined}
            onclick={() => goTo(s.id, true)}>{s.title}</button
          >
        {/each}
      </nav>
      <div class="doc-body" bind:this={bodyEl}>
        {#each doc.sections as s (s.id)}
          <section class="doc-section">
            <!-- The anchor is composed from hand-authored ids (registry.sectionAnchor), stable across rewording. -->
            <h2 id={sectionAnchor(doc.id, s.id)} tabindex="-1">{@render marked(s.title)}</h2>
            {#if s.placeholder}
              <p class="doc-placeholder">{S.common.guideComingSoon}</p>
            {:else}
              <DocBlocks source={s.blocks} {needle} onNav={(id) => goTo(id, true)} />
            {/if}
          </section>
        {/each}
      </div>
    </div>
  </Dialog>
{/if}

<style>
  /* The search marks in the content: every match takes the global mark wash (style.css), the current one solid. */
  .doc-body :global(mark.doc-hit) {
    color: inherit;
  }
  .doc-body :global(mark.doc-hit.current) {
    background: var(--warn);
    color: var(--bg);
    box-shadow: 0 0 0 2px var(--warn);
  }

  /* Dialog owns the backdrop/panel ELEMENTS, hence :global() — the
     pk-/mo-/cf- component-panel precedent (MapPackPrompt: "The panel
     element belongs to Dialog.svelte, so the prompt's own size reaches
     it through a global selector"). The shape: NEAR-FULLSCREEN — the
     panel fills the viewport behind a small uniform 16px margin (the
     .replay-view precedent: 100vh/vw − 2×16px), centred on all four
     edges, so the --overlay-55 backdrop shows through as a visible
     margin and stays the backdrop-click target. The base .dlg-panel
     border + radius (var(--border), var(--radius)) therefore apply on
     every edge — the old right-sheet override that cancelled the right
     border and the right corners is gone. */
  :global(.dlg-back.doc-back) {
    justify-content: center;
    align-items: center;
    padding: 16px; /* the visible margin: backdrop wash on every edge */
  }
  :global(.dlg-panel.doc-panel) {
    width: calc(100vw - 32px); /* 100vw − 2×16px */
    height: calc(100vh - 32px); /* 100vh − 2×16px */
    max-height: none; /* the base modal cap (70vh) does not apply here */
    overflow: hidden; /* the panel is a flex column; the BODY scrolls */
    padding: 0;
    gap: 0;
  }

  .doc-head {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 12px 16px;
    border-bottom: 1px solid var(--border);
  }
  .doc-head h1 {
    flex: 1;
    margin: 0;
    font-size: 1.15rem;
    font-weight: 600;
  }
  /* The header search: left of Close, shrinking with the header
     (the title keeps flex: 1). */
  .doc-search {
    flex: 0 1 220px;
    min-width: 120px;
  }
  /* The match-stepper buttons (M1): glyph-sized, glued to the input by
     .doc-head's gap — they never grow with the header. */
  
  .doc-main {
    flex: 1;
    display: flex;
    min-height: 0;
  }
  .doc-toc {
    flex: 0 0 auto;
    width: 230px;
    overflow-y: auto;
    padding: 10px;
    border-right: 1px solid var(--border);
    display: flex;
    flex-direction: column;
    gap: 2px;
    align-items: stretch;
  }
  /* The section entries are buttons in this column — the contents list
     is the OPEN TAB's own (the tab strip lives above .doc-main). One
     button vocabulary for the nav column. */
  .doc-toc button {
    display: block;
    width: 100%;
    box-sizing: border-box;
    height: auto;
    background: none;
    border: 0;
    border-radius: var(--radius);
    color: var(--text);
    font: inherit;
    font-size: 0.92em;
    line-height: 1.3;
    text-align: left;
    white-space: normal;
    overflow-wrap: anywhere;
    padding: 5px 8px;
    cursor: pointer;
  }
  .doc-toc button:hover {
    background: var(--btn-hover-bg);
  }
  .doc-toc button.active {
    background: var(--btn-hover-bg);
    font-weight: 600;
  }
  /* --- Two-tier contents list (N3) ---------------------------------------
     A major's row is its nav button plus the subsection toggle (a
     sibling — nested buttons are invalid HTML); its minors sit in an
     indented column beneath. The toggle inherits .doc-toc button's
     reset, so it only needs to size itself and mute its glyph. */
  
  
  
  
  /* Dual highlight: the entry in view wears .active (unchanged — the
     wash PLUS the weight); the major CONTAINING it wears
     .parent-active — the same wash without the weight, plus an accent
     rail — so the nav reads "chapter + section" at a glance, and only
     ONE entry (the true current) ever carries aria-current. */
  
  /* The tab strip (one tab per guide tab, registration order) is the
     canonical `.tabs`/`.tab` element (style.css) — no local skin. */
  .doc-body {
    flex: 1;
    min-width: 0;
    overflow-y: auto;
    overscroll-behavior: contain; /* wheel input never escapes to the view behind */
    position: relative; /* goTo() reads section offsetTop against this */
    padding: 16px 22px 48px;
  }
  /* --- Section tiers + separators (C4, 2026-11-15) -----------------------
     The owner's report: every section heading renders at ONE size, so the
     metric chapter's subsections read as peers of their own chapter.
     The tier criterion is the registry's `parent` field (absent = major,
     set = minor, rendered as .doc-section.major/.minor) — applied
     GLOBALLY on that criterion, not scoped to #metric-language, so any
     future minor (or manual) gets the same treatment without a new
     selector (metric-language is the only major with minors today).

     The two h2 rules DECLARE the ladder instead of leaving it to the
     UA: majors keep the 1.5em default they already rendered at
     (font-size-less parent → 1.5em ≈ 1.5rem, so tier 1 is a no-op), and
     minors step down one clear size — level with the doc-title h1
     (1.15rem) and still above DocBlocks' content h3 (1.02rem), so the
     h1 → h2 → h3 ladder keeps no skip. NOT --fs-section: that is the
     panel-chrome section-label vocabulary, the wrong concept here.

     Separators are CSS, never content: the markdown subset degrades a
     literal `---` to text (pinned by docsmd.test.js), so each major
     AFTER the first carries the divider rule. The colour is
     var(--divider) — the panel's own divider token — with margin and
     padding so the line does not crowd the heading above it. */
  .doc-body .doc-section > h2 {
    font-size: 1.5rem;
  }
  
  
  .doc-placeholder {
    color: var(--muted);
    font-style: italic;
  }
</style>
