<script>
  // VoicePopover — the volume popover behind a player's or a team's mute
  // button: a 0..100 voice-volume slider and a mute toggle for that one
  // player or team. This component owns the open flag, the panel, its
  // placement and dismissal. The TRIGGER is the caller's: it is passed as
  // a `trigger` snippet (so its class, icon and aria attributes keep the
  // caller's scoped CSS — PlayerCard / TeamColumn) and receives
  // { open, toggle, ref }: the button sets onclick={toggle}, aria-expanded
  // ={open}, and bind:this={ref.el} so the panel can anchor to it.
  //
  // The panel is position: fixed, placed from the trigger's rect: the
  // player cards and the team stack scroll (overflow), and a plain
  // absolute panel would be clipped there. Dismissal: a pointerdown
  // outside BOTH the trigger and the panel, or Escape, closes it.
  // Muting never touches `volume` — unmuting restores the slider.
  //
  // Prop contract (all pre-computed by the caller):
  //   trigger       snippet(v): the trigger button (see above)
  //   name          the player / team display name (copy fill)
  //   muted         voice muted → the toggle's pressed state and icon
  //   volume        0..100 slider value (session-only, caller-owned)
  //   onToggleMute()      flips the mute (the caller's existing handler)
  //   onSetVolume(pct)    slider input, pct = 0..100
  //   preload       (default false) mount the panel ONCE behind a `hidden`
  //                 wrapper and flip the attribute on open — the replay
  //                 cards' stutter fix (the canonical Popover's preload
  //                 mode, same shape and same rule: the attribute lives on
  //                 the wrapper, because .vp-pop's author display would
  //                 beat the UA `[hidden]` rule). Positioning is unaffected:
  //                 reposition() measures the TRIGGER's rect (ref.el), not
  //                 the panel's, and the wrapper is unpositioned, so a
  //                 fixed panel's containing block stays the viewport.
  import * as S from '../strings/index.js'; // chrome copy (strings-audit Check B)

  let {
    trigger,
    name = '',
    muted = false,
    volume = 100,
    preload = false,
    onToggleMute = () => {},
    onSetVolume = () => {},
  } = $props();

  const PANEL_W = 236; // the panel's rendered width (slider + toggle + value)
  let open = $state(false);
  const ref = $state({ el: null }); // the trigger element, bound by the snippet
  let panel = $state(null);
  let place = $state({ left: 0, top: 0, above: false });
  const toggle = () => (open = !open);
  const close = () => (open = false);

  // Anchor the panel to the trigger: above it when there is room (the
  // cards sit low in the column, the team head sits near the top), else
  // below it; clamped inside the viewport horizontally.
  function reposition() {
    if (!ref.el) return;
    const r = ref.el.getBoundingClientRect();
    const above = r.top > 120;
    place = {
      left: Math.max(8, Math.min(r.left, window.innerWidth - PANEL_W - 8)),
      top: above ? r.top - 6 : r.bottom + 6,
      above,
    };
  }

  $effect(() => {
    if (!open || !ref.el) return;
    reposition();
    const onDown = (e) => {
      const t = e.target;
      if (ref.el.contains(t) || (panel && panel.contains(t))) return;
      close();
    };
    const onKey = (e) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      close();
    };
    document.addEventListener('pointerdown', onDown, true);
    document.addEventListener('keydown', onKey);
    window.addEventListener('resize', reposition);
    window.addEventListener('scroll', reposition, true);
    return () => {
      document.removeEventListener('pointerdown', onDown, true);
      document.removeEventListener('keydown', onKey);
      window.removeEventListener('resize', reposition);
      window.removeEventListener('scroll', reposition, true);
    };
  });

  const style = $derived(
    place.above
      ? `left:${place.left}px;bottom:${window.innerHeight - place.top}px;`
      : `left:${place.left}px;top:${place.top}px;`,
  );
</script>

{@render trigger({
  get open() {
    return open;
  },
  toggle,
  ref,
})}

{#snippet panelEl()}
  <div
    class="vp-pop"
    bind:this={panel}
    role="group"
    aria-label={S.fill(S.replay.voicePopoverAria, { name })}
    {style}
  >
    <input
      class="vp-range"
      type="range"
      min="0"
      max="100"
      step="1"
      value={volume}
      aria-label={S.fill(S.replay.voiceSliderAria, { name })}
      oninput={(e) => onSetVolume(Number(e.currentTarget.value))}
    />
    <span class="vp-value num" aria-hidden="true">{volume}%</span>
    <button
      type="button"
      class="btn small"
      class:warn={muted}
      aria-pressed={muted}
      aria-label={S.fill(muted ? S.replay.voiceUnmuteAria : S.replay.voiceMuteAria, { name })}
      title={S.fill(muted ? S.replay.voiceUnmuteAria : S.replay.voiceMuteAria, { name })}
      onclick={onToggleMute}
      ><span class="codicon {muted ? 'codicon-mute' : 'codicon-unmute'}" aria-hidden="true"></span></button
    >
  </div>
{/snippet}

{#if preload}
  <!-- Preload mode: mounted once, shown by flipping `hidden` on THIS
       wrapper (never on .vp-pop — its author display beats the UA
       `[hidden]` rule). Dismissal stays gated on `open` above. -->
  <span class="vp-slot" hidden={!open}>{@render panelEl()}</span>
{:else if open}
  {@render panelEl()}
{/if}

<style>
  /* vp- = VoicePopover's one prefix (AGENTS.md CSS rule). Fixed-position
     so the card / column scroll containers cannot clip it. */

  /* The preload slot generates NO box while shown: .pc-head and .tc-head
     are flex containers WITH a gap, so an in-flow slot would eat one gap
     segment (4 px of the card head, 6 px of the team head) and shave that
     much off the name. While hidden this rule does not match, so the UA
     `[hidden] { display: none }` still takes the panel out of the
     rendering (an author display would beat it — the reason the attribute
     rides the slot and never .vp-pop). The transport's .rp-pop-host hosts
     are gapless, so their slot needs no such rule. */
  .vp-pop {
    position: fixed;
    z-index: 60;
    width: 236px;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px;
    background: var(--widget-bg);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    box-shadow: 0 4px 14px rgba(0, 0, 0, 0.4);
    white-space: nowrap;
  }

  .vp-slot:not([hidden]) {
    display: contents;
  }

  .vp-range {
    flex: 1 1 auto;
    min-width: 96px;
    accent-color: var(--accent);
  }

  .vp-value {
    flex: none;
    min-width: 3em;
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
</style>
