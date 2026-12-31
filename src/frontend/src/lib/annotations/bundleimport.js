// The notes-file import, as the replay's notes panel uses it: pick a file, preview it for the match
// loaded in the replay, commit it to that match, or cancel the preview. The preview stages and
// validates the file and writes nothing; the commit writes it. The orphan list is in bundles.js
// (Settings only).
import {
  chooseNotesFile,
  previewAnnotationBundle,
  commitAnnotationBundle,
  cancelAnnotationBundle,
} from '../services.js';

// pickNotesFile opens the file picker for a notes bundle; resolves to its path, or '' when cancelled.
export function pickNotesFile() {
  return chooseNotesFile();
}

// previewBundleImport stages and validates the bundle at path for the match matchId and resolves to
// what a commit would do (the decision, the counts, the annotator). Nothing is written. A bundle of
// another match rejects with bundle_other_match; a refusal rejects with its text.
export function previewBundleImport(matchId, path) {
  return previewAnnotationBundle(matchId, path);
}

// commitBundleImport writes the previewed bundle (the pending one) to matchId. A bundle no newer than
// the local document rejects with import_not_newer.
export function commitBundleImport(matchId) {
  return commitAnnotationBundle(matchId);
}

// cancelBundleImport drops the pending preview's staging.
export function cancelBundleImport() {
  return cancelAnnotationBundle();
}
