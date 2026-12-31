// Test stand-in for the generated bindings (frontend/bindings) — used by
// src/lib/services-cache.test.js, which must not depend on a live Wails
// backend (or on the yet-to-land GetMatchSummary/GetTeamNames methods).
// services.js imports EVERY service namespace by name at link time, so
// all of them must be exported here; only the methods the cache tests
// drive are implemented. Every call is recorded on `calls` (order +
// args), and `handlers[method]` can script a return/rejection.

export const calls = []; // {method, args}
export const handlers = {}; // method -> (...args) => value | Promise

function rec(method) {
  return (...args) => {
    calls.push({ method, args });
    const h = handlers[method];
    return h ? Promise.resolve(h(...args)) : Promise.resolve(null);
  };
}

export function callCount(method) {
  return calls.filter((c) => c.method === method).length;
}

export function resetCalls() {
  calls.length = 0;
}

// Only the methods the cache tests invoke need real entries; the rest of
// services.js references them lazily inside function bodies.
export const AppService = {
  GetVersion: rec('GetVersion'),
  SaveWindowSize: rec('SaveWindowSize'),
  // The update dialog's actions (updatecheck.go); GetUpdateState answers the
  // dialog's mount-time snapshot read.
  CheckForUpdateNow: rec('CheckForUpdateNow'),
  GetUpdateState: rec('GetUpdateState'),
  InstallUpdate: rec('InstallUpdate'),
  CancelUpdate: rec('CancelUpdate'),
  RestartForUpdate: rec('RestartForUpdate'),
  SkipUpdateVersion: rec('SkipUpdateVersion'),
  // The quit gate's escape hatch (SavingDialog's Quit anyway button).
  QuitAnyway: rec('QuitAnyway'),
  // The notes panel's signed-in nickname (annotator.go).
  GetAnnotatorIdentity: rec('GetAnnotatorIdentity'),
  SetAnnotatorNickname: rec('SetAnnotatorNickname'),
};
// The notes' record service (annotationservice.go): the sidebar's reads, saves and deletes.
export const AnnotationService = {
  GetMatchAnnotations: rec('GetMatchAnnotations'),
  SaveAnnotationRecord: rec('SaveAnnotationRecord'),
  DeleteAnnotationRecord: rec('DeleteAnnotationRecord'),
  DeleteAnnotationDocument: rec('DeleteAnnotationDocument'),
  DeleteOtherAnnotationDocument: rec('DeleteOtherAnnotationDocument'),
  ExportBundle: rec('ExportBundle'),
  PreviewBundleImport: rec('PreviewBundleImport'),
  CommitBundleImport: rec('CommitBundleImport'),
  CancelBundleImport: rec('CancelBundleImport'),
};
// The voice notes' service (voicenoteservice.go): the input device, the recorder's commands and
// its status. The notes panel and Settings drive it.
export const VoiceNoteService = {
  GetAudioInput: rec('GetAudioInput'),
  SetAudioInputDevice: rec('SetAudioInputDevice'),
  StartVoiceNote: rec('StartVoiceNote'),
  StopVoiceNote: rec('StopVoiceNote'),
  StartTestRecording: rec('StartTestRecording'),
  StopTestRecording: rec('StopTestRecording'),
  Status: rec('Status'),
  DiscardRecording: rec('DiscardRecording'),
};
export const MetricsService = {
  // Library-wide metric definitions (listMetrics — the read-cache tests).
  ListMetrics: rec('ListMetrics'),
  // The Builder list's keyset window (listMetricsPage) + the two metric
  // mutators whose wrappers must invalidate on success.
  ListMetricsPage: rec('ListMetricsPage'),
  SaveMetric: rec('SaveMetric'),
  DeleteMetric: rec('DeleteMetric'),
  // The builtin metric edit and restore (owner ruling 44).
  SaveBuiltinMetric: rec('SaveBuiltinMetric'),
  RestoreBuiltinMetric: rec('RestoreBuiltinMetric'),
  // The Builder form's reads (builder.dom.mjs drives them): the live
  // expression check and the row play's preview.
  ValidateExpr: rec('ValidateExpr'),
  PreviewMetric: rec('PreviewMetric'),
  // The canonical STORED-value reads + the compute-state read
  // (stored-metrics design §5 — the read-path tests drive these; the
  // value reads are cachedRead, the state read deliberately is not).
  GetMetricValuesForMatch: rec('GetMetricValuesForMatch'),
  GetMetricValuesForMatchBatch: rec('GetMetricValuesForMatchBatch'),
  GetMetricValuesForRound: rec('GetMetricValuesForRound'),
  GetMetricValuesForPlayer: rec('GetMetricValuesForPlayer'),
  // The map-grain stored read (services.getMetricValuesForMap).
  GetMetricValuesForMap: rec('GetMetricValuesForMap'),
  // The player batch (one call per drain pass for every steam id) and the state
  // batch (one call per pass for every unit): the drainer drives both.
  GetMetricValuesForPlayerBatch: rec('GetMetricValuesForPlayerBatch'),
  GetMetricStatesBatch: rec('GetMetricStatesBatch'),
  // The match-grain SERIES read (the profile history's per-match halves).
  GetMetricSeries: rec('GetMetricSeries'),
  GetMetricComputeState: rec('GetMetricComputeState'),
  // The one-definition read the scope-routed pin resolves through.
  GetMetric: rec('GetMetric'),
};
// The SQL console's service: the three mount-time reads (schema, history,
// saved-query window) plus the statement run and the saved/history
// mutators services.js wraps. Recorded like every other namespace — the
// console drivers script the methods they drive on top.
export const QueryService = {
  Run: rec('Run'),
  // The console's escape hatch: stops the run in flight (the run registry).
  CancelQuery: rec('CancelQuery'),
  // The console's explicit history write, called once after each run.
  RecordHistory: rec('RecordHistory'),
  // The user-component read (componentruntime/reads.js → componentQuery).
  ComponentQuery: rec('ComponentQuery'),
  GetSchema: rec('GetSchema'),
  ListSavedQueriesPage: rec('ListSavedQueriesPage'),
  SaveQuery: rec('SaveQuery'),
  UpdateQuery: rec('UpdateQuery'),
  DeleteQuery: rec('DeleteQuery'),
  ListHistory: rec('ListHistory'),
  DeleteHistory: rec('DeleteHistory'),
  ClearHistory: rec('ClearHistory'),
};
// PlatformService: ListPlugins is the Builder mount's fire-and-forget
// plugin-state read (a missing method would throw at mount); the two
// report reads drive test/reports.dom.mjs; the three plugin mutators are
// the invalidate-on-success wrappers services-cache pins (Go emits no
// event for a plugin op, so the wrapper itself flushes).
export const PlatformService = {
  ListPlugins: rec('ListPlugins'),
  ListReportTemplates: rec('ListReportTemplates'),
  RenderReport: rec('RenderReport'),
  // The Reports builder's mutators + the draft render (drivers script
  // these on top, like every other method here).
  SaveReportTemplate: rec('SaveReportTemplate'),
  DeleteReportTemplate: rec('DeleteReportTemplate'),
  RenderReportDraft: rec('RenderReportDraft'),
  // The builtin report edit and restore (owner ruling 44).
  SaveBuiltinReport: rec('SaveBuiltinReport'),
  RestoreBuiltinReport: rec('RestoreBuiltinReport'),
  // w18: the plugin-op wrappers the cache tests invoke (invalidate on
  // success — see services.js).
  InstallPlugin: rec('InstallPlugin'),
  SetPluginEnabled: rec('SetPluginEnabled'),
  RemovePlugin: rec('RemovePlugin'),
};
// The degraded-start health check and reset (src/degraded.go).
export const LibraryStatusService = {
  GetLibraryHealth: rec('GetLibraryHealth'),
  ResetLibrary: rec('ResetLibrary'),
};
export const LibraryService = {
  ImportDialog: rec('ImportDialog'),
  // The map names the Positioning map control lists (services.listMapNames).
  ListMapNames: rec('ListMapNames'),
  ListMatches: rec('ListMatches'),
  ListMatchesPage: rec('ListMatchesPage'),
  // The import-finish content line (importnotice.js): one read per finished match.
  GetContentNotices: rec('GetContentNotices'),
  // Library-wide counts (the behind facet rides the same store.MatchListFilter
  // as the list/page — services-cache pins the wrapper's filter
  // normalization + flush).
  CountMatches: rec('CountMatches'),
  ImportPaths: rec('ImportPaths'),
  DeleteMatch: rec('DeleteMatch'),
  // The delete confirm's note count (the match's notes and whether another copy keeps them).
  MatchNotesOnDelete: rec('MatchNotesOnDelete'),
  Reprocess: rec('Reprocess'),
  CancelJob: rec('CancelJob'),
  // Demo-copy surface (evictable copies + the copy-on-import toggle).
  EvictDemoCopy: rec('EvictDemoCopy'),
  FreeAllDemoCopies: rec('FreeAllDemoCopies'),
  GetDemoCopyOnImport: rec('GetDemoCopyOnImport'),
  SetDemoCopyOnImport: rec('SetDemoCopyOnImport'),
  GetDataInfo: rec('GetDataInfo'),
  // The buytime_ended boundary read loadWorld pulls for the kit evidence.
  GetGenericEvents: rec('GetGenericEvents'),
};
export const MatchService = {
  GetMatch: rec('GetMatch'),
  GetMatches: rec('GetMatches'),
  GetScoreboard: rec('GetScoreboard'),
  GetRounds: rec('GetRounds'),
  // The Match-header read set: getMatch/getRounds/getMatchSummary are the
  // cached reads the Library's hover / job-done warm exercises
  // (library.dom.mjs section M).
  GetMatchSummary: rec('GetMatchSummary'),
  // Event reads the replay world/feed drive (world-hydration.test.js):
  // the anchor list, the per-row detail read and its BULK twin.
  GetEvents: rec('GetEvents'),
  GetEvent: rec('GetEvent'),
  GetEventDetails: rec('GetEventDetails'),
  // The roster read model: Reports' metrics appendix labels the stored
  // metric_values rows of one match through it (design §5).
  GetPlayerRefs: rec('GetPlayerRefs'),
  // Player sounds (sound_events): the windowed read + the presence count.
  GetSoundEvents: rec('GetSoundEvents'),
  GetSoundEventPresence: rec('GetSoundEventPresence'),
};
export const AnalyticsService = {
  // The BULK twin: resolves the behind set server-side, answers
  // {submitted, skipped, total} — kicked by a rules save (Settings'
  // saveCfg, save = recompute).
  RecomputeAll: rec('RecomputeAll'),
  // In-flight background-recompute read — the Go API's mirror in the
  // Analysis rules: GetAnalysisConfig seeds the form (and its pristine snapshot),
  // SetAnalysisConfig is the mutating wrapper the flush pin drives.
  GetAnalysisConfig: rec('GetAnalysisConfig'),
  SetAnalysisConfig: rec('SetAnalysisConfig'),
  // The extracted equipment price list behind Settings' four loadout
  // threshold cards and the loadout editor's item picker.
  GetEquipmentCatalog: rec('GetEquipmentCatalog'),
  // The per-match analytics family (the read-cached wrappers).
  GetRoundClasses: rec('GetRoundClasses'),
  GetClutches: rec('GetClutches'),
  GetKillTags: rec('GetKillTags'),
};
export const ProfileService = {
  // Profile reads + the library-wide player list (cached wrappers).
  GetProfile: rec('GetProfile'),
  ListPlayers: rec('ListPlayers'),
  GetCareerTrend: rec('GetCareerTrend'),
  // The Profile clutch situation list (ClutchesPanel, services.getProfileClutches).
  GetProfileClutches: rec('GetProfileClutches'),
  // The Profile's Positioning raster (services.getCareerHeatmap).
  GetCareerHeatmap: rec('GetCareerHeatmap'),
  GetCareerHeatmapEvents: rec('GetCareerHeatmapEvents'),
};
// The Maps pillar's service: the map list (loadMapNames) and its pooled raster
// (getMapHeatmap). services.js imports it by name at link time.
export const MapService = {
  ListMaps: rec('ListMaps'),
  GetMapHeatmap: rec('GetMapHeatmap'),
  GetMapHeatmapEvents: rec('GetMapHeatmapEvents'),
};
// The zone-set service (saved zone sets per map and the map's active set). Only
// the names are needed at link time; no test drives these yet.
export const ZoneService = {
  ListZoneSets: rec('ListZoneSets'),
  GetZoneSet: rec('GetZoneSet'),
  SaveZoneSet: rec('SaveZoneSet'),
  CopyZoneSet: rec('CopyZoneSet'),
  DeleteZoneSet: rec('DeleteZoneSet'),
  RestoreZoneSet: rec('RestoreZoneSet'),
  SetActiveZoneSet: rec('SetActiveZoneSet'),
  ClearActiveZoneSet: rec('ClearActiveZoneSet'),
  GetActiveZoneSet: rec('GetActiveZoneSet'),
};
export const VoiceService = {
  // Voice index reads (the read-cache tests drive these).
  GetVoicePresence: rec('GetVoicePresence'),
  GetVoicePlayers: rec('GetVoicePlayers'),
  GetVoiceLanes: rec('GetVoiceLanes'),
  GetVoiceIndex: rec('GetVoiceIndex'),
};
export const MapPackService = {
  // The one in-app extraction (lib/assets.test.js drives it), then the
  // per-family methods the Replay/Settings wrappers still use.
  ExtractAll: rec('ExtractAll'),
  AssetRun: rec('AssetRun'),
  // The high-res renders (the CS2 data dialog) and the Appearance setting.
  ExtractedMaps: rec('ExtractedMaps'),
  RenderMaps: rec('RenderMaps'),
  HighResRadar: rec('HighResRadar'),
  SetHighResRadar: rec('SetHighResRadar'),
};
export const IconService = {
  ExtractIcons: rec('ExtractIcons'),
};
export const SoundService = {
  ExtractSounds: rec('ExtractSounds'),
};
// The Utility library's pins (lib/services.js loadUtilityPins/pinUtility/unpinUtility).
export const UtilityService = {
  ListUtilityPins: rec('ListUtilityPins'),
  PinUtility: rec('PinUtility'),
  UnpinUtility: rec('UnpinUtility'),
};
// A component's own heatmap and zones kinds (lib/services.js getUserHeatmap, getUserZoneValues, cancelUserKindRuns).
export const UserKindService = {
  GetUserHeatmap: rec('GetUserHeatmap'),
  GetUserZoneValues: rec('GetUserZoneValues'),
  GetUserHeatmapEvents: rec('GetUserHeatmapEvents'),
  GetUserZoneEvents: rec('GetUserZoneEvents'),
  UserZoneFilters: rec('UserZoneFilters'),
  CancelUserKindRuns: rec('CancelUserKindRuns'),
};
export const DialogService = { OpenBundle: rec('OpenBundle') };
// The export session control (services.js startExport/finishExport/cancelExport).
export const ExportService = {};
export const KVStoreService = { Get: rec('GetPref'), Set: rec('SetPref'), Delete: rec('Delete') };
// The Component builder's service (views/ComponentBuilder.svelte): the list,
// the save and the delete. The builder drives them through handlers.
export const ComponentService = {
  ListComponents: rec('ListComponents'),
  SaveComponent: rec('SaveComponent'),
  DeleteComponent: rec('DeleteComponent'),
  // Edited builtins (owner ruling 43) and the surfaces' placements (C5f).
  ListBuiltinOverrides: rec('ListBuiltinOverrides'),
  SaveBuiltinOverride: rec('SaveBuiltinOverride'),
  DeleteBuiltinOverride: rec('DeleteBuiltinOverride'),
  ListPlacements: rec('ListPlacements'),
  SetPlacements: rec('SetPlacements'),
  ResetPlacements: rec('ResetPlacements'),
};

