<script>
  // Test harness for ExportVideoDialog: mounts one instance and drives its
  // open/close and loop/span props through globalThis, recording every Start
  // payload the dialog hands to onStart.
  import ExportVideoDialog from './export-video-bundle.js';

  let open = $state(false);
  let loop = $state(null);
  let span = $state(null);
  const starts = [];

  globalThis.__ev = {
    show(l = null, s = null) {
      loop = l;
      span = s;
      open = true;
    },
    hide() {
      open = false;
    },
    starts,
  };
</script>

<ExportVideoDialog
  {open}
  {loop}
  {span}
  onStart={(s) => {
    starts.push(s);
    open = false; // the parent closes the popup on Start, as Replay does
  }}
  onClose={() => (open = false)}
/>
