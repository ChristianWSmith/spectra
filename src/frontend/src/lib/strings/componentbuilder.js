// strings/componentbuilder.js — the Component builder view
// (views/ComponentBuilder.svelte): the list of built-in and yours, the
// source editor, the live preview and its save, and delete
// actions. {name} = a component name, {n} = a copy number, {line} /
// {err} = a source refusal (components.sourceAtLine).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const componentbuilder = {
  heading: 'Component builder',
  headNote: 'Write a component, check it, and preview it on a match or player.',
  listFilterAria: 'Filter components',
  listFilterPlaceholder: 'Search components…',
  componentsHeading: 'Components',
  builtinGroup: 'Built-in',
  yoursGroup: 'Yours',
  noUserComponents: 'None yet. Write one with New.',
  loadingList: 'Loading…',
  newLabel: 'New',
  newComponent: 'New component',
  editComponent: 'Edit component',
  fieldName: 'Name',
  namePlaceholder: 'Name your component…',
  fieldSource: 'Source',
  // Live check states, shown under the source.
  checking: 'Checking…',
  checkOk: 'Valid',
  // Save is refused while the source has a problem.
  saveBlockedTitle: 'Fix the problem in the source to save.',
  builtinReadOnly: 'This is the built-in version. Your edits replace it wherever it appears.',
  // Editing a built-in in place (owner ruling 43): the edited source is kept
  // as the built-in's override; restore brings the shipped source back.
  restoreDefault: 'Restore to default',
  restoreTitle: 'Discard your edit and use the shipped version',
  restoreConfirmTitle: 'Restore to default?',
  restoreConfirmMessage: 'Restore "{name}" to default? Your changes will be lost.',
  restoreConfirmLabel: 'Restore',
  // Use as my view (owner ruling 43): a surface renders the placed component.
  viewsNeedSave: 'Save the component to use it as a view.',
  surfaceMatch: 'Match View',
  surfaceProfile: 'Profile View',
  surfaceMaps: 'Maps View',
  useAsView: 'Use as my...',
  originLabel: 'Origin',
  filterBuiltIn: 'Built-in',
  filterCustom: 'Custom',
  filterPlugin: 'Plugin',
  viewLabel: 'View',
  filterNoView: 'no view',
  pluginsGroup: 'Plugins',
  pluginReadOnly: 'This component comes from a plugin, so it is read-only. Change the name and save to keep your own copy.',
  viewBusy: 'Working…',
  saveComponent: 'Save',
  cancelCompile: 'Cancel',
  cancelCompileTitle: 'Stop the check. Nothing is saved.',
  saving: 'Saving…',
  saved: 'Saved',
  deleteComponent: 'Delete',
  deleteAria: 'Delete {name}',
  deleteConfirmTitle: 'Delete component?',
  deleteConfirmMessage: 'Deletes "{name}". This can\'t be undone.',
  deleteConfirmLabel: 'Delete',
  // A document switch in the editor (another list row, New): the editor
  // asks before another component replaces unsaved changes.
  discardConfirmTitle: 'Discard unsaved changes?',
  discardConfirmMessage: 'Your changes to this component will be lost.',
  discardConfirmLabel: 'Discard',
  copyComponent: 'Copy',
  copyAria: 'Copy {name}',
  copyTitle: 'Save a copy of this component as your own',
  retry: 'Try again',
  dismissError: 'Dismiss',
  // Preview.
  previewHeading: 'Preview',
  contextLabel: 'Preview with',
  contextMatch: 'Match',
  contextPlayer: 'Player',
  contextMap: 'Map',
  matchLabel: 'Match',
  playerLabel: 'Player',
  mapLabel: 'Map',
  mapPlaceholder: 'Search maps...',
  mapAriaLabel: 'Search maps',
  mapSelectPlaceholder: 'Select a map',
  mapFilterPlaceholder: 'Filter maps...',
  mapFilterLabel: 'Filter maps',
  mapListLabel: 'Maps',
  mapEmpty: 'No maps in your library yet.',
  mapNoMatch: 'No map matches “{q}.”',
  noPreviewYet: 'The preview appears once the source checks out.',
  // The names of the compiled built-in components in the list, keyed by
  // builtin id (every id in the registry, builtins/panels.js, has one:
  // componentbuiltins.test.js pins it).
};
