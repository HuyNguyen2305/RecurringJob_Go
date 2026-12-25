package model

import "time"

// TenantSettings is the single row (id = 1) of the tenant_settings table.
type TenantSettings struct {
	ID       int16  `gorm:"primaryKey;autoIncrement:false"`
	Timezone string `gorm:"not null;default:UTC"` // IANA name, e.g. America/Los_Angeles
	// OneVisitAtATime refuses a reschedule or new job onto a time another job holds.
	OneVisitAtATime bool `gorm:"column:one_visit_at_a_time;not null"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
}
