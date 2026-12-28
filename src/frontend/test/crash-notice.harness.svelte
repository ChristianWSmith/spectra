<script>
  // Test harness for CrashNotice: the notice as the app mounts it, with the
  // start-up state the test sets (crashnotice.svelte.js).
  import CrashNotice from '../src/lib/components/CrashNotice.svelte';
  import { crashNotice } from '../src/lib/crashnotice.svelte.js';
  let { show = true, jobs = [] } = $props();
  crashNotice.show = show;
  crashNotice.jobs = jobs;
</script>

<CrashNotice />
