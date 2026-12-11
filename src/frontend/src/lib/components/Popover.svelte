<script>
  // Anchored popover dismissal. `anchor` is the element that owns the
  // popover — it contains both the trigger and the panel, so a pointerdown
  // outside it closes the popover; Escape closes from wherever focus is.
  //
  // Focus handling stays with the consumer: MatchPicker returns focus to
  // its trigger on close (and not when the pointer dismisses), which is
  // why the two reasons are separate callbacks.
  //
  // `preload` (opt-in, default false) mounts the children ONCE and shows
  // them with an attribute flip instead of mounting them on open — the
  // replay transport's popovers were stuttering on every open because a
  // mount + style/layout/paint block landed mid-playback. Two rules the
  // mode relies on:
  //   - the HIDDEN attribute goes on this wrapper, never on the panel:
  //     every .rp-* panel sets an author `display:flex`, which beats the
  //     UA `[hidden] { display: none }` rule, so hiding the panel root
  //     would silently show it;
  //   - the wrapper is an unpositioned, zero-content flex item of the
  //     anchor, so `.rp-pop`'s containing block is still the anchor and
  //     the geometry is identical to the mounted-on-open shape.
  // Preloaded content must be declarative: a consumer that measures
  // itself on mount reads zeros while hidden. Dismissal stays gated on
  // `open` — no listeners are registered while the panel is hidden.
  let {
    open = false,
    preload = false,
    anchor = null,
    onClose = () => {},
    onOutside = null,
    children,
  } = $props();

  $effect(() => {
    if (!open || !anchor) return;
    const outside = onOutside || onClose;
    const onDown = (e) => {
      if (!anchor.contains(e.target)) outside();
    };
    const onKey = (e) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      }
    };
    document.addEventListener('pointerdown', onDown, true);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('pointerdown', onDown, true);
      document.removeEventListener('keydown', onKey);
    };
  });
</script>

{#if preload}
  <!-- Preload mode: the children mount ONCE inside this wrapper and the
       `hidden` attribute (not a class, not a style) is what shows them.
       The wrapper carries it because the panels set an author display
       that would beat the UA `[hidden]` rule. -->
  <span hidden={!open}>{@render children()}</span>
{:else if open}
  {@render children()}
{/if}
