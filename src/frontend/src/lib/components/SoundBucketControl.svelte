<script>
  // SoundBucketControl — one sound bucket row: a 0..100 volume fader and a mute
  // toggle button. The replay's volume popover (views/Replay.svelte) and the
  // export settings popup (components/ExportVideoDialog.svelte) both render
  // their sound rows with this, so the look and the behaviour match.
  //
  // The component owns no state: the parent holds the level and the mute and
  // answers the callbacks. Classes come from public/style.css (rp-vol-row,
  // rp-vol-range), shared by both views.
  //
  // Props:
  //   id          string   the range input's id (the row label targets it)
  //   label       string   the row's visible name
  //   value       number   the fader level, 0..100 (integers)
  //   muted       boolean  the mute toggle's pressed state
  //   disabled    boolean  disables the fader and the toggle (default false)
  //   rangeAria   string   the fader's aria-label
  //   muteAria    string   the mute toggle's aria-label
  //   muteTitle   string   the toggle's title while unmuted
  //   unmuteTitle string   the toggle's title while muted
  //   onInput     (event) => void  the fader's input event
  //   onChange    () => void       the fader's change event (commit)
  //   onToggleMute () => void      the mute toggle's click
  let {
    id,
    label,
    value,
    muted = false,
    disabled = false,
    rangeAria,
    muteAria,
    muteTitle,
    unmuteTitle,
    onInput = () => {},
    onChange = () => {},
    onToggleMute = () => {},
  } = $props();
</script>

<div class="rp-vol-row">
  <label class="field-label" for={id}>{label}</label>
  <input
    class="rp-vol-range"
    {id}
    type="range"
    min="0"
    max="100"
    {value}
    {disabled}
    oninput={onInput}
    onchange={() => onChange()}
    aria-label={rangeAria}
  />
  <button
    class="btn small"
    class:warn={muted}
    aria-pressed={muted}
    aria-label={muteAria}
    title={muted ? unmuteTitle : muteTitle}
    {disabled}
    onclick={() => onToggleMute()}
    ><span class="codicon {muted ? 'codicon-mute' : 'codicon-unmute'}" aria-hidden="true"></span></button
  >
</div>
