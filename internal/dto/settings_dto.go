package dto

import (
	"time"

	"recurringjob/internal/common/civil"
	"recurringjob/internal/model"
)

// UpdateSettingsRequest is the PUT /settings body.
type UpdateSettingsRequest struct {
	Timezone string `json:"timezone" binding:"required" example:"America/Los_Angeles"`
	// OneVisitAtATime refuses to move a visit or create a job onto a time
	// another job's visit holds. Left out, it stays as it is.
	OneVisitAtATime *bool `json:"oneVisitAtATime" example:"true"`
}

// SettingsResponse is the tenant's settings plus today's date in its zone.
type SettingsResponse struct {
	Timezone        string `json:"timezone"`
	Today           string `json:"today"`
	OneVisitAtATime bool   `json:"oneVisitAtATime"`
}

func NewSettingsResponse(s *model.TenantSettings, today time.Time) SettingsResponse {
	return SettingsResponse{Timezone: s.Timezone, Today: civil.Format(today), OneVisitAtATime: s.OneVisitAtATime}
}
