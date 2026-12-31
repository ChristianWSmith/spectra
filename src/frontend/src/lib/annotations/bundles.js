// The notes without a demo (Settings' AnnotationBundles panel): the notes whose demo is not on this
// install, listed and deleted. The import of a notes file is bundleimport.js.
import {
  listOrphanAnnotationDocuments,
  deleteOrphanAnnotationDocument,
  deleteOrphanAnnotationDocuments,
} from '../services.js';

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
