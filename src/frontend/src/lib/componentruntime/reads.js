// The real services behind the component read API (readapi.js
// ReadServices): the existing frontend metric read path (cached stored
// values + the uncached compute state) and the component query read.
// Kept apart from readapi.js so the API stays testable without the
// generated service layer; the DOM harness replaces this file.

import {
  listMetrics,
  getMetricValuesForMatch,
  getMetricValuesForRound,
  getMetricValuesForPlayer,
  getMetricValuesForMap,
  getMetricStates,
  getMetricSeries,
  componentQuery,
  evictDemoCopy,
  getMatch,
  getMatches,
  getScoreboard,
  getRounds,
  getClutches,
  getKillTags,
  getHeatmap,
  getHeatmapKD,
  getUserHeatmap,
  getUserZoneValues,
  cancelUserKindRuns,
  getCareerHeatmap,
  getMapHeatmap,
  getZoneValues,
  getCareerZoneValues,
  getMapZoneValues,
  getPlayerRefs,
  getProfile,
  getProfileClutches,
  getCareerTrend,
  listPlayers,
  listMapNames,
  listReportTemplates,
  renderReport,
  onMetricDone,
} from '../services.js';
import { downloadCanvasPNG, downloadText } from '../download.js';

// The services the owned read API (readapi.js) draws on. Every stored data read a component
// can make is one of these, and only readapi.js hands them out: a component never imports one.
export const serviceReads = Object.freeze({
  listMetrics,
  getMetricValuesForMatch,
  getMetricValuesForRound,
  getMetricValuesForPlayer,
  getMetricValuesForMap,
  getMetricStates,
  getMetricSeries,
  componentQuery,
  onMetricDone,
  getMatch,
  getMatches,
  getScoreboard,
  getRounds,
  getClutches,
  getKillTags,
  getHeatmap,
  getHeatmapKD,
  getUserHeatmap,
  getUserZoneValues,
  getCareerHeatmap,
  getMapHeatmap,
  getZoneValues,
  getCareerZoneValues,
  getMapZoneValues,
  getPlayerRefs,
  getProfile,
  getProfileClutches,
  getCareerTrend,
  listPlayers,
  listMapNames,
  listReportTemplates,
  renderReport,
});

// The component write surface (ReadApi.freeDemoCopy). Kept out of
// serviceReads and out of the helper registry: only the frame's spectra prop
// reaches it, and no component can import it.
export const serviceWrites = Object.freeze({
  freeDemoCopy: (matchId) => evictDemoCopy(matchId),
  cancelUserKindRuns: () => cancelUserKindRuns(),
  saveText: (filename, mime, text) => downloadText(filename, mime, text),
  saveCanvasPNG: (canvas, filename) => downloadCanvasPNG(canvas, filename),
});
