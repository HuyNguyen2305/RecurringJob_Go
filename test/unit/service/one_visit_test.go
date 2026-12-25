package service_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"recurringjob/internal/model"
	"recurringjob/internal/recurrence"
	"recurringjob/internal/service"
)

// fakeVisits is the other jobs of the tenant, with an error per call.
type fakeVisits struct {
	jobs                      []model.Job
	rows                      []model.JobOccurrence
	lockErr, jobsErr, rowsErr error
	calls                     []string
}

func (f *fakeVisits) LockVisits(context.Context) error {
	f.calls = append(f.calls, "lock")
	return f.lockErr
}

func (f *fakeVisits) OtherJobs(context.Context, string, time.Time, time.Time) ([]model.Job, error) {
	f.calls = append(f.calls, "jobs")
	return f.jobs, f.jobsErr
}

func (f *fakeVisits) VisitRows(context.Context, time.Time, time.Time) ([]model.JobOccurrence, error) {
	f.calls = append(f.calls, "rows")
	return f.rows, f.rowsErr
}

func TestRescheduleOneVisitAtATime(t *testing.T) {
	const id = "00000000-0000-0000-0000-00000000000a"
	boom := errors.New("boom")
	other := model.Job{ID: "other", Date: dt("2026-10-09"), StartTime: "09:30:00", LengthMinutes: 30, Status: "confirmed"}
	run := func(on bool, settingsErr error, visits *fakeVisits) (*memOccRepo, error) {
		job := &model.Job{ID: id, Date: dt("2026-10-05"), StartTime: "09:00:00", LengthMinutes: 60, Status: "unconfirmed"}
		svc, repo := newService(mockJobs{id: job})
		svc.WithOneVisitAtATime(&fakeSettings{tz: "UTC", one: on, getErr: settingsErr}, visits)
		to := dt("2026-10-09")
		_, err := svc.UpdateOccurrence(context.Background(), id, job.Date, service.UpdateOccurrenceRequest{Status: "rescheduled", RescheduledTo: &to})
		return repo, err
	}

	t.Run("a taken time is a 409 and writes nothing", func(t *testing.T) {
		visits := &fakeVisits{jobs: []model.Job{other}}
		repo, err := run(true, nil, visits)
		if statusOf(t, err) != 409 || !strings.Contains(err.Error(), "2026-10-09 from 09:30 to 10:00 (job other)") || len(repo.rows) != 0 {
			t.Fatalf("err=%v rows=%v", err, repo.rows)
		}
		if visits.calls[0] != "lock" || slices.Contains(repo.log, "create") {
			t.Fatalf("must lock before reading: %v, writes %v", visits.calls, repo.log)
		}
	})

	t.Run("off: the other visits are never read", func(t *testing.T) {
		visits := &fakeVisits{jobs: []model.Job{other}}
		if _, err := run(false, nil, visits); err != nil || len(visits.calls) != 0 {
			t.Fatalf("err=%v calls=%v", err, visits.calls)
		}
	})

	t.Run("a failure stops the move", func(t *testing.T) {
		for name, visits := range map[string]*fakeVisits{"lock": {lockErr: boom}, "jobs": {jobsErr: boom}, "rows": {rowsErr: boom}} {
			if repo, err := run(true, nil, visits); !errors.Is(err, boom) || len(repo.rows) != 0 {
				t.Errorf("%s: err=%v rows=%v", name, err, repo.rows)
			}
		}
		if repo, err := run(true, boom, &fakeVisits{}); !errors.Is(err, boom) || len(repo.rows) != 0 {
			t.Errorf("settings: err=%v", err)
		}
	})
}

func TestSaveNewJob(t *testing.T) {
	boom := errors.New("boom")
	weekly := model.Job{ID: "weekly", Date: dt("2026-10-02"), StartTime: "09:00:00", LengthMinutes: 60, Status: "unconfirmed",
		Recurrence: &recurrence.Rule{Frequency: "weekly", WeeklyPeriod: "every", WeeklyDaysOfWeek: []int{5}}}
	// save tries to create a daily job from start at 09:30; saved tells whether it got that far.
	save := func(on, allow bool, start string, visits *fakeVisits) (saved bool, err error) {
		svc, _ := newService(mockJobs{})
		svc.WithOneVisitAtATime(&fakeSettings{tz: "UTC", one: on}, visits)
		job := &model.Job{Date: dt(start), StartTime: "09:30:00", LengthMinutes: 60, Status: "unconfirmed", Recurrence: &recurrence.Rule{Frequency: "daily"}}
		err = svc.SaveNewJob(context.Background(), job, allow, func(context.Context) error { saved = true; return nil })
		return saved, err
	}

	t.Run("later clashes need allowClashes, a clash of the first visit is final", func(t *testing.T) {
		for _, tt := range []struct {
			name, start string
			on, allow   bool
			want        string // "" = saved
		}{
			{"first visit", "2026-10-09", true, true, "2026-10-09 from 09:00 to 10:00 (job weekly)"},
			{"later visits", "2026-10-10", true, false, "2026-10-16, 2026-10-23, 2026-10-30, 2026-11-06, 2026-11-13, ...; send allowClashes"},
			{"later visits, allowed", "2026-10-10", true, true, ""},
			{"begun before today (Oct 2)", "2026-10-01", true, false, "2026-10-02, 2026-10-09"},
			{"begun before today, allowed", "2026-10-01", true, true, ""},
			{"off", "2026-10-09", false, false, ""},
		} {
			visits := &fakeVisits{jobs: []model.Job{weekly}}
			saved, err := save(tt.on, tt.allow, tt.start, visits)
			if saved != (tt.want == "") {
				t.Errorf("%s: saved=%v err=%v", tt.name, saved, err)
			}
			if tt.want != "" && (statusOf(t, err) != 409 || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
			}
			if tt.on && visits.calls[0] != "lock" {
				t.Errorf("%s: must lock before reading: %v", tt.name, visits.calls)
			}
		}
	})

	t.Run("a failure saves nothing", func(t *testing.T) {
		for name, visits := range map[string]*fakeVisits{"lock": {lockErr: boom}, "jobs": {jobsErr: boom}, "rows": {rowsErr: boom}} {
			if saved, err := save(true, true, "2026-10-09", visits); saved || !errors.Is(err, boom) {
				t.Errorf("%s: saved=%v err=%v", name, saved, err)
			}
		}
	})
}
