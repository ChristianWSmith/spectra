<script>
  // Test harness for the notes panel: one AnnotationSidebar over a real notes store. The playhead is
  // a frame (globalThis.__ctl.frame) over frames every 100 ticks from 1000; resting is the store's own
  // rule (restingRecords), so the driver steers frame and playing and reads the seek and pause calls
  // from globalThis.__calls.
  import AnnotationSidebar from '../src/lib/components/AnnotationSidebar.svelte';
  import { createNotes } from '../src/lib/annotations/notesstore.svelte.js';
  import { restingRecords, noteFrame } from '../src/lib/annotations/notes.js';

  const ROUNDS = [{ number: 1, startTick: 1000, endTick: 9000, freezeEndTick: 1100 }];
  const TICKS = Array.from({ length: 21 }, (_, i) => 1000 + i * 100);
  let ctl = $state({ frame: 0, playing: false, ready: true });
  const notes = createNotes(7);
  const resting = $derived(restingRecords(notes.records, TICKS, ctl.frame, ctl.playing));
  globalThis.__ctl = ctl;
  globalThis.__notes = notes;
  globalThis.__calls = { seeks: [], pauses: 0 };
  globalThis.__frameOf = (t) => noteFrame(TICKS, t);
  // The replay destroys its store when it goes; so does the harness, or old stores keep listening.
  $effect(() => () => notes.destroy());
</script>

<AnnotationSidebar
  matchId={7}
  {notes}
  rounds={ROUNDS}
  tickRate={64}
  ticks={TICKS}
  frame={ctl.frame}
  {resting}
  ready={ctl.ready}
  onSeek={(t) => {
    globalThis.__calls.seeks.push(t);
    ctl.frame = noteFrame(TICKS, t);
    ctl.playing = false;
  }}
  onPause={() => {
    globalThis.__calls.pauses += 1;
    ctl.playing = false;
  }}
/>
