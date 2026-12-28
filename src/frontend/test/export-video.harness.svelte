<script>
  // Test harness for ExportVideoDialog: mounts one instance and drives its
  // open/close and rounds props through globalThis, recording every Start
  // payload the dialog hands to onStart.
  import ExportVideoDialog from './export-video-bundle.js';

  let open = $state(false);
  let rounds = $state(null);
  // Two players, one per team (the live roster rows the Replay view passes).
  const roster = [
    { steamId: '111', name: 'alpha', team: 'ct' },
    { steamId: '222', name: 'bravo', team: 't' },
  ];
  const starts = [];

  globalThis.__ev = {
    show(r = null) {
      rounds = r;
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
  {rounds}
  {roster}
  mapName="de_dust2"
  teamNames={{ ct: 'Counter', t: 'Terror' }}
  onStart={(s) => {
    starts.push(s);
    open = false; // the parent closes the popup on Start, as Replay does
  }}
  onClose={() => (open = false)}
/>
