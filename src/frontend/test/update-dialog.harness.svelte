<script>
  // Test harness for UpdateDialog: mounts one instance, and exposes the
  // setupActive gate to the driver through globalThis.
  import UpdateDialog from '../.dom-cache/update-dialog/updatedialog-bundle.js';

  let blocked = $state(false);

  globalThis.__setBlocked = (v) => {
    blocked = v;
  };
</script>

<UpdateDialog {blocked} />
