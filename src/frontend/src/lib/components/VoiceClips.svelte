<script>
  // The voice notes of one note, one row each: a play or pause button, the progress through the clip
  // (00:01 / 00:07), the clip's length, the annotator's nickname, and an optional remove control. The
  // notes panel's list and its editor both show these. The progress ticks while a clip of this list
  // plays; the player (voice.js createNotePlayer) owns the playing clip and each clip's position.
  import { annotations as A } from '../strings/index.js';
  import { clockText } from '../annotations/voice.js';

  let {
    clips = [], // [{ sha256, seconds }] in the note's order; seconds is the clip's length
    who = '', // the annotator's nickname, shown beside each clip
    label = '', // the list's accessible name
    playing = '', // the sha256 of the clip playing now ('' when none)
    positionOf = () => 0, // (sha256) => seconds into that clip
    onToggle, // (sha256) => play, or pause when it is the one playing
    onRemove = null, // (index) => remove the clip; null leaves the remove control out
    removeDisabled = false,
  } = $props();

  // tick advances while one of these clips plays, so the progress text is read again.
  let tick = $state(0);
  const hasPlaying = $derived(clips.some((c) => c.sha256 === playing));
  $effect(() => {
    if (!hasPlaying) return;
    const id = setInterval(() => (tick += 1), 250);
    return () => clearInterval(id);
  });

  // progressText is "00:01 / 00:07": where the clip is, and how long it is.
  function progressText(c) {
    void tick;
    void playing;
    const at = Math.min(positionOf(c.sha256), c.seconds || Infinity);
    return `${clockText(at)} / ${clockText(c.seconds)}`;
  }
</script>

<ul class="voice-clips" aria-label={label}>
  {#each clips as c, i (c.sha256 + ':' + i)}
    <li class="voice-clip">
      <button
        class="btn small ghost voice-clip-play"
        aria-label={playing === c.sha256 ? A.voicePause : A.voicePlay}
        title={playing === c.sha256 ? A.voicePause : A.voicePlay}
        onclick={() => onToggle?.(c.sha256)}
      >
        <span class={["codicon", playing === c.sha256 ? "codicon-debug-pause" : "codicon-play"]} aria-hidden="true"></span>
      </button>
      <span class="voice-clip-time mono">{progressText(c)}</span>
      <span class="voice-clip-by muted">{who}</span>
      {#if onRemove}
        <span class="spacer"></span>
        <button
          class="btn small ghost"
          aria-label={A.voiceRemove}
          title={A.voiceRemove}
          onclick={() => onRemove(i)}
          disabled={removeDisabled}
        >
          <span class="codicon codicon-close" aria-hidden="true"></span>
        </button>
      {/if}
    </li>
  {/each}
</ul>

<style>
  .voice-clips {
    display: flex;
    flex-direction: column;
    gap: 2px;
    list-style: none;
    padding: 0;
    margin: 0;
  }
  .voice-clip {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  .voice-clip-time {
    font-size: 0.9em;
    white-space: nowrap;
  }
  .voice-clip-by {
    font-size: 0.85em;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
</style>
