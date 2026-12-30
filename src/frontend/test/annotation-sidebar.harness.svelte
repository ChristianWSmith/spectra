<script>
  // Test harness for the notes panel: one AnnotationSidebar over a real notes store. The driver
  // steers the playhead through globalThis.__ctl (tick, resting, ready) and reads the seek and
  // pause calls from globalThis.__calls.
  import AnnotationSidebar from '../src/lib/components/AnnotationSidebar.svelte';
  import { createNotes } from '../src/lib/annotations/notesstore.svelte.js';

  const ROUNDS = [{ number: 1, startTick: 1000, endTick: 9000, freezeEndTick: 1100 }];
  let ctl = $state({ tick: 1500, resting: [], ready: true });
  const notes = createNotes(7);
  globalThis.__ctl = ctl;
  globalThis.__notes = notes;
  globalThis.__calls = { seeks: [], pauses: 0 };
  // The replay destroys its store when it goes; so does the harness, or old stores keep listening.
  $effect(() => () => notes.destroy());
</script>

<AnnotationSidebar
  matchId={7}
  {notes}
  rounds={ROUNDS}
  tickRate={64}
  tick={ctl.tick}
  resting={ctl.resting}
  ready={ctl.ready}
  onSeek={(t) => {
    globalThis.__calls.seeks.push(t);
    ctl.tick = t;
  }}
  onPause={() => {
    globalThis.__calls.pauses += 1;
  }}
/>
