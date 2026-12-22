package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Every admission (admit.go) is acknowledged, not
// completed: a user edit returns as soon as its journal record has
// fsynced, with the op still queued on the writer, and the commit
// follows behind it — settled by the next fence on the table, which is
// also what gives every later read its read-your-writes.
//
// This is the proof that the wait is gone (write-back plan §7): while
// admit waited on the op's ticket, Pending could never be 1 when the
// call returned. Each case below writes through one of the tenants that
// reads NOTHING back itself, so nothing but the writer could have
// settled the op before the assertion.
func TestUserEditReturnsBeforeItsCommit(t *testing.T) {
	ManualWriteback(t)

	// seedHistoryLine records one console run and settles it with a
	// fenced read, so the store starts each case with an empty queue.
	seedHistoryLine := func(s *Store) error {
		if err := s.AppendQueryHistory(models.QueryHistoryRow{SQL: "SELECT 1", OK: true}); err != nil {
			return err
		}
		_, err := s.ListQueryHistory(1)
		return err
	}
	// firstHistoryLine is the id of the newest recorded run (the seed's
	// own read settles nothing new: it is a fenced read, so the queue is
	// still empty when the case's write runs).
	firstHistoryLine := func(s *Store) (int64, error) {
		rows, err := s.ListQueryHistory(1)
		if err != nil {
			return 0, err
		}
		if len(rows) != 1 {
			return 0, fmt.Errorf("history holds %d rows, want the seeded one", len(rows))
		}
		return rows[0].ID, nil
	}

	cases := []struct {
		name  string
		seed  func(*Store) error
		write func(*Store) error
		read  func(*Store) error
	}{
		{
			name: "append a history line",
			write: func(s *Store) error {
				return s.AppendQueryHistory(models.QueryHistoryRow{SQL: "SELECT 2", OK: false})
			},
			read: func(s *Store) error { _, err := s.ListQueryHistory(0); return err },
		},
		{
			name:  "clear the history",
			seed:  seedHistoryLine,
			write: func(s *Store) error { return s.ClearHistory() },
			read:  func(s *Store) error { _, err := s.ListQueryHistory(0); return err },
		},
		{
			name: "delete a history line",
			seed: seedHistoryLine,
			write: func(s *Store) error {
				id, err := firstHistoryLine(s)
				if err != nil {
					return err
				}
				return s.DeleteQueryHistory(id)
			},
			read: func(s *Store) error { _, err := s.ListQueryHistory(0); return err },
		},
		{
			name: "replace a surface's layout",
			write: func(s *Store) error {
				return s.SetPlacements("match-view", []PlacementRow{
					{Component: "builtin-panel", Props: "{}"},
				})
			},
			read: func(s *Store) error {
				_, err := s.ListPlacements("match-view", func(string) bool { return true })
				return err
			},
		},
		{
			name: "reset a surface's layout",
			seed: func(s *Store) error {
				if err := s.SetPlacements("profile-view", []PlacementRow{
					{Component: "builtin-panel", Props: "{}"},
				}); err != nil {
					return err
				}
				_, err := s.ListPlacements("profile-view", func(string) bool { return true })
				return err
			},
			write: func(s *Store) error { return s.ResetPlacements("profile-view") },
			read: func(s *Store) error {
				_, err := s.ListPlacements("profile-view", func(string) bool { return true })
				return err
			},
		},
		{
			name: "delete a component",
			seed: func(s *Store) error {
				if _, err := s.SaveComponent("", "to-delete", "<p>x</p>", ComponentRefs{}); err != nil {
					return err
				}
				_, err := s.GetComponent("to-delete")
				return err
			},
			write: func(s *Store) error { return s.DeleteComponent("to-delete") },
			read:  func(s *Store) error { _, err := s.ListComponents(); return err },
		},
		{
			name: "restore a builtin override",
			seed: func(s *Store) error {
				if _, err := s.SaveBuiltinOverride("builtin-panel", "<p>edited</p>"); err != nil {
					return err
				}
				_, err := s.GetBuiltinOverride("builtin-panel")
				return err
			},
			write: func(s *Store) error { return s.DeleteBuiltinOverride("builtin-panel") },
			read:  func(s *Store) error { _, err := s.ListBuiltinOverrides(); return err },
		},
		{
			name: "delete a saved query",
			seed: func(s *Store) error {
				_, err := s.SaveQuery("to-delete", "SELECT 1", "")
				return err
			},
			write: func(s *Store) error {
				page, err := s.ListSavedQueriesPage("", "", 0)
				if err != nil || len(page.Rows) != 1 {
					return fmt.Errorf("saved queries = %v (%v), want the seeded one", page, err)
				}
				return s.DeleteQuery(page.Rows[0].ID)
			},
			read: func(s *Store) error { _, err := s.ListSavedQueriesPage("", "", 0); return err },
		},
		{
			name: "delete a report template",
			seed: func(s *Store) error {
				_, err := s.CreateReportTemplate(ReportTemplateRow{
					ID: "to-delete", Title: "Seed", Scope: "match", Body: "{}",
				})
				return err
			},
			write: func(s *Store) error { return s.DeleteReportTemplate("to-delete") },
			read:  func(s *Store) error { _, err := s.ListReportTemplates(); return err },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openMem(t)
			if tc.seed != nil {
				if err := tc.seed(s); err != nil {
					t.Fatalf("seed: %v", err)
				}
				if n := s.w.Stats().Pending; n != 0 {
					t.Fatalf("pending = %d after the seed, want 0 (a seed must settle before the case runs)", n)
				}
			}
			if err := tc.write(s); err != nil {
				t.Fatalf("write: %v", err)
			}
			if n := s.w.Stats().Pending; n != 1 {
				t.Fatalf("pending = %d after the write returned, want 1: the call waited for its commit", n)
			}
			// The reader's fence settles the op — read-your-writes.
			if err := tc.read(s); err != nil {
				t.Fatalf("read after the write: %v", err)
			}
			if n := s.w.Stats().Pending; n != 0 {
				t.Fatalf("pending = %d after the fenced read, want 0", n)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// The same proof for the metric, zone-set and plugin tenants (plan 7 Phase
// 7(e)). Manual mode is the mechanism here too — nothing applies until a
// fence asks — so each case shows its write still queued when the call
// returns (the pending count moved, and the raw handle still shows the old
// state), then uses a fenced reader that both drives the commit and sees
// the result. A case that came back with the op already applied would mean
// the wait is still there.
// ---------------------------------------------------------------------------

// The admissions (plan 7 Phase 7(e)): a converted Durable write
// returns after its journal record is fsynced, NOT after its commit.
// Manual mode is the proof — nothing applies until a fence asks — so
// each case below shows its write still queued when the call returns
// (the pending count moved, and the raw handle still shows the old
// state), then a fenced reader that both drives the commit and sees the
// result. A case that came back with the op already applied would mean
// the wait is still there.

// ---------------------------------------------------------------------------
// The import-fact tenants (plan 7 Phase 7, tenant 11): CreateMatchRow,
// SaveExtracted, SetPositionMeta, MarkExtractionPending and
// ApplyExtraction read NOTHING back themselves — every answer they give
// comes from the admission (the id the allocator handed out, the gates,
// rulesChanged computed inside build) — so the same manual-mode proof as
// the metric, zone-set and plugin tenants applies: the write is still
// queued when the call returns, the raw handle still shows the old
// state, and the fenced reader that follows both drives the commit and
// sees the result. A case that came back with the op already applied
// would mean the wait is still there.
// ---------------------------------------------------------------------------

func TestImportWritesReturnBeforeTheCommit(t *testing.T) {
	ManualWriteback(t)

	// seedMatch creates the match row a save writes to and settles it,
	// so each case's baseline is an empty queue.
	seedMatch := func(t *testing.T, s *Store, sha string) int64 {
		t.Helper()
		id, err := s.CreateMatchRow("/d/"+sha+".dem", sha, 1)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		if err := s.queryRow(`SELECT id FROM matches WHERE id = ?`, id).Scan(new(int64)); err != nil {
			t.Fatalf("seed read-back: %v", err)
		}
		return id
	}

	t.Run("create match row", func(t *testing.T) {
		s := openMem(t)
		before := pendingAfter(t, s)
		id, err := s.CreateMatchRow("/d/ack-new.dem", "sha-ack-new", 1)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after CreateMatchRow, want %d (the op is still queued)", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM matches WHERE sha256 = ?`, "sha-ack-new"); n != 0 {
			t.Fatalf("raw match rows = %d, want 0 (the commit has not run)", n)
		}
		// The id came from the allocator, so it is correct without a
		// read-back; this fenced read is what drives the commit.
		var got int64
		if err := s.queryRow(`SELECT id FROM matches WHERE id = ?`, id).Scan(&got); err != nil || got != id {
			t.Fatalf("row after the fenced read = %d (%v), want %d", got, err, id)
		}
		if n := pendingAfter(t, s); n != before {
			t.Fatalf("pending = %d after the fenced read, want %d (the fence settled it)", n, before)
		}
	})

	t.Run("set position meta", func(t *testing.T) {
		s := openMem(t)
		id := seedMatch(t, s, "sha-ack-meta")
		before := pendingAfter(t, s)
		if err := s.SetPositionMeta(id, 64, 128, "quantized"); err != nil {
			t.Fatalf("SetPositionMeta: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after SetPositionMeta, want %d", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM matches WHERE id = ? AND sample_rate = 64`, id); n != 0 {
			t.Fatalf("raw rows with the meta = %d, want 0 (the commit has not run)", n)
		}
		var enc string
		if err := s.queryRow(`SELECT position_encoding FROM matches WHERE id = ?`, id).Scan(&enc); err != nil || enc != "quantized" {
			t.Fatalf("encoding after the fenced read = %q (%v), want quantized", enc, err)
		}
		if n := pendingAfter(t, s); n != before {
			t.Fatalf("pending = %d after the fenced read, want %d", n, before)
		}
	})

	t.Run("save extracted", func(t *testing.T) {
		s := openMem(t)
		id := seedMatch(t, s, "sha-ack-extract")
		before := pendingAfter(t, s)
		em := &models.ExtractedMatch{Events: []models.Event{
			{Tick: 10, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200"},
		}}
		if err := s.SaveExtracted(id, em); err != nil {
			t.Fatalf("SaveExtracted: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after SaveExtracted, want %d", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM events WHERE match_id = ?`, id); n != 0 {
			t.Fatalf("raw event rows = %d, want 0 (the commit has not run)", n)
		}
		var n int
		if err := s.queryRow(`SELECT COUNT(*) FROM events WHERE match_id = ?`, id).Scan(&n); err != nil || n != 1 {
			t.Fatalf("event rows after the fenced read = %d (%v), want 1", n, err)
		}
		if got := pendingAfter(t, s); got != before {
			t.Fatalf("pending = %d after the fenced read, want %d", got, before)
		}
	})

	t.Run("mark extraction pending", func(t *testing.T) {
		s := openMem(t)
		before := pendingAfter(t, s)
		if err := s.MarkExtractionPending("promoted, not applied"); err != nil {
			t.Fatalf("MarkExtractionPending: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after MarkExtractionPending, want %d", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM extraction_pending`); n != 0 {
			t.Fatalf("raw marker rows = %d, want 0 (the commit has not run)", n)
		}
		var reason string
		if err := s.queryRow(`SELECT reason FROM extraction_pending`).Scan(&reason); err != nil || reason != "promoted, not applied" {
			t.Fatalf("marker after the fenced read = %q (%v)", reason, err)
		}
		if got := pendingAfter(t, s); got != before {
			t.Fatalf("pending = %d after the fenced read, want %d", got, before)
		}
	})

	t.Run("apply extraction", func(t *testing.T) {
		s := openMem(t)
		before := pendingAfter(t, s)
		moved, err := s.ApplyExtraction(ExtractionWrite{
			WeaponsSet: true,
			Weapons:    []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215}},
		})
		if err != nil {
			t.Fatalf("ApplyExtraction: %v", err)
		}
		if moved {
			t.Error("a first weapon write reported rulesChanged")
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after ApplyExtraction, want %d (the op is still queued)", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM weapons`); n != 0 {
			t.Fatalf("raw weapon rows = %d, want 0 (the commit has not run)", n)
		}
		var n int
		if err := s.queryRow(`SELECT COUNT(*) FROM weapons`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("weapon rows after the fenced read = %d (%v), want 1", n, err)
		}
		if got := pendingAfter(t, s); got != before {
			t.Fatalf("pending = %d after the fenced read, want %d", got, before)
		}
	})
}

// pendingAfter is the store's queue length (0 outside Manual mode's
// pending window).
func pendingAfter(t *testing.T, s *Store) int64 {
	t.Helper()
	return s.w.Stats().Pending
}

// rawCount runs one read on the WRITE handle with no fence: in Manual
// mode it sees the database exactly as the last commit left it, so a
// write still queued is invisible there.
func rawCount(t *testing.T, s *Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("raw read %q: %v", query, err)
	}
	return n
}

// seedMetric returns a saved metric id; the save reads its row back
// through the fence, so the queue is empty again when it returns.
func seedMetric(t *testing.T, s *Store, name string) int64 {
	t.Helper()
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: name, Origin: "user",
		Expr: `SELECT '' AS subject_key, '' AS dim, 0 AS value FROM events WHERE match_id = :match_id`,
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	return m.ID
}

func TestUserEditWritesReturnBeforeTheCommit(t *testing.T) {
	ManualWriteback(t)

	t.Run("metric delete", func(t *testing.T) {
		s := openMem(t)
		id := seedMetric(t, s, "ack_delete_me")
		before := pendingAfter(t, s)
		if err := s.DeleteMetric(id); err != nil {
			t.Fatalf("DeleteMetric: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after DeleteMetric, want %d (the op is still queued)", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM metrics WHERE id = ?`, id); n != 1 {
			t.Fatalf("raw row count = %d, want 1 (the commit has not run)", n)
		}
		all, err := s.ListMetrics() // fences on metrics: the reader drives the commit
		if err != nil {
			t.Fatalf("ListMetrics: %v", err)
		}
		for _, m := range all {
			if m.ID == id {
				t.Fatal("the deleted metric is still listed after the fenced read")
			}
		}
		if got := pendingAfter(t, s); got != before {
			t.Fatalf("pending = %d after the fenced read, want %d (the fence settled it)", got, before)
		}
	})

	t.Run("metric hold", func(t *testing.T) {
		s := openMem(t)
		id := seedMetric(t, s, "ack_hold_me")
		before := pendingAfter(t, s)
		if err := s.HoldMetric(id); err != nil {
			t.Fatalf("HoldMetric: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after HoldMetric, want %d", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM metrics WHERE id = ? AND held = 1`, id); n != 0 {
			t.Fatalf("raw held rows = %d, want 0 (the commit has not run)", n)
		}
		held, err := s.HeldMetricIDs() // fences on metrics
		if err != nil {
			t.Fatalf("HeldMetricIDs: %v", err)
		}
		if !held[id] {
			t.Fatal("the held metric is not held after the fenced read")
		}
		// The release answers from its own admission, so its flag is
		// correct even though the commit is still queued.
		before = pendingAfter(t, s)
		was, err := s.ReleaseMetricHold(id)
		if err != nil {
			t.Fatalf("ReleaseMetricHold: %v", err)
		}
		if !was {
			t.Fatal("ReleaseMetricHold reported not-held for a held metric")
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after ReleaseMetricHold, want %d", got, before+1)
		}
		if _, err := s.HeldMetricIDs(); err != nil { // fences: settles the release
			t.Fatalf("HeldMetricIDs: %v", err)
		}
		if held, err := s.HeldMetricIDs(); err != nil || held[id] {
			t.Fatalf("held after the fenced release = %v, %v", held, err)
		}
	})

	t.Run("zone set delete", func(t *testing.T) {
		s := openMem(t)
		set, err := s.SaveUserZoneSet(models.ZoneSet{Name: "ack_zone", Map: "de_mirage"})
		if err != nil {
			t.Fatalf("SaveUserZoneSet: %v", err)
		}
		before := pendingAfter(t, s)
		if err := s.DeleteZoneSet(set.ID); err != nil {
			t.Fatalf("DeleteZoneSet: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after DeleteZoneSet, want %d", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM zone_sets WHERE id = ?`, set.ID); n != 1 {
			t.Fatalf("raw zone set rows = %d, want 1 (the commit has not run)", n)
		}
		if _, err := s.GetZoneSet(set.ID); !errors.Is(err, ErrZoneSetNotFound) {
			t.Fatalf("GetZoneSet after delete: err = %v, want ErrZoneSetNotFound", err)
		}
		if got := pendingAfter(t, s); got != before {
			t.Fatalf("pending = %d after the fenced read, want %d", got, before)
		}
	})

	t.Run("plugin component delete", func(t *testing.T) {
		s := openMem(t)
		if err := s.ReplacePluginComponents("ack-plug", []PluginComponentDef{{Name: "ack_comp", Source: "<p/>"}}); err != nil {
			t.Fatalf("ReplacePluginComponents: %v", err)
		}
		// Settle the replace (its own admission has no read-back, so it
		// is still queued): the next admission's fence would drive it
		// anyway, and the baseline has to be the empty queue for the
		// +1 below to mean "the delete is queued".
		if err := s.CheckPluginComponentNames("ack-plug", []PluginComponentDef{{Name: "ack_comp", Source: "<p/>"}}); err != nil {
			t.Fatalf("settle read: %v", err)
		}
		before := pendingAfter(t, s)
		if err := s.DeletePluginComponents("ack-plug"); err != nil {
			t.Fatalf("DeletePluginComponents: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after DeletePluginComponents, want %d", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM components WHERE plugin_id = 'ack-plug'`); n != 1 {
			t.Fatalf("raw component rows = %d, want 1 (the commit has not run)", n)
		}
		// The name gate reads components through the fence: it drives
		// the commit and then finds the name free again.
		if err := s.CheckPluginComponentNames("ack-other", []PluginComponentDef{{Name: "ack_comp", Source: "<p/>"}}); err != nil {
			t.Fatalf("CheckPluginComponentNames after the fenced delete: %v", err)
		}
		if got := pendingAfter(t, s); got != before {
			t.Fatalf("pending = %d after the fenced read, want %d", got, before)
		}
	})
}

// ---------------------------------------------------------------------------
// The same proof for the job and match LIFECYCLE transitions (plan 7 Phase
// 7, tenant 12): CreateJob, UpdateJob, SetJobMatch, CancelJob,
// SetMatchStatus and DeleteMatchData end at the acknowledgement too. Manual
// mode is the mechanism again — nothing applies until a fence asks — so
// each case shows its transition still queued when the call returns (the
// raw handle still shows the state before it), then a fenced reader that
// both drives the commit and sees the result. A case that came back with
// the op already applied would mean the wait is still there.
// ---------------------------------------------------------------------------

func TestLifecycleTransitionReturnsBeforeItsCommit(t *testing.T) {
	ManualWriteback(t)

	// settleJobs fences on jobs (the reader drives the commit) and checks
	// the one job the store holds through check.
	settleJobs := func(t *testing.T, s *Store, check func(models.Job)) {
		t.Helper()
		jobs, err := s.ListJobs()
		if err != nil {
			t.Fatalf("ListJobs: %v", err)
		}
		if len(jobs) != 1 {
			t.Fatalf("ListJobs len = %d, want 1", len(jobs))
		}
		check(jobs[0])
		if n := pendingAfter(t, s); n != 0 {
			t.Fatalf("pending = %d after the fenced read, want 0", n)
		}
	}

	cases := []struct {
		name string
		// seed leaves the queue empty (it settles with a fenced read).
		seed func(*testing.T, *Store)
		// write is the transition under test.
		write func(*testing.T, *Store)
		// pending is how many ops the write leaves queued.
		pending int64
		// raw checks the raw write handle BEFORE any fence: the
		// transition has not run yet.
		raw func(*testing.T, *Store)
		// settle fences on the transition's table and checks the result.
		settle func(*testing.T, *Store)
	}{
		{
			name: "create a job",
			write: func(t *testing.T, s *Store) {
				if _, err := s.CreateJob("import", "/p/ack-create.dem"); err != nil {
					t.Fatalf("CreateJob: %v", err)
				}
			},
			pending: 1,
			raw: func(t *testing.T, s *Store) {
				if n := rawCount(t, s, `SELECT COUNT(*) FROM jobs`); n != 0 {
					t.Fatalf("raw job rows = %d, want 0 (the insert has not run)", n)
				}
			},
			settle: func(t *testing.T, s *Store) {
				settleJobs(t, s, func(j models.Job) {
					if j.Status != models.JobQueued || j.Path != "/p/ack-create.dem" {
						t.Errorf("job = %q/%q, want queued /p/ack-create.dem", j.Status, j.Path)
					}
				})
			},
		},
		{
			name: "update a job",
			seed: func(t *testing.T, s *Store) {
				if _, err := s.CreateJob("import", "/p/ack-update.dem"); err != nil {
					t.Fatalf("seed CreateJob: %v", err)
				}
				if _, err := s.ListJobs(); err != nil {
					t.Fatalf("seed settle: %v", err)
				}
			},
			write: func(t *testing.T, s *Store) {
				id := onlyJobID(t, s)
				if err := s.UpdateJob(id, models.JobRunning, models.StageParse, 0.5, ""); err != nil {
					t.Fatalf("UpdateJob: %v", err)
				}
			},
			pending: 1,
			raw: func(t *testing.T, s *Store) {
				if st := rawCount(t, s, `SELECT COUNT(*) FROM jobs WHERE status = ?`, models.JobQueued); st != 1 {
					t.Fatalf("raw queued jobs = %d, want 1 (the transition has not run)", st)
				}
			},
			settle: func(t *testing.T, s *Store) {
				settleJobs(t, s, func(j models.Job) {
					if j.Status != models.JobRunning || j.Stage != models.StageParse || j.Progress != 0.5 {
						t.Errorf("job = %q/%q/%v, want running/parse/0.5", j.Status, j.Stage, j.Progress)
					}
					if j.StartedAt == nil {
						t.Error("running job has no started_at")
					}
				})
			},
		},
		{
			name: "link a job to a match",
			seed: func(t *testing.T, s *Store) {
				if _, err := s.CreateJob("reprocess", "/p/ack-link.dem"); err != nil {
					t.Fatalf("seed CreateJob: %v", err)
				}
				if _, err := s.ListJobs(); err != nil {
					t.Fatalf("seed settle: %v", err)
				}
			},
			write: func(t *testing.T, s *Store) {
				if err := s.SetJobMatch(onlyJobID(t, s), 7); err != nil {
					t.Fatalf("SetJobMatch: %v", err)
				}
			},
			pending: 1,
			raw: func(t *testing.T, s *Store) {
				if n := rawCount(t, s, `SELECT COUNT(*) FROM jobs WHERE match_id = 7`); n != 0 {
					t.Fatalf("raw linked jobs = %d, want 0 (the link has not run)", n)
				}
			},
			settle: func(t *testing.T, s *Store) {
				settleJobs(t, s, func(j models.Job) {
					if j.MatchID != 7 {
						t.Errorf("match_id = %d, want 7", j.MatchID)
					}
				})
			},
		},
		{
			name: "cancel a job",
			seed: func(t *testing.T, s *Store) {
				if _, err := s.CreateJob("import", "/p/ack-cancel.dem"); err != nil {
					t.Fatalf("seed CreateJob: %v", err)
				}
				if _, err := s.ListJobs(); err != nil {
					t.Fatalf("seed settle: %v", err)
				}
			},
			write: func(t *testing.T, s *Store) {
				if err := s.CancelJob(onlyJobID(t, s)); err != nil {
					t.Fatalf("CancelJob: %v", err)
				}
			},
			pending: 1,
			raw: func(t *testing.T, s *Store) {
				if n := rawCount(t, s, `SELECT COUNT(*) FROM jobs WHERE status = ?`, models.JobCancelled); n != 0 {
					t.Fatalf("raw cancelled jobs = %d, want 0 (the cancel has not run)", n)
				}
			},
			settle: func(t *testing.T, s *Store) {
				settleJobs(t, s, func(j models.Job) {
					if j.Status != models.JobCancelled || j.FinishedAt == nil {
						t.Errorf("job = %q (finished %v), want cancelled with finished_at", j.Status, j.FinishedAt)
					}
				})
			},
		},
		{
			name: "flip a match's status",
			seed: func(t *testing.T, s *Store) {
				id, err := s.CreateMatchRow("/d/ack-status.dem", "sha-ack-status", 1)
				if err != nil {
					t.Fatalf("seed CreateMatchRow: %v", err)
				}
				if _, err := s.GetMatch(id); err != nil {
					t.Fatalf("seed settle: %v", err)
				}
			},
			write: func(t *testing.T, s *Store) {
				if err := s.SetMatchStatus(onlyMatchID(t, s), models.StatusParsing, ""); err != nil {
					t.Fatalf("SetMatchStatus: %v", err)
				}
			},
			// The seeded match has no roster, so the flip enqueues no
			// career refresh: one op, the flip itself.
			pending: 1,
			raw: func(t *testing.T, s *Store) {
				if n := rawCount(t, s, `SELECT COUNT(*) FROM matches WHERE status = ?`, models.StatusParsing); n != 0 {
					t.Fatalf("raw parsing matches = %d, want 0 (the flip has not run)", n)
				}
			},
			settle: func(t *testing.T, s *Store) {
				m, err := s.GetMatch(onlyMatchID(t, s))
				if err != nil {
					t.Fatalf("GetMatch: %v", err)
				}
				if m.Status != models.StatusParsing {
					t.Errorf("status = %q, want parsing", m.Status)
				}
				if n := pendingAfter(t, s); n != 0 {
					t.Fatalf("pending = %d after the fenced read, want 0", n)
				}
			},
		},
		{
			name: "delete a match",
			seed: func(t *testing.T, s *Store) {
				saveTestMatch(t, s, "/d/ack-delete.dem", "sha-ack-delete", time.Now())
				if _, err := s.ListMatches("", "", false); err != nil {
					t.Fatalf("seed settle: %v", err)
				}
			},
			write: func(t *testing.T, s *Store) {
				if err := s.DeleteMatchData(onlyMatchID(t, s)); err != nil {
					t.Fatalf("DeleteMatchData: %v", err)
				}
			},
			// The delete is the one queued op: its career-rollup refresh is
			// owed, not enqueued (the dirty set, analytics.go flushCareer),
			// so the call returns with just the delete pending.
			pending: 1,
			raw: func(t *testing.T, s *Store) {
				if n := rawCount(t, s, `SELECT COUNT(*) FROM matches`); n != 1 {
					t.Fatalf("raw match rows = %d, want 1 (the delete has not run)", n)
				}
			},
			settle: func(t *testing.T, s *Store) {
				if sums, err := s.ListMatches("", "", false); err != nil || len(sums) != 0 {
					t.Fatalf("ListMatches = %v (%v), want none", sums, err)
				}
				// The delete's fence settled the delete; the refresh it
				// left owed writes player_career, and this read flushes it.
				if err := s.Fence(context.Background(), "player_career"); err != nil {
					t.Fatalf("fence on the career rollup: %v", err)
				}
				if n := pendingAfter(t, s); n != 0 {
					t.Fatalf("pending = %d after the career fence, want 0", n)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openMem(t)
			if tc.seed != nil {
				tc.seed(t, s)
				if n := pendingAfter(t, s); n != 0 {
					t.Fatalf("pending = %d after the seed, want 0 (a seed must settle before the case runs)", n)
				}
			}
			tc.write(t, s)
			if n := pendingAfter(t, s); n != tc.pending {
				t.Fatalf("pending = %d after the write returned, want %d: the call waited for its commit", n, tc.pending)
			}
			tc.raw(t, s)
			tc.settle(t, s)
		})
	}
}

// onlyJobID is the id of the store's one job (the cases here hold a
// single seeded job).
func onlyJobID(t *testing.T, s *Store) int64 {
	t.Helper()
	jobs, err := s.ListJobs()
	if err != nil || len(jobs) != 1 {
		t.Fatalf("ListJobs = %v (%v), want one job", jobs, err)
	}
	return jobs[0].ID
}
