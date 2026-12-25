package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"recurringjob/internal/common/apperror"
	"recurringjob/internal/model"
)

type OccurrenceRepository struct {
	BaseRepository
}

func NewOccurrenceRepository(db *gorm.DB) *OccurrenceRepository {
	return &OccurrenceRepository{BaseRepository: NewBaseRepository(db)}
}

// ListByJob returns every stored occurrence row of the job.
func (r *OccurrenceRepository) ListByJob(ctx context.Context, jobID string) ([]model.JobOccurrence, error) {
	var rows []model.JobOccurrence
	err := r.WithSchema(ctx, func(tx *gorm.DB) error {
		return tx.Where("job_id = ?", jobID).Order("occurrence_date").Find(&rows).Error
	})
	return rows, err
}

// Create inserts a row; a unique (job_id, occurrence_date) violation is a 409.
func (r *OccurrenceRepository) Create(ctx context.Context, occ *model.JobOccurrence) error {
	return r.WithSchema(ctx, func(tx *gorm.DB) error {
		err := tx.Create(occ).Error
		if isForeignKeyViolationOn(err, "job_id") {
			return apperror.Conflict("the job no longer exists")
		}
		if isUniqueViolation(err) {
			return apperror.Conflict("occurrence was changed by another request")
		}
		return err
	})
}

// UpdateGuarded applies updates only while the row's status is still one of
// allowedFrom (optimistic guard) and returns the rows affected; 0 means the
// row changed under the caller.
func (r *OccurrenceRepository) UpdateGuarded(ctx context.Context, id string, allowedFrom []string, updates map[string]any) (int64, error) {
	var n int64
	err := r.WithSchema(ctx, func(tx *gorm.DB) error {
		res := tx.Model(&model.JobOccurrence{}).
			Where("id = ? AND status IN ?", id, allowedFrom).
			Updates(updates)
		n = res.RowsAffected
		return res.Error
	})
	return n, err
}

// LockVisits takes a transaction-scoped advisory lock for the tenant's whole
// schedule, like LockOccurrence does for one occurrence. Call it inside
// Transaction.
func (r *OccurrenceRepository) LockVisits(ctx context.Context) error {
	return r.WithSchema(ctx, func(tx *gorm.DB) error {
		return tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(current_schema() || ':visits', 0))`).Error
	})
}

// OtherJobs returns the jobs, except one ("" for none), that can have a visit in [from, to]:
// one-offs on those dates, recurring jobs that have begun, and jobs with a
// visit moved there.
// shortcut: reads every recurring job that has begun, ended ones too; store a
// series end date to filter on if a tenant gets thousands of them.
func (r *OccurrenceRepository) OtherJobs(ctx context.Context, except string, from, to time.Time) ([]model.Job, error) {
	var jobs []model.Job
	err := r.WithSchema(ctx, func(tx *gorm.DB) error {
		return tx.Where(`id::text <> ? AND (date BETWEEN ? AND ? OR (recurrence IS NOT NULL AND date <= ?) OR id IN (
			SELECT job_id FROM job_occurrences WHERE rescheduled_from IS NOT NULL AND occurrence_date BETWEEN ? AND ?))`,
			except, from, to, to, from, to).Order("id").Find(&jobs).Error
	})
	return jobs, err
}

// VisitRows returns every job's stored occurrences in [from, to], and all the
// terminated ones whatever their date.
func (r *OccurrenceRepository) VisitRows(ctx context.Context, from, to time.Time) ([]model.JobOccurrence, error) {
	var rows []model.JobOccurrence
	err := r.WithSchema(ctx, func(tx *gorm.DB) error {
		return tx.Where("occurrence_date BETWEEN ? AND ? OR status = 'terminate_service'", from, to).Find(&rows).Error
	})
	return rows, err
}
