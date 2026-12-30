<script>
  // Test harness for CrashNotice: the notice as the app mounts it, with the
  // start-up state the test sets (crashnotice.svelte.js).
  import CrashNotice from '../src/lib/components/CrashNotice.svelte';
  import { crashNotice } from '../src/lib/crashnotice.svelte.js';
  import { untrack } from 'svelte';
  let { show = true, jobs = [] } = $props();
  crashNotice.show = untrack(() => show);
  crashNotice.jobs = untrack(() => jobs);
</script>

<CrashNotice />
