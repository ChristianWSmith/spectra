package store

import (
	"database/sql"
	"encoding/json"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The journal's record kinds (plan 3.3): every Durable op this package
// can enqueue registers the decoder that rebuilds it at replay, so
// Enqueue refuses an op nothing could replay and Open refuses a record
// this build no longer knows. Registration happens in init, once per
// process, before any Open can enqueue.

// registerKind wires a payload that is a pointer (or a bare struct with
// no output slots): the decoder starts from the zero value and the JSON
// fills every exported input — exactly the enqueue-time state the record
// was encoded from. Outputs stay unexported and zero: the record never
// carries them and the apply recomputes them.
func registerKind[T any](kind string, version int, writes []string, apply func(tx *sql.Tx, payload T) error) {
	writeback.RegisterKind(kind, version, func(b []byte) (writeback.Op, error) {
		var p T
		if err := json.Unmarshal(b, &p); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable(kind, "", "", writes, p, apply), nil
	})
}

// registerSlotKind is registerKind for a payload whose constructor hands
// the apply an out-slot to fill (the metric and plugin ops): the decoder
// starts from the same value the call site builds — outputs allocated,
// inputs zero — so a replayed op carries the same out pointers the
// original did. The slots are unexported, so they never travel in the
// record; the JSON fills only the inputs.
func registerSlotKind[T any](kind string, version int, writes []string, init func() T, apply func(tx *sql.Tx, payload T) error) {
	writeback.RegisterKind(kind, version, func(b []byte) (writeback.Op, error) {
		p := init()
		if err := json.Unmarshal(b, &p); err != nil {
			return writeback.Op{}, err
		}
		return writeback.Durable(kind, "", "", writes, p, apply), nil
	})
}

func init() {
	// Lifecycle and the Open-time repairs.
	registerKind("create-match-row", 1, createMatchRowWrites, applyCreateMatchRow)
	registerKind("set-match-status", 1, setMatchStatusWrites, applySetMatchStatus)
	registerKind("create-job", 1, jobWrites, applyCreateJob)
	registerKind("set-job-match", 1, jobWrites, applySetJobMatch)
	registerKind("update-job", 1, jobWrites, applyUpdateJob)
	registerKind("cancel-job", 1, jobWrites, applyCancelJob)
	registerKind("save-extracted", 1, saveExtractedWrites, applySaveExtracted)
	registerKind("set-position-meta", 1, setPositionMetaWrites, applySetPositionMeta)
	registerKind("delete-match-data", 1, deleteMatchDataWrites, applyDeleteMatchData)
	registerKind("repair-jobs", 1, []string{"jobs"}, applyRepairJobs)
	registerKind("repair-matches", 1, setMatchStatusWrites, applyRepairMatches)

	// The extraction marker (it survives a restart because the marker is
	// written even when the extraction's own transaction rolled back).
	registerKind("mark-extraction-pending", 1, []string{"extraction_pending"}, applyMarkExtractionPending)
	registerKind("apply-extraction", 1, extractionWrites, applyExtraction)

	// User edits: components, layout, queries, reports, zone sets,
	// equipment prices and the edited-builtin overrides.
	registerKind("set-config", 1, setConfigWrites, applySetConfig)
	registerKind("save-component", 1, saveComponentWrites, applySaveComponent)
	registerKind("delete-component", 1, deleteComponentWrites, applyDeleteComponent)
	registerKind("set-placements", 1, []string{"layout_placements"}, applySetPlacements)
	registerKind("reset-placements", 1, []string{"layout_placements"}, applyResetPlacements)
	registerKind("append-query-history", 1, []string{"query_history"}, applyAppendQueryHistory)
	registerKind("delete-query-history", 1, []string{"query_history"}, applyDeleteQueryHistory)
	registerKind("clear-query-history", 1, []string{"query_history"}, applyClearHistory)
	registerKind("save-query", 1, []string{"saved_queries"}, applySaveQuery)
	registerKind("update-query", 1, []string{"saved_queries"}, applyUpdateQuery)
	registerKind("delete-query", 1, []string{"saved_queries"}, applyDeleteQuery)
	registerKind("pin-utility", 1, []string{"utility_pins"}, applyPinUtility)
	registerKind("unpin-utility", 1, []string{"utility_pins"}, applyUnpinUtility)
	registerKind("create-report-template", 1, []string{"report_templates"}, applyCreateReportTemplate)
	registerKind("update-report-template", 1, []string{"report_templates"}, applyUpdateReportTemplate)
	registerKind("delete-report-template", 1, []string{"report_templates"}, applyDeleteReportTemplate)
	registerKind("save-user-zone-set", 1, zoneSetOpWrites, applySaveUserZoneSet)
	registerKind("restore-extracted-zone-set", 1, zoneSetOpWrites, applyRestoreExtractedZoneSet)
	registerKind("delete-zone-set", 1, zoneSetOpWrites, applyDeleteZoneSet)
	registerKind("upsert-extracted-zone-set", 1, zoneSetOpWrites, applyUpsertExtractedZoneSet)
	registerKind("set-active-zone-set", 1, zoneSetOpWrites, applySetActiveZoneSet)
	registerKind("clear-active-zone-set", 1, zoneSetOpWrites, applyClearActiveZoneSet)
	registerKind("set-equipment-prices", 1, equipmentPriceWrites, applySetEquipmentPrices)
	registerKind("save-builtin-override", 1, []string{"builtin_overrides"}, applySaveBuiltinOverride)
	registerKind("delete-builtin-override", 1, []string{"builtin_overrides"}, applyDeleteBuiltinOverride)

	// Metrics and plugins: payload values that carry out-slots.
	registerSlotKind("metric.enable", 1, []string{"metrics"},
		func() metricEnableOp { return metricEnableOp{out: &metricEnableResult{}} },
		applyMetricEnable)
	registerSlotKind("metric.hold.set", 1, metricHoldWrites,
		func() metricHoldOp { return metricHoldOp{out: &metricHoldResult{}} },
		applyMetricHold)
	registerSlotKind("metric.hold.clear", 1, metricHoldWrites,
		func() metricReleaseOp { return metricReleaseOp{out: &metricReleaseResult{}} },
		applyMetricReleaseHold)
	registerSlotKind("metric.delete", 1, metricDeleteWrites,
		func() metricDeleteOp { return metricDeleteOp{out: &metricDeleteResult{}} },
		applyMetricDelete)
	registerSlotKind("metrics.ensure-table", 1, []string{"metrics"},
		func() metricsEnsureOp { return metricsEnsureOp{out: &metricsEnsureResult{}} },
		applyEnsureMetricsTable)
	registerSlotKind("plugin.upsert", 1, []string{"plugins"},
		func() pluginUpsertOp { return pluginUpsertOp{out: &pluginUpsertResult{}} },
		applyPluginUpsert)
	registerSlotKind("plugin.enable", 1, []string{"plugins"},
		func() pluginEnableOp { return pluginEnableOp{out: &pluginRowResult{}} },
		applyPluginEnable)
	registerSlotKind("plugin.delete", 1, []string{"plugins"},
		func() pluginDeleteOp { return pluginDeleteOp{out: &pluginRowResult{}} },
		applyPluginDelete)
	registerSlotKind("plugin.metrics.replace", 1, pluginMetricReplaceWrites,
		func() pluginMetricsReplaceOp { return pluginMetricsReplaceOp{out: &pluginMetricsResult{}} },
		applyReplacePluginMetrics)
	registerSlotKind("plugin.metrics.delete", 1, pluginMetricReplaceWrites,
		func() pluginMetricsDeleteOp { return pluginMetricsDeleteOp{out: &pluginMetricsResult{}} },
		applyDeletePluginMetrics)
	registerSlotKind("plugin.components.replace", 1, pluginComponentWrites,
		func() pluginComponentsOp { return pluginComponentsOp{out: &pluginComponentsResult{}} },
		applyReplacePluginComponents)
	registerSlotKind("plugin.components.delete", 1, pluginComponentWrites,
		func() pluginComponentsDeleteOp { return pluginComponentsDeleteOp{out: &pluginComponentsResult{}} },
		applyDeletePluginComponents)
	registerSlotKind("plugin.components.refs", 1, []string{"component_refs"},
		func() pluginComponentRefsOp { return pluginComponentRefsOp{out: &pluginComponentRefsResult{}} },
		applySetPluginComponentRefs)
	registerSlotKind("plugin.zonesets.replace", 1, pluginZoneSetWrites,
		func() pluginZoneSetsOp { return pluginZoneSetsOp{out: &pluginZoneSetsResult{}} },
		applyReplacePluginZoneSets)
	registerSlotKind("plugin.zonesets.delete", 1, pluginZoneSetWrites,
		func() pluginZoneSetsDeleteOp { return pluginZoneSetsDeleteOp{out: &pluginZoneSetsResult{}} },
		applyDeletePluginZoneSets)

	// metric.save's table set depends on the payload (a builtin override
	// save also writes builtin_overrides), so its decoder derives the
	// writes from the decoded record rather than a constant — and copies
	// the json:"-" inputs (run form, freshness list) back onto M, which
	// the JSON could not carry (see metricSaveOp).
	writeback.RegisterKind("metric.save", 1, func(b []byte) (writeback.Op, error) {
		var p metricSaveOp
		p.out = &metricSaveResult{}
		if err := json.Unmarshal(b, &p); err != nil {
			return writeback.Op{}, err
		}
		p.M.RunExpr = p.RunExpr
		p.M.Touched = p.Touched
		return writeback.Durable("metric.save", "", "", metricSaveWrites(p.Ov), p, applyMetricSave), nil
	})
}
