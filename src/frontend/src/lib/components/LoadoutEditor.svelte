<script>
  // LoadoutEditor — Settings' minimum-loadout editor (the Analysis rules'
  // side-specific buy thresholds). Built on Dialog.svelte: Escape /
  // outside-click / focus-return come free; the busy gate (Save disabled
  // while the save is in flight) and the validation block are this
  // component's.
  //
  // The definition being edited is ONE player's cheapest set of gear for
  // one side and one tier (force/full). Categories come from
  // GetEquipmentCatalog (primary · secondary · armor · utility · kit);
  // quantities follow the CS2 carry limits in lib/loadoutdefs.js (maxQty /
  // MAX_UTILITY — weapons, armor and the kit are one, a flashbang two,
  // every other grenade one, four grenades in total). The live total is
  // computed client-side from the catalog for DISPLAY only: the backend
  // remains the validation authority (SetAnalysisConfig rejects a side
  // whose Full value falls below its Force value).
  //
  // Validation blocks Save in BOTH directions (§9): raising Force above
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
    qtyIssue,
    orderIssue,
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
  const qtyErr = $derived(qtyIssue(draft));
  const orderErr = $derived(
    pricesAvailable
      ? orderIssue({ side, tier: kind, items: draft, loadouts, byId })
      : null,
  );
  // Save is blocked while a quantity or an order rule is broken — the
  // message under the buttons names which one. Without prices neither
  // check can run, so Save is blocked too: an un-priceable loadout can
  // never be validated (the backend would reject it anyway).
  const blocked = $derived(!!qtyErr || !!orderErr || !pricesAvailable);

  const sideWord = $derived(side === 'ct' ? 'CT' : 'T');
  const tierWord = $derived(kind === 'force' ? 'Force' : 'Full');
  const title = $derived(fill(S.settings.loadoutEditorTitle, { side: sideWord, tier: tierWord }));

  // Categories in the fixed order, each with the catalog's rows.
  const groups = $derived(
    LOADOUT_CATEGORIES.map((cat) => ({
      cat,
      label:
        cat === 'primary'
          ? S.settings.loadoutCatPrimary
          : cat === 'secondary'
            ? S.settings.loadoutCatSecondary
            : cat === 'armor'
              ? S.settings.loadoutCatArmor
              : cat === 'utility'
                ? S.settings.loadoutCatUtility
                : S.settings.loadoutCatKit,
      rows: (catalog || []).filter((c) => c && c.category === cat),
    })).filter((g) => g.rows.length),
  );

  // Reset + seed the draft from the stored definition on every open.
  $effect(() => {
    if (!open) return;
    draft = (items || []).map((it) => ({ id: it.id, qty: Number(it.qty) || 1 }));
    error = '';
    busy = false;
  });

  function qtyOf(id) {
    const hit = draft.find((d) => d.id === id);
    return hit ? Number(hit.qty) || 0 : 0;
  }

  // add/remove: a toggle for one-unit gear, an increment for grenades.
  function toggle(id) {
    const row = byId.get(id);
    if (qtyOf(id) > 0) {
      draft = draft.filter((d) => d.id !== id);
      return;
    }
    const cap = maxQty(row || { id });
    draft = [...draft, { id, qty: Math.min(1, cap) }];
  }

  // bump moves a grenade's quantity by delta, clamped to its own cap and
  // to the whole-utility ceiling (a fourth grenade is refused whatever
  // kind it is).
  function bump(id, delta) {
    const row = byId.get(id);
    const cap = maxQty(row || { id });
    const cur = qtyOf(id);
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

  async function save() {
    if (blocked || busy) return;
    busy = true;
    error = '';
    try {
      await onSave(draft.map((d) => ({ id: d.id, qty: Number(d.qty) || 0 })));
      busy = false;
      onClose();
    } catch (e) {
      busy = false;
      error = errText(e); // backend rejection — stay open, say why
    }
  }

  function cancel() {
    if (busy) return;
    onClose();
  }
</script>

<Dialog
  {open}
  label={S.settings.loadoutEditorLabel}
  panelClass="lo-panel"
  onClose={cancel}
>
  <div class="lo-head">
    <h3 class="lo-title">{title}</h3>
    <p class="muted lo-intro">{S.settings.loadoutEditorIntro}</p>
  </div>

  {#if !pricesAvailable}
    <p class="note-amber lo-noprices">{S.settings.loadoutEditorNoPrices}</p>
  {/if}

  <div class="lo-cats">
    {#each groups as g (g.cat)}
      <section class="lo-cat" aria-label={g.label}>
        <h4 class="field-label lo-cat-head">{g.label}</h4>
        <div class="lo-items">
          {#each g.rows as row (row.id)}
            {@const q = qtyOf(row.id)}
            {@const cap = maxQty(row)}
            <div class="lo-item" class:on={q > 0}>
              <button
                type="button"
                class="lo-pick"
                aria-pressed={q > 0}
                title={row.id}
                onclick={() => toggle(row.id)}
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
                    aria-label={fill(S.settings.loadoutQtyMaxed, { max: cap })}
                    disabled={q <= 0}
                    onclick={() => bump(row.id, -1)}>−</button
                  >
                  <span class="lo-qn" aria-live="polite">{q}</span>
                  <button
                    type="button"
                    class="btn small lo-step"
                    aria-label={fill(S.settings.loadoutQtyMaxed, { max: cap })}
                    disabled={q >= cap}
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
      <span class="field-label">{S.settings.loadoutPlayerValue}</span>
      <span class="lo-amt">{pricesAvailable && total != null ? `$${total}` : '—'}</span>
    </div>
    <div class="lo-total">
      <span class="field-label">{S.settings.loadoutTeamValue}</span>
      <span class="lo-amt"
        >{pricesAvailable && total != null ? `$${total * TEAM_SIZE}` : '—'}</span
      >
    </div>
  </div>

  {#if qtyErr}
    <p class="error lo-issue" role="alert">
      {qtyErr.kind === 'utility'
        ? fill(S.settings.loadoutUtilityMaxed, { max: qtyErr.max })
        : fill(S.settings.loadoutQtyMaxed, { max: qtyErr.max })}
    </p>
  {:else if orderErr}
    <p class="error lo-issue" role="alert">
      {fill(orderErr.code === 'force-above-full' ? S.settings.loadoutOrderForceHigh : S.settings.loadoutOrderFullLow, {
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
      <button class="btn" disabled={busy} onclick={cancel}>{S.settings.loadoutCancel}</button>
      <button class="btn primary" disabled={busy || blocked} onclick={save}>
        <span class="codicon codicon-save" aria-hidden="true"></span>
        {S.settings.loadoutSaveLoadout}
      </button>
    </span>
  </div>
</Dialog>
