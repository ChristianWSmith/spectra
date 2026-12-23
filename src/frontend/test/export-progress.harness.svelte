<script>
  // Test harness for ExportProgress: mounts the one panel with no props (the
  // panel reads the job store and the progress event itself). The driver
  // rewrites the import below to the compiled panel bundle.
  import ExportProgress from './export-progress-bundle.js';
</script>

<ExportProgress />
