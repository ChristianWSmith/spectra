package store

import (
	"strings"
	"sync"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// admitRace runs two admissions released together by a barrier and
// returns their outcomes in order: exactly one may succeed, and the
// loser must carry the refusal the caller has always seen (plan 4.5
// item 1's two-caller race tests).
func admitRace(t *testing.T, a, b func() error) (error, error) {
	t.Helper()
	var (
		start = make(chan struct{})
		wg    sync.WaitGroup
		errs  = make([]error, 2)
	)
	for i, fn := range []func() error{a, b} {
		wg.Add(1)
		go func(i int, fn func() error) {
			defer wg.Done()
			<-start
			errs[i] = fn()
		}(i, fn)
	}
	close(start)
	wg.Wait()
	return errs[0], errs[1]
}

// TestConcurrentCreatesRefuseTheSameName pins the validations'
// critical section (plan 4.5 item 1's table): two callers released
// together create the same name — or, for the match row, the same content
// hash — and exactly ONE is admitted, the other gets the user-facing
// refusal, no second row exists, and the writer never sees an apply error
// (a Durable apply failure would halt it, so every later write in this
// test would fail too).
func TestConcurrentCreatesRefuseTheSameName(t *testing.T) {
	cases := []struct {
		name    string
		loser   string // the refusal the losing caller must carry
		create  func(s *Store, name string) error
		exists  func(s *Store, name string) (bool, error)
		prepare func(s *Store) error
	}{
		{
			name:  "metric",
			loser: `already exists`,
			create: func(s *Store, name string) error {
				_, err := s.SaveMetricWithDeps(models.MetricRow{
					Name: name, Title: name, Origin: "user",
					Expr: `SELECT '' AS subject_key, '' AS dim, 0 AS value FROM events WHERE match_id = :match_id`,
				}, nil, false)
				return err
			},
			exists: func(s *Store, name string) (bool, error) {
				var n int
				err := s.queryRow(`SELECT COUNT(*) FROM metrics WHERE name = ?`, name).Scan(&n)
				return n > 0, err
			},
		},
		{
			name:  "component",
			loser: `already exists`,
			create: func(s *Store, name string) error {
				_, err := s.SaveComponent("", name, "<p/>", ComponentRefs{})
				return err
			},
			exists: func(s *Store, name string) (bool, error) {
				var n int
				err := s.queryRow(`SELECT COUNT(*) FROM components WHERE name = ?`, name).Scan(&n)
				return n > 0, err
			},
		},
		{
			name:  "saved query",
			loser: `already exists`,
			create: func(s *Store, name string) error {
				_, err := s.SaveQuery(name, "SELECT 1", "")
				return err
			},
			exists: func(s *Store, name string) (bool, error) {
				var n int
				err := s.queryRow(`SELECT COUNT(*) FROM saved_queries WHERE name = ?`, name).Scan(&n)
				return n > 0, err
			},
		},
		{
			name:  "report template",
			loser: `already exists`,
			create: func(s *Store, name string) error {
				_, err := s.CreateReportTemplate(ReportTemplateRow{
					ID: "race-tpl", Title: name, Scope: "match", Body: "{}",
				})
				return err
			},
			exists: func(s *Store, name string) (bool, error) {
				var n int
				err := s.queryRow(`SELECT COUNT(*) FROM report_templates WHERE title = ?`, name).Scan(&n)
				return n > 0, err
			},
		},
		{
			name:  "zone set",
			loser: `already exists`,
			create: func(s *Store, name string) error {
				_, err := s.SaveUserZoneSet(models.ZoneSet{Name: name, Map: "de_mirage"})
				return err
			},
			exists: func(s *Store, name string) (bool, error) {
				var n int
				err := s.queryRow(`SELECT COUNT(*) FROM zone_sets WHERE name = ?`, name).Scan(&n)
				return n > 0, err
			},
		},
		{
			// The match row's sha is the content hash: a duplicate is the
			// import pipeline's row-create race, and its refusal is a
			// plain refusal — never a UNIQUE error out of the apply (which
			// for a Durable op would halt the writer).
			name:  "match sha",
			loser: `already in the library`,
			create: func(s *Store, sha string) error {
				_, err := s.CreateMatchRow("/race/"+sha+".dem", sha, 1)
				return err
			},
			exists: func(s *Store, sha string) (bool, error) {
				var n int
				err := s.queryRow(`SELECT COUNT(*) FROM matches WHERE sha256 = ?`, sha).Scan(&n)
				return n > 0, err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openMem(t)
			const shared = "race_shared_name"
			e1, e2 := admitRace(t,
				func() error { return tc.create(s, shared) },
				func() error { return tc.create(s, shared) },
			)
			if (e1 == nil) == (e2 == nil) {
				t.Fatalf("outcomes = (%v, %v): exactly one create may succeed", e1, e2)
			}
			loser := e1
			if loser == nil {
				loser = e2
			}
			if loser == nil || !strings.Contains(loser.Error(), tc.loser) {
				t.Fatalf("loser error = %v, want a %q refusal", loser, tc.loser)
			}
			ok, err := tc.exists(s, shared)
			if err != nil {
				t.Fatalf("exists: %v", err)
			}
			if !ok {
				t.Fatal("the winning create left no row")
			}
			// The writer is alive and accepting: no apply halted it.
			if err := s.AppendQueryHistory(models.QueryHistoryRow{SQL: "SELECT 1", OK: true}); err != nil {
				t.Fatalf("writer after the race: %v", err)
			}
		})
	}
}

// TestCancelJobAdmissionIsIdempotent pins that CancelJob's conditional
// write (the WHERE status IN (…) guard) stays inside the apply: two
// callers cancelling the same job together both come back clean — one
// flips the row, the other finds it already terminal — and neither is
// refused, because the guard decides what the write does, never whether
// it errors (plan 4.5 item 1).
func TestCancelJobAdmissionIsIdempotent(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateJob("import", "/race.dem")
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	e1, e2 := admitRace(t,
		func() error { return s.CancelJob(id) },
		func() error { return s.CancelJob(id) },
	)
	if e1 != nil || e2 != nil {
		t.Fatalf("CancelJob outcomes = (%v, %v), want both nil (the guard is a conditional write)", e1, e2)
	}
	jobs, err := s.ListJobs()
	if err != nil || len(jobs) != 1 {
		t.Fatalf("ListJobs = %v, %v", jobs, err)
	}
	if jobs[0].Status != models.JobCancelled {
		t.Fatalf("status = %q, want cancelled", jobs[0].Status)
	}
	// An unknown id is the job-exists validation's refusal, from inside
	// the admission: both callers see ErrNotFound and no op is written.
	e1, e2 = admitRace(t,
		func() error { return s.CancelJob(999999) },
		func() error { return s.CancelJob(999999) },
	)
	for i, e := range []error{e1, e2} {
		if e != ErrNotFound {
			t.Fatalf("CancelJob(999999) #%d error = %v, want ErrNotFound", i+1, e)
		}
	}
}
