<script>
  // LoadoutEditor — Settings' minimum-loadout editor (the Analysis rules'
  // side-specific buy thresholds). Built on Dialog.svelte: Escape /
  // outside-click / focus-return come free; the busy gate (Accept disabled
  // while the hand-off is in flight) and the validation block are this
  // component's.
  //
  // The primary action is ACCEPT, not a save (owner brief 2026-12-07): it
  // hands the draft to the parent, which STAGES it on the card (a
  // saved/unsaved chip) and commits nothing — Save rules in Settings is the
  // ONE commit, so N accepted edits produce one rule bump and one
  // background recompute.
  //
  // The definition being edited is ONE player's cheapest set of gear for
  // one side and one tier (force/full). Categories come from
  // GetEquipmentCatalog (primary · secondary · armor · utility ·
  // Miscellaneous); quantities follow the CS2 carry limits in
  // lib/loadoutdefs.js (maxQty / MAX_UTILITY — weapons, armor and the
  // misc pair are one, a flashbang two, every other grenade one, four
  // grenades in total). The picker OFFERS only what the edited side may
  // buy (sideAllowed / pickerRows, the cited side-restriction set) and
  // enforces the caps while selecting (pickBlocked / the stepper's
  // disabled state), so an illegal set cannot be built here; the live
  // total is computed client-side from the catalog for DISPLAY only: the
  // backend remains the validation authority (SetAnalysisConfig rejects
  // a side whose Full value falls below its Force value).
  //
  // primary · secondary · armor are mutually exclusive (radio behavior:
  // picking one clears the others; clicking the picked one clears it —
  // an empty slot is legal). Grenades and Miscellaneous stay
  // multi-select (a player may hold a defuse kit AND a zeus). A saved
  // item the side filter would drop still shows as selected (user data
  // is never stripped) — it simply is not offered as a new pick.
  //
  // Validation blocks Accept in BOTH directions (§9): raising Force above
  // the stored Full, or lowering Full below the stored Force, names the
  // side and the threshold to adjust. A backend rejection keeps the
  // dialog open with its own message — never a silent accept.
  import Dialog from './Dialog.svelte';
  import ErrorBanner from './ErrorBanner.svelte';
  import { iconURL } from '../replay/icons.js';
  import * as S from '../strings/index.js';
  const fill = S.fill;
  import {
    LOADOUT_CATEGORIES,
    TEAM_SIZE,
    MAX_UTILITY,
    catalogMap,
    loadoutValue,
    maxQty,
    utilityCount,
    pickerRows,
    pickBlocked,
    qtyOf,
    qtyIssue,
    orderIssue,
    isRadioCategory,
  } from '../loadoutdefs.js';
  import { errText } from '../services.js';

  let {
    open = false,
    // kind: 'force' | 'full', side: 't' | 'ct' — which of the four
    // definitions this dialog edits (its label and its validation half).
    kind = 'force',
    side = 't',
    // The stored definition for this slot + the WHOLE loadout config, so
    // the order check can compare against the other tier on this side.
    items = [],
    loadouts = null,
    // [{id, category, price}] — the extracted equipment catalog.
    catalog = [],
    // false → prices are unknown: no dollar figures, no order check.
    pricesAvailable = false,
    // The icon manifest for the equipment silhouettes (null → text labels).
    icons = null,
    onSave = () => {},
    onClose = () => {},
  } = $props();

  let draft = $state([]); // [{id, qty}] — the working copy, reset per open
  let error = $state('');
  let busy = $state(false);

  const byId = $derived(catalogMap(catalog));
  const total = $derived(loadoutValue(draft, byId));
  const qtyErr = $derived(qtyIssue(draft, byId));
  const orderErr = $derived(
    pricesAvailable
      ? orderIssue({ side, tier: kind, items: draft, loadouts, byId })
      : null,
  );
  // Accept is blocked while a quantity or an order rule is broken — the
  // message under the buttons names which one. Without prices neither
  // check can run, so Accept is blocked too: an un-priceable loadout can
  // never be validated (the backend would reject it at commit anyway).
  const blocked = $derived(!!qtyErr || !!orderErr || !pricesAvailable);

  const sideWord = $derived(side === 'ct' ? 'CT' : 'T');
  const tierWord = $derived(kind === 'force' ? 'Force' : 'Full');
  const title = $derived(fill(S.analysisrules.loadoutEditorTitle, { side: sideWord, tier: tierWord }));

  // Categories in the fixed order, each with the catalog's rows: the
  // side filter drops what this side cannot buy (a saved item stays —
  // pickerRows keeps a draft selection), then each category sorts by
  // price high → low. An EMPTY category does not render a heading.
  const groups = $derived(
    LOADOUT_CATEGORIES.map((cat) => ({
      cat,
      radio: isRadioCategory(cat),
      label:
        cat === 'primary'
          ? S.analysisrules.loadoutCatPrimary
          : cat === 'secondary'
            ? S.analysisrules.loadoutCatSecondary
            : cat === 'armor'
              ? S.analysisrules.loadoutCatArmor
              : cat === 'utility'
                ? S.analysisrules.loadoutCatUtility
                : S.analysisrules.loadoutCatMisc,
      rows: pickerRows(
        (catalog || []).filter((c) => c && c.category === cat),
        side,
        draft,
      ),
    })).filter((g) => g.rows.length),
  );

  // Reset + seed the draft from the definition being edited on every open
  // (the staged one when the card carries an uncommitted accept).
  $effect(() => {
    if (!open) return;
    draft = (items || []).map((it) => ({ id: it.id, qty: Number(it.qty) || 1 }));
    error = '';
    busy = false;
  });

  // toggle is the picker's one action: click a picked item to remove it
  // (always legal — that is how a radio slot empties too), click an
  // unpicked one to add it. In a radio category (primary · secondary ·
  // armor) adding CLEARS the category's other item first, so the
  // selection stays single; grenades and Miscellaneous accumulate.
  function toggle(row) {
    const id = row.id;
    if (qtyOf(draft, id) > 0) {
      draft = draft.filter((d) => d.id !== id);
      return;
    }
    // A blocked pick refuses here too, not only through the disabled
    // button: the ceiling is an invariant of the draft, not of the event.
    if (pickBlocked(row, draft, byId)) return;
    const cat = row.category;
    const base = isRadioCategory(cat)
      ? draft.filter((d) => (byId.get(d.id) || {}).category !== cat)
      : draft;
    const cap = maxQty(row);
    draft = [...base, { id, qty: Math.min(1, cap) }];
  }

  // bump moves a grenade's quantity by delta, clamped to its own cap and
  // to the whole-utility ceiling (a fourth grenade is refused whatever
  // kind it is — the same rule the picker's disabled state enforces, so
  // this is the defensive twin of pickBlocked).
  function bump(id, delta) {
    const row = byId.get(id);
    const cap = maxQty(row || { id });
    const cur = qtyOf(draft, id);
    const next = Math.max(0, Math.min(cap, cur + delta));
    if (next === 0) {
      draft = draft.filter((d) => d.id !== id);
      return;
    }
    const others = draft.reduce(
      (n, d) => n + (d.id === id ? 0 : Number(d.qty) || 0),
      0,
    );
    if (delta > 0 && others + next > MAX_UTILITY) return; // whole-utility ceiling
    draft = draft.map((d) => (d.id === id ? { ...d, qty: next } : d));
  }

  // Why a row cannot be picked right now (null = it can). The picker
  // blocks the selection instead of erroring after it (the utility
  // ceiling and the per-item caps are physical here).
  function pickTitle(row) {
    const blocked = pickBlocked(row, draft, byId);
    if (blocked) return fill(S.analysisrules.loadoutGrenadeFull, { max: blocked.max });
    return row.id;
  }

  // Why the quantity stepper's "+" is inert: at this item's own cap, or
  // at the four-grenade ceiling. (The stepper only exists for a cap > 1,
  // so this is the flashbang's second slot.)
  function stepTitle(row) {
    const cap = maxQty(row);
    if (qtyOf(draft, row.id) >= cap)
      return fill(S.analysisrules.loadoutQtyMaxed, { max: cap });
    return fill(S.analysisrules.loadoutGrenadeFull, { max: MAX_UTILITY });
  }

  // accept hands the draft to the parent (staged, never persisted here).
  async function accept() {
    if (blocked || busy) return;
    busy = true;
    error = '';
    try {
      await onSave(draft.map((d) => ({ id: d.id, qty: Number(d.qty) || 0 })));
      busy = false;
      onClose();
    } catch (e) {
      busy = false;
      error = errText(e); // hand-off failure — stay open, say why
    }
  }

  function cancel() {
    if (busy) return;
    onClose();
  }
</script>

<Dialog
  {open}
  label={S.analysisrules.loadoutEditorLabel}
  panelClass="lo-panel"
  onClose={cancel}
>
  <div class="lo-head">
    <h3 class="lo-title">{title}</h3>
    <p class="muted lo-intro">{S.analysisrules.loadoutEditorIntro}</p>
  </div>

  {#if !pricesAvailable}
    <p class="note-amber lo-noprices">{S.analysisrules.loadoutEditorNoPrices}</p>
  {/if}

  <div class="lo-cats">
    {#each groups as g (g.cat)}
      <section class="lo-cat" aria-label={g.label}>
        <h4 class="field-label lo-cat-head">{g.label}</h4>
        <div class="lo-items" role={g.radio ? 'radiogroup' : undefined} aria-label={g.radio ? g.label : undefined}>
          {#each g.rows as row (row.id)}
            {const q = $derived(qtyOf(draft, row.id))}
            {const cap = $derived(maxQty(row))}
            {const blocked = $derived(pickBlocked(row, draft, byId))}
            {const full = $derived(g.cat === 'utility' && utilityCount(draft, byId) >= MAX_UTILITY)}
            <div class={["lo-item", { on: q > 0, "lo-off": !!blocked }]}>
              <button
                type="button"
                class="lo-pick"
                role={g.radio ? 'radio' : undefined}
                aria-checked={g.radio ? q > 0 : undefined}
                aria-pressed={g.radio ? undefined : q > 0}
                disabled={!!blocked}
                title={pickTitle(row)}
                onclick={() => toggle(row)}
              >
                {#if iconURL(row.id, icons)}
                  <img class="lo-ico" src={iconURL(row.id, icons)} alt="" />
                {:else}
                  <span class="lo-ico lo-ico-text">{row.id}</span>
                {/if}
                <span class="lo-name">{row.id}</span>
                {#if pricesAvailable}<span class="lo-price">${row.price}</span>{/if}
              </button>
              {#if g.cat === 'utility' && q > 0 && cap > 1}
                <span class="lo-qty">
                  <button
                    type="button"
                    class="btn small lo-step"
                    aria-label={fill(S.analysisrules.loadoutQtyMaxed, { max: cap })}
                    disabled={q <= 0}
                    onclick={() => bump(row.id, -1)}>−</button
                  >
                  <span class="lo-qn" aria-live="polite">{q}</span>
                  <button
                    type="button"
                    class="btn small lo-step"
                    aria-label={stepTitle(row)}
                    title={stepTitle(row)}
                    disabled={q >= cap || full}
                    onclick={() => bump(row.id, 1)}>+</button
                  >
                </span>
              {/if}
            </div>
          {/each}
        </div>
      </section>
    {/each}
  </div>

  <div class="lo-totals">
    <div class="lo-total">
      <span class="field-label">{S.analysisrules.loadoutPlayerValue}</span>
      <span class="lo-amt">{pricesAvailable && total != null ? `$${total}` : '—'}</span>
    </div>
    <div class="lo-total">
      <span class="field-label">{S.analysisrules.loadoutTeamValue}</span>
      <span class="lo-amt"
        >{pricesAvailable && total != null ? `$${total * TEAM_SIZE}` : '—'}</span
      >
    </div>
  </div>

  {#if qtyErr}
    <p class="error lo-issue" role="alert">
      {qtyErr.kind === 'utility'
        ? fill(S.analysisrules.loadoutUtilityMaxed, { max: qtyErr.max })
        : fill(S.analysisrules.loadoutQtyMaxed, { max: qtyErr.max })}
    </p>
  {:else if orderErr}
    <p class="error lo-issue" role="alert">
      {fill(orderErr.code === 'force-above-full' ? S.analysisrules.loadoutOrderForceHigh : S.analysisrules.loadoutOrderFullLow, {
        side: sideWord,
      })}
    </p>
  {/if}

  {#if error}
    <ErrorBanner>{error}</ErrorBanner>
  {/if}

  <div class="row-between lo-actions">
    <span></span>
    <span class="lo-btns">
      <button class="btn" disabled={busy} onclick={cancel}>{S.analysisrules.loadoutCancel}</button>
      <button class="btn primary" disabled={busy || blocked} onclick={accept}>
        <span class="codicon codicon-check" aria-hidden="true"></span>
        {S.analysisrules.loadoutAccept}
      </button>
    </span>
  </div>
</Dialog>
