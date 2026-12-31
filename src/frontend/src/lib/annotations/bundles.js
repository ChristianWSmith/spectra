// The notes-file import and the notes without a demo (Settings' AnnotationBundles panel). Kept out of
// api.js so the replay's closure does not reach these service calls: the replay never imports a bundle.
// The bundle's preview stages and validates the file and writes nothing; the commit writes it.
import {
  chooseNotesFile,
  previewAnnotationBundle,
  commitAnnotationBundle,
  cancelAnnotationBundle,
  listOrphanAnnotationDocuments,
  deleteOrphanAnnotationDocument,
  deleteOrphanAnnotationDocuments,
} from '../services.js';

// pickNotesFile opens the file picker for a notes bundle; resolves to its path, or '' when cancelled.
export function pickNotesFile() {
  return chooseNotesFile();
}

// previewBundleImport stages and validates the bundle at path and resolves to what a commit would do
// (the decision, the counts, the annotator). Nothing is written. A refusal rejects with the text.
export function previewBundleImport(path) {
  return previewAnnotationBundle(path);
}

// commitBundleImport writes the previewed bundle (the pending one). A bundle no newer than the local
// document rejects with import_not_newer.
export function commitBundleImport() {
  return commitAnnotationBundle();
}

// cancelBundleImport drops the pending preview's staging.
export function cancelBundleImport() {
  return cancelAnnotationBundle();
}

// listOrphanDocuments resolves to the notes whose demo is not on this install, newest first.
export function listOrphanDocuments() {
  return listOrphanAnnotationDocuments();
}

// deleteOrphanDocument removes one orphaned document (its records; its pictures go in the sweep).
export function deleteOrphanDocument(matchHash, annotatorUuid) {
  return deleteOrphanAnnotationDocument(matchHash, annotatorUuid);
}

// deleteOrphanDocuments removes every orphaned document.
export function deleteOrphanDocuments() {
  return deleteOrphanAnnotationDocuments();
}
