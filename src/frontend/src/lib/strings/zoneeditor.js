// strings/zoneeditor.js — the Zone sets view (views/ZoneSetEditor.svelte): the
// map's sets and their origin filter, the set's zones on the radar, the outline
// and height editors, and the save and use-as actions. {name} = a set or zone
// name, {err} = a server refusal (passed through unchanged).
// Audit: node --test src/lib/strings-audit.test.js   (from frontend/)

export const zoneEditor = {
  heading: 'Zone sets',
  headNote: 'The areas and heights a map is drawn with. Each map uses one set.',
  mapLabel: 'Map',
  searchAria: 'Search zone sets',
  searchPlaceholder: 'Search sets or maps',
  noMaps: 'No official maps in your library yet.',
  originGroup: 'Origin',
  // The Origin FILTER reads title case — a checkbox choice, not a chip (the
  // builders' filter says the same words: Origin / Built-in / Custom / Plugin).
  originExtracted: 'Extracted',
  originCustom: 'Custom',
  originPlugin: 'Plugin',
  setsHeading: 'Zone sets',
  noSets: 'No zone sets for this map yet.',
  noSetsFiltered: 'No zone sets match this filter.',
  chipInUse: 'in use',
  chipInUseTitle: 'The map uses this set',
  chipReadOnly: 'read-only',
  // The origin CHIPS stay lowercase (the chip rule; the filter's title-case
  // twins are originExtracted / originCustom / originPlugin above).
  chipExtracted: 'extracted',
  chipCustom: 'custom',
  chipPlugin: 'plugin',
  chipEdited: 'edited',
  chipEditedTitle: 'Your edit replaces the zones the game ships for this set',
  newSet: 'New',
  editHeading: 'Edit zone set',
  newHeading: 'New zone set',
  useSet: 'Use',
  useTitle: 'Make this the zone set the map uses',
  delete: 'Delete',
  deleteAria: 'Delete {name}',
  restoreDefault: 'Restore default',
  restoreTitle: 'Drop your edits and show the zones the game ships',
  restoreEditConfirmTitle: 'Restore the shipped zones?',
  restoreEditConfirmMessage: 'Drop your edits to "{name}" and show the zones the game ships?',
  restoreEditConfirmLabel: 'Restore',
  nameFieldLabel: 'Set name',
  nameFieldPlaceholder: 'Name the set',
  deleteConfirmTitle: 'Delete zone set?',
  deleteConfirmMessage: 'Delete "{name}"? A map that used it goes back to its extracted set.',
  deleteConfirmLabel: 'Delete',
  // Replacing the open document with another stored set while it holds unsaved
  // work asks first: the confirm drops the work and goes, Cancel/Escape/backdrop
  // keeps everything as it is. New is exempt (its label means "start over"), and
  // so is leaving the Zones sub-tab (the other sub-tab hides, never destroys).
  switchConfirmTitle: 'Discard unsaved changes?',
  switchConfirmMessage: 'Your unsaved changes to this zone set will be lost.',
  switchConfirmLabel: 'Discard',
  copySet: 'Copy',
  copyAria: 'Copy {name}',
  copyTitle: 'Save a copy of this zone set as your own',
  readOnlyNote: 'This plugin set is read-only. Copy it to edit.',
  // Radar and drawing.
  noRadar: 'No radar for this map. Zones are drawn on a plain grid.',
  layerLabel: 'Layer',
  pickSet: 'Choose or make a zone set to edit it.',
  drawHint: 'Click to add corners. Right-click closes it; Escape cancels.',
  drawNeedPoints: 'Place at least 3 corners to close the outline.',
  zonesHeading: 'Zones',
  noZones: 'This set has no zones yet.',
  noZonesOnLayer: 'No zones on this layer.',
  cornerCount: '{n} corners',
  addZone: 'Add zone',
  deleteZone: 'Delete zone',
  deleteCorner: 'Delete corner',
  fieldLabel: 'Label',
  labelPlaceholder: 'Type the radar text',
  // Heights.
  heightNote: 'Empty = no limit. Jump step 56 units, crouch jump 65.',
  boundAria: 'The {name} height (z)',
  bottomLabel: 'Bottom',
  topLabel: 'Top',
  boundPlaceholder: 'Type a height',
  zoneButton: 'Zone',
  cornerButton: 'Corner',
  // Problems and errors.
  problemTooFewPoints: 'A zone needs at least 3 corners.',
  problemNoArea: 'The corners make no area. Move them apart.',
  problemTopBelowBottom: 'The top is below the bottom.',
  problemNoName: 'Give the set a name.',
  problemLabelRequired: 'Give the zone a label.',
  saved: 'Saved.',
  saveError: 'Could not save: {err}',
  actionError: 'That did not work: {err}',
  loadError: 'Could not load the zone sets: {err}',
  saveButton: 'Save',
};
