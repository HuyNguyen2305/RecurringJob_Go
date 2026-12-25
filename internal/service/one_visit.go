package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"recurringjob/internal/common/apperror"
	"recurringjob/internal/common/civil"
	"recurringjob/internal/model"
	"recurringjob/internal/recurrence"
)

// MaxVisitDays bounds the range Visits accepts.
const MaxVisitDays = 366

// maxNamedClashes is how many clashing dates a refused series names.
const maxNamedClashes = 5

// Visit is a time one job holds. Start and End are on the tenant's clock, kept
// in UTC like civil dates.
type Visit struct {
	JobID      string
	Start, End time.Time
}

// SettingsReader reads the tenant's settings. SettingsService satisfies it.
type SettingsReader interface {
	Get(ctx context.Context) (*model.TenantSettings, error)
}

// VisitStore reads the visits of all the tenant's jobs. OccurrenceRepository
// satisfies it.
type VisitStore interface {
	// LockVisits takes the tenant's transaction-scoped scheduling lock, so
	// moves and new jobs are checked one after the other. Call it inside
	// Transaction.
	LockVisits(ctx context.Context) error
	// OtherJobs returns the jobs, except one ("" for none), that can have a visit in
	// [from, to].
	OtherJobs(ctx context.Context, except string, from, to time.Time) ([]model.Job, error)
	// VisitRows returns every job's stored occurrences in [from, to], and all
	// the terminated ones whatever their date.
	VisitRows(ctx context.Context, from, to time.Time) ([]model.JobOccurrence, error)
}

// WithOneVisitAtATime refuses to put a visit, moved or of a new job, on a time
// another job's visit holds, for the tenants whose settings ask for it. Without it other
// jobs are not looked at.
func (s *OccurrenceService) WithOneVisitAtATime(settings SettingsReader, visits VisitStore) *OccurrenceService {
	s.settings, s.visits = settings, visits
	return s
}

// checkTimeFree is a 409 when job's visit, moved to day at its usual time,
// would overlap another job's visit. Visits that only touch do not overlap.
// It must run inside the transaction that writes the move.
func (s *OccurrenceService) checkTimeFree(ctx context.Context, job *model.Job, day time.Time) error {
	on, err := s.lockWhenOneAtATime(ctx)
	if err != nil || !on {
		return err
	}
	// A visit lasts a day at most, so only the days next to this one can reach it.
	held, err := s.heldVisits(ctx, job.ID, civil.AddDays(day, -1), civil.AddDays(day, 1))
	if err != nil {
		return err
	}
	clash, err := clashOn(held, job, day)
	if err != nil || clash == nil {
		return err
	}
	return clash.conflict()
}

// SaveNewJob runs save in a transaction once the visits of job, which is not
// saved yet, are known to hold free times from today to a year ahead. A clash
// of its first visit is a 409. One of only later visits is a 409 too, unless
// allowClashes: they are too far off for one booking to rule out the series.
func (s *OccurrenceService) SaveNewJob(ctx context.Context, job *model.Job, allowClashes bool, save func(ctx context.Context) error) error {
	return s.occs.Transaction(ctx, func(ctx context.Context) error {
		if err := s.checkNewJob(ctx, job, allowClashes); err != nil {
			return err
		}
		return save(ctx)
	})
}

func (s *OccurrenceService) checkNewJob(ctx context.Context, job *model.Job, allowClashes bool) error {
	on, err := s.lockWhenOneAtATime(ctx)
	if err != nil || !on {
		return err
	}
	from, err := currentDate(ctx, s.today, s.now)
	if err != nil {
		return err
	}
	first := civil.Truncate(job.Date)
	if first.After(from) {
		from = first
	}
	to := civil.AddDays(from, MaxVisitDays)
	dates, err := s.jobDates(ctx, job, from, to)
	if err != nil || len(dates) == 0 {
		return err
	}
	held, err := s.heldVisits(ctx, "", civil.AddDays(from, -1), civil.AddDays(to, 1))
	if err != nil {
		return err
	}
	var later []string
	for i, date := range dates {
		day, err := civil.Parse(date)
		if err != nil {
			return err
		}
		clash, err := clashOn(held, job, day)
		if err != nil {
			return err
		}
		if clash == nil {
			continue
		}
		if i == 0 && !first.Before(from) {
			return clash.conflict()
		}
		later = append(later, date)
	}
	if len(later) == 0 || allowClashes {
		return nil
	}
	named, more := later, ""
	if len(named) > maxNamedClashes {
		named, more = named[:maxNamedClashes], ", ..."
	}
	return apperror.Conflict(fmt.Sprintf("later visits of this job clash with other visits (%d in the coming year): %s%s; send allowClashes to create it anyway",
		len(later), strings.Join(named, ", "), more))
}

// lockWhenOneAtATime reports whether the tenant's visits may not overlap, and
// if so takes the scheduling lock.
func (s *OccurrenceService) lockWhenOneAtATime(ctx context.Context) (bool, error) {
	if s.settings == nil {
		return false, nil
	}
	settings, err := s.settings.Get(ctx)
	if err != nil || !settings.OneVisitAtATime {
		return false, err
	}
	return true, s.visits.LockVisits(ctx)
}

// clashOn returns the first of held that job's visit on day overlaps, or nil.
// Visits that only touch do not overlap.
func clashOn(held []Visit, job *model.Job, day time.Time) (*Visit, error) {
	start, end, err := visitTime(job, day)
	if err != nil {
		return nil, err
	}
	for i, v := range held {
		if v.Start.Before(end) && start.Before(v.End) {
			return &held[i], nil
		}
	}
	return nil, nil
}

func (v Visit) conflict() error {
	return apperror.Conflict(fmt.Sprintf("another visit is booked on %s from %s to %s (job %s)",
		civil.Format(v.Start), v.Start.Format("15:04"), v.End.Format("15:04"), v.JobID))
}

// Visits returns the visits that hold a time on the days from..to, earliest
// first, including one that began the day before and runs past midnight.
func (s *OccurrenceService) Visits(ctx context.Context, from, to time.Time) ([]Visit, error) {
	if from.IsZero() || to.IsZero() {
		return nil, apperror.Validation("from and to are required")
	}
	from, to = civil.Truncate(from), civil.Truncate(to)
	if from.After(to) {
		return nil, apperror.Validation("from cannot be after to")
	}
	if to.After(civil.AddDays(from, MaxVisitDays)) {
		return nil, bad("from and to can be at most %d days apart", MaxVisitDays)
	}
	held, err := s.heldVisits(ctx, "", civil.AddDays(from, -1), to)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(held, func(v Visit) bool { return !v.End.After(from) }), nil
}

// heldVisits returns the visits starting on the days from..to that take place
// or took place (not canceled, terminated or moved away), earliest first,
// leaving out the job except.
func (s *OccurrenceService) heldVisits(ctx context.Context, except string, from, to time.Time) ([]Visit, error) {
	jobs, err := s.visits.OtherJobs(ctx, except, from, to)
	if err != nil {
		return nil, err
	}
	stored, err := s.visits.VisitRows(ctx, from, to)
	if err != nil {
		return nil, err
	}
	rows := map[string]map[string]model.JobOccurrence{}
	terminated := map[string]bool{}
	for _, r := range stored {
		if rows[r.JobID] == nil {
			rows[r.JobID] = map[string]model.JobOccurrence{}
		}
		rows[r.JobID][civil.Format(r.OccurrenceDate)] = r
		if r.Status == StatusTerminateService {
			terminated[r.JobID] = true
		}
	}
	held := []Visit{}
	for i := range jobs {
		job := &jobs[i]
		dates, err := s.jobDates(ctx, job, from, to)
		if err != nil {
			return nil, err
		}
		own := make(map[string]bool, len(dates))
		for _, d := range dates {
			own[d] = true
		}
		for d := from; !d.After(to); d = civil.AddDays(d, 1) {
			ds := civil.Format(d)
			row, has := rows[job.ID][ds]
			switch {
			case has && row.RescheduledFrom != nil: // moved here, so not one of the job's own dates
			case !own[ds]:
				continue
			case !has && (terminated[job.ID] || job.Status == StatusTerminateService):
				// A visit is only reached once those before it are resolved, so a
				// date without a row comes after the terminated one.
				continue
			}
			status := EffectiveStatus(job.Status, d.Equal(civil.Truncate(job.Date)))
			if has {
				status = row.Status
			}
			if !IsOpen(status) && status != StatusCompleted {
				continue
			}
			start, end, err := visitTime(job, d)
			if err != nil {
				return nil, err
			}
			held = append(held, Visit{JobID: job.ID, Start: start, End: end})
		}
	}
	slices.SortStableFunc(held, func(a, b Visit) int { return a.Start.Compare(b.Start) })
	return held, nil
}

// jobDates is the job's own dates in [from, to]. A series that leaves out the
// dates of a job that no longer exists leaves out nothing: one such series must
// not stop the schedule of every other job from being read.
func (s *OccurrenceService) jobDates(ctx context.Context, job *model.Job, from, to time.Time) ([]string, error) {
	w := Window{From: from, To: to, Limit: recurrence.Unlimited}
	dates, err := s.resolver.ResolveOccurrences(ctx, job, w, nil)
	var app *apperror.AppError
	if errors.As(err, &app) && app.Status == http.StatusNotFound {
		rule := *job.Recurrence
		rule.ExceptType = recurrence.ExceptOff
		return generate(rule, civil.Truncate(job.Date), w, recurrence.Unlimited, nil)
	}
	return dates, err
}

// visitTime is when job's visit on day starts and ends, on the tenant's clock.
func visitTime(job *model.Job, day time.Time) (start, end time.Time, err error) {
	t, err := time.Parse("15:04:05", job.StartTime)
	if err != nil {
		return start, end, fmt.Errorf("start time of job %s: %w", job.ID, err)
	}
	start = civil.Truncate(day).Add(time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute + time.Duration(t.Second())*time.Second)
	return start, start.Add(time.Duration(job.LengthMinutes) * time.Minute), nil
}
