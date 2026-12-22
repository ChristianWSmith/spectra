<script>
  // UtilityReplayVolume: the utility library popup's own utility volume slider and mute toggle
  // (the Replay tab, beside the play control). It has no state of its own beyond the display: the
  // saved prefs are the source (utility_volume and mute_utility, the same keys Settings and the
  // regular replay's volume popover read and write), so a change here is the same change there.
  // The sound engine is the popup's (UtilityThrowReplay), passed in; it is applied live.
  import { onMount } from 'svelte';
  import * as S from '../strings/index.js';
  import { getPref, setPref } from '../services.js';
  import { MUTE_PREFS, prefMute, prefVolume } from '../replay/sfx.js';

  let { sfx } = $props();

  // The slider's value and the mute, 0..1 and boolean. Defaults until the saved prefs land.
  let vol = $state(prefVolume(null));
  let muted = $state(prefMute(null, 'utility'));
  let live = true;

  onMount(() => {
    Promise.all([
      getPref('utility_volume').catch(() => null),
      getPref(MUTE_PREFS.utility).catch(() => null),
    ]).then(([v, m]) => {
      if (!live) return;
      vol = prefVolume(v);
      muted = prefMute(m, 'utility');
    });
    return () => {
      live = false;
    };
  });

  // Live on input (the gain follows at once), persisted on change: the regular replay's rule.
  function onInput(e) {
    vol = Math.max(0, Math.min(1, Number(e.currentTarget.value) / 100));
    sfx?.setUtilityVolume(vol);
  }
  function onChange() {
    setPref('utility_volume', vol).catch(() => {});
  }
  function toggleMute() {
    muted = !muted;
    sfx?.setMuted('utility', muted);
    setPref(MUTE_PREFS.utility, muted).catch(() => {});
  }
</script>

<div class="utility-replay-audio" role="group" aria-label={S.replay.volUtilityAria}>
  <input
    class="utility-replay-vol"
    type="range"
    min="0"
    max="100"
    value={Math.round(vol * 100)}
    oninput={onInput}
    onchange={onChange}
    aria-label={S.replay.volUtilityAria}
    title={S.replay.volUtilityAria}
  />
  <button
    type="button"
    class="btn small"
    class:warn={muted}
    aria-pressed={muted}
    aria-label={S.replay.muteUtility}
    title={muted ? S.replay.unmuteUtility : S.replay.muteUtility}
    onclick={toggleMute}
    ><span class="codicon {muted ? 'codicon-mute' : 'codicon-unmute'}" aria-hidden="true"></span></button>
</div>

<style>
  .utility-replay-audio {
    display: flex;
    align-items: center;
    gap: 0.375rem;
    padding: 0.25rem 0.375rem;
    border-radius: 4px;
    background: rgba(10, 13, 18, 0.7);
  }
  .utility-replay-vol {
    width: 5rem;
    margin: 0;
  }
</style>
