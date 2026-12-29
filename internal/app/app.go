// Package app wires the application together: repositories -> services ->
// handlers -> router. cmd/api calls it, and end-to-end tests use the same
// wiring.
package app

import (
	"context"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"recurringjob/internal/common/auth"
	"recurringjob/internal/handler"
	"recurringjob/internal/repository"
	"recurringjob/internal/router"
	"recurringjob/internal/service"
)

// NewServer builds the HTTP engine. Every request but the health check
// needs one of keys, which also decides its tenant.
func NewServer(db *gorm.DB, keys []auth.Key) *gin.Engine {
	customerRepo := repository.NewCustomerRepository(db)
	locationRepo := repository.NewLocationRepository(db)
	serviceTypeRepo := repository.NewServiceTypeRepository(db)
	jobRepo := repository.NewJobRepository(db)
	occRepo := repository.NewOccurrenceRepository(db)
	estimateRepo := repository.NewEstimateRepository(db)
	invoiceRepo := repository.NewInvoiceRepository(db)
	workOrderRepo := repository.NewWorkOrderRepository(db)
	settingsRepo := repository.NewSettingsRepository(db)

	refs := service.NewReferences(customerRepo, locationRepo, serviceTypeRepo)
	customerSvc := service.NewCustomerService(customerRepo, locationRepo)
	serviceTypeSvc := service.NewServiceTypeService(serviceTypeRepo)
	settingsSvc := service.NewSettingsService(settingsRepo).WithJobs(jobRepo)
	resolver := service.NewOccurrenceResolver(jobRepo)
	jobSvc := service.NewJobService(jobRepo, resolver, refs)
	occSvc := service.NewOccurrenceService(jobRepo, occRepo, resolver).WithToday(settingsSvc).WithOneVisitAtATime(settingsSvc, occRepo)
	jobSvc.WithSaver(occSvc) // set late: the occurrence service is built after the job service
	invoiceSvc := service.NewInvoiceService(invoiceRepo, jobRepo, occSvc).WithEstimates(estimateRepo)
	workOrderSvc := service.NewWorkOrderService(workOrderRepo, jobRepo, occSvc).WithToday(settingsSvc)
	estimateSvc := service.NewEstimateService(estimateRepo, jobSvc, refs).WithToday(settingsSvc).WithInvoices(invoiceSvc).WithReopen(jobRepo, occRepo, invoiceSvc).WithWorkOrders(workOrderSvc)
	// The invoice service needs the occurrence service (availability) and the
	// occurrence service needs the invoice service (voiding), so one is set late.
	occSvc.WithInvoices(invoiceSvc).WithWorkOrders(workOrderSvc)

	ping := func(ctx context.Context) error {
		sqlDB, err := db.DB()
		if err != nil {
			return err
		}
		return sqlDB.PingContext(ctx)
	}

	return router.New(keys, router.Handlers{
		Health:       handler.Health(ping),
		Settings:     handler.NewSettingsHandler(settingsSvc),
		Customers:    handler.NewCustomerHandler(customerSvc),
		ServiceTypes: handler.NewServiceTypeHandler(serviceTypeSvc),
		Jobs:         handler.NewJobHandler(jobSvc),
		Occurrences:  handler.NewOccurrenceHandler(occSvc),
		Estimates:    handler.NewEstimateHandler(estimateSvc),
		Invoices:     handler.NewInvoiceHandler(invoiceSvc),
		WorkOrders:   handler.NewWorkOrderHandler(workOrderSvc),
	})
}
