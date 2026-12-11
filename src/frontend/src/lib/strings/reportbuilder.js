// strings/reportbuilder.js — Reports builder view chrome
// (views/ReportsBuilder.svelte): the template list (search, origin
// filter, rows), the editor form and the preview target/output.
// Values are plain strings with {arg} placeholders (the catalog contract,
// strings/index.js); the view composes them with S.fill at the call site.
// The template BODY is a power surface (template code, the SQL console /
// expression editor's class) and carries no chrome copy of its own.
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const reportbuilder = {
  // header
  heading: 'Reports builder',
  headNote: 'Built-in and plugin templates are read-only — save one to copy it.',
  retry: 'Retry',

  // list toolbar + the origin filter group
  templatesHeading: 'Templates',
  newLabel: 'New',
  searchAria: 'Search report templates',
  searchPlaceholder: 'Search templates…',
  originLabel: 'Origin',
  filterBuiltIn: 'Built-in',
  filterCustom: 'Custom',
  filterPlugin: 'Plugin',
  filterScopeMatch: 'Match',
  filterScopeProfile: 'Profile',
  filterScopeMap: 'Map',

  // empty states
  noTemplatesMatch: 'No templates match “{q}.”',
  noTemplatesToShow: 'No templates to show.',

  // list rows (the origin chip renders the row's own origin word — the
  // same spelling the Reports template cards show)
  deleteTemplate: 'Delete template',
  deleteAria: 'Delete {name}',
  deleteConfirmTitle: 'Delete template?',
  deleteConfirmMessage: 'Deletes "{name}". This can\'t be undone.',
  deleteConfirmLabel: 'Delete',
  // A document switch in the editor (another list row, New): the editor
  // asks before another template replaces unsaved changes.
  discardConfirmTitle: 'Discard unsaved changes?',
  discardConfirmMessage: 'Your changes to this template will be lost.',
  discardConfirmLabel: 'Discard',
  copyTemplate: 'Copy',
  copyAria: 'Copy {name}',
  copyTitle: 'Save a copy of this template as your own',

  // editor form
  editTemplate: 'Edit template',
  newTemplate: 'New template',
  // A built-in is edited in place (owner ruling 44): its text is the one
  // thing that changes; restore to default brings the shipped text back.
  builtinEditNote: 'Your edits replace this built-in. Restore to default undoes them.',
  builtinEditedNote: 'Edited. Restore to default brings back the shipped text.',
  restoreDefault: 'Restore to default',
  restoreTitle: 'Discard your edit and use the shipped text',
  restoreConfirmTitle: 'Restore to default?',
  restoreConfirmMessage: 'Restore "{name}" to default? Your changes will be lost.',
  restoreConfirmLabel: 'Restore',
  pluginImmutable:
    'Plugin templates are read-only — saving one stores a copy of this template as your own.',
  fieldTitle: 'Title',
  titlePlaceholder: 'Name this report template…',
  fieldScope: 'Scope',
  scopeMatchOption: 'match — one match',
  scopeProfileOption: 'profile — one player across all their matches',
  scopeMapOption: 'map — one map across matches',
  fieldBody: 'Template body',

  // actions row (destructive left, positive actions right)
  saving: 'Saving…',
  saved: 'Saved',
  saveTemplate: 'Save template',
  saveNoteDefault: 'Saving stores this as your own template.',

  // preview
  previewHeading: 'Preview',
  preview: 'Preview',
  running: 'Rendering…',
  targetHeading: 'Preview target',
  matchLabel: 'Match',
  playerLabel: 'Player',
  mapPlaceholder: 'Search maps...',
  mapAriaLabel: 'Search maps',
  targetNeeded: 'Pick a target to preview — nothing is chosen for you.',
  noPreviewYet: 'Nothing previewed yet — press Preview to render the draft.',
};
