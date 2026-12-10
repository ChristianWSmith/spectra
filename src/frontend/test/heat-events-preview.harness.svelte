<script>
  // Test harness for HeatEventsPreview: one popup whose props the driver sets through
  // globalThis.__setProps, with a spectra stub that records navigations.
  import HeatEventsPreview from './components/HeatEventsPreview.js';

  let props = $state({
    open: true,
    kind: 'kills',
    loading: false,
    error: '',
    result: null,
    map: '',
    offset: 0,
    pageSize: 0,
    onPage: null,
    spectra: globalThis.__spectra,
    onClose: () => {
      globalThis.__closed = (globalThis.__closed || 0) + 1;
    },
  });
  globalThis.__setProps = (p) => Object.assign(props, p);
</script>

<HeatEventsPreview
  open={props.open}
  spectra={props.spectra}
  kind={props.kind}
  loading={props.loading}
  error={props.error}
  result={props.result}
  map={props.map}
  offset={props.offset}
  pageSize={props.pageSize}
  onPage={props.onPage}
  onClose={props.onClose}
/>
