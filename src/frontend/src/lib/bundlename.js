// The default file name the Build-plugin save dialog offers: the bundle's
// id (its slug, already filesystem-safe) and version, joined as
// `<id>-<version>.json`, e.g. myplugin-1.0.0.json. The version is
// sanitised to the same safe alphabet; an empty version falls back to
// `<id>.json`, and an empty id to the manifest's own file name.
export function bundleFileName(id, version) {
  const base = String(id || '').replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '') || 'spectra-plugin';
  const ver = String(version || '').trim().replace(/[^A-Za-z0-9._-]+/g, '-').replace(/^-+|-+$/g, '');
  return ver ? `${base}-${ver}.json` : `${base}.json`;
}
