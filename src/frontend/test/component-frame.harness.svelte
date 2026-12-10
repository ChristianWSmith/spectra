<script>
  // Test harness for ComponentFrame: one surface holding several frames —
  // a builtin, a missing placement and (withUser) user sources that break
  // in each way the frame must contain — plus a probe paragraph that must
  // keep rendering whatever the frames do.
  import ComponentFrame from './components/ComponentFrame.js';

  // meta[slot] gives one user-source frame its component name and context
  // (spectra.state's namespace), so a driver can mount the same source as
  // different components or under different contexts.
  let { withUser = false, sources = {}, builtin = null, reads = null, meta = {} } = $props();
</script>

<section class="surface">
  <div data-slot="builtin"><ComponentFrame component={builtin} props={{ label: 'built' }} {reads} /></div>
  <div data-slot="missing"><ComponentFrame name="My overview" /></div>
  {#if withUser}
    {#each Object.entries(sources) as [slot, source] (slot)}
      <div data-slot={slot}><ComponentFrame {source} {reads} name={meta[slot]?.name ?? ''} context={meta[slot]?.context ?? null} /></div>
    {/each}
  {/if}
  <p id="probe">surface still renders</p>
</section>
