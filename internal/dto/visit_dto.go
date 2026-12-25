package dto

// VisitResponse is a time one job holds, on the tenant's clock (no offset).
type VisitResponse struct {
	JobID string `json:"jobId"`
	Start string `json:"start" example:"2026-10-12T09:00:00"`
	End   string `json:"end" example:"2026-10-12T10:00:00"`
}
