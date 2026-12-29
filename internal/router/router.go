// Package router declares the HTTP routes. It is deliberately thin.
package router

import (
	"github.com/gin-gonic/gin"

	"recurringjob/internal/common/apperror"
	"recurringjob/internal/common/auth"
	"recurringjob/internal/handler"
)

// Handlers are the HTTP handlers the router serves.
type Handlers struct {
	Health       gin.HandlerFunc
	Settings     *handler.SettingsHandler
	Customers    *handler.CustomerHandler
	ServiceTypes *handler.ServiceTypeHandler
	Jobs         *handler.JobHandler
	Occurrences  *handler.OccurrenceHandler
	Estimates    *handler.EstimateHandler
	Invoices     *handler.InvoiceHandler
	WorkOrders   *handler.WorkOrderHandler
}

// New builds the Gin engine, open only to requests with one of keys except for
// GET /healthz, with the
// logging, error and key middlewares and the
// customer, service type, job, estimate and invoice routes.
func New(keys []auth.Key, h Handlers) *gin.Engine {
	r := gin.New()
	// Registered before Use, so it needs no key.
	r.GET("/healthz", h.Health)
	r.Use(auth.LogChanges(), gin.Recovery(), apperror.ErrorHandler(), auth.RequireKey(keys))

	r.GET("/settings", h.Settings.Get)
	r.PUT("/settings", h.Settings.Update)

	r.GET("/visits", h.Occurrences.Visits)

	c := r.Group("/customers")
	c.POST("", h.Customers.Create)
	c.GET("", h.Customers.List)
	c.GET("/:id", h.Customers.Get)
	c.PATCH("/:id", h.Customers.Update)
	c.POST("/:id/locations", h.Customers.CreateLocation)
	c.GET("/:id/locations", h.Customers.ListLocations)

	st := r.Group("/service-types")
	st.POST("", h.ServiceTypes.Create)
	st.GET("", h.ServiceTypes.List)

	g := r.Group("/jobs")
	g.POST("", h.Jobs.Create)
	g.GET("/:id/occurrences", h.Jobs.Occurrences)
	g.GET("/:id/schedule", h.Occurrences.Schedule)
	g.PATCH("/:id/occurrences/:date", h.Occurrences.Update)
	g.POST("/:id/occurrences/:date/invoice", h.Invoices.Create)
	g.POST("/:id/occurrences/:date/work-order", h.WorkOrders.Create)

	e := r.Group("/estimates")
	e.POST("", h.Estimates.Create)
	e.GET("", h.Estimates.List)
	e.GET("/:id", h.Estimates.Get)
	e.PATCH("/:id", h.Estimates.Update)
	e.PATCH("/:id/status", h.Estimates.Status)
	e.DELETE("/:id", h.Estimates.Delete)
	e.GET("/:id/revisions", h.Estimates.Revisions)
	e.POST("/:id/reopen", h.Estimates.Reopen)
	e.POST("/:id/approve", h.Estimates.Approve)

	i := r.Group("/invoices")
	i.GET("", h.Invoices.List)
	i.GET("/:id", h.Invoices.Get)
	i.PATCH("/:id", h.Invoices.Update)
	i.PATCH("/:id/status", h.Invoices.Status)
	i.DELETE("/:id", h.Invoices.Delete)

	w := r.Group("/work-orders")
	w.GET("", h.WorkOrders.List)
	w.GET("/:id", h.WorkOrders.Get)
	w.PATCH("/:id", h.WorkOrders.Update)
	w.PATCH("/:id/status", h.WorkOrders.Status)
	w.DELETE("/:id", h.WorkOrders.Delete)
	return r
}
