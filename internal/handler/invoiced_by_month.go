package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"reportsgo/internal/dto"
	"reportsgo/internal/service"
)

// InvoicedByMonthService is what the handler needs from the service layer. *service.InvoicedByMonthService satisfies it.
type InvoicedByMonthService interface {
	Get(ctx context.Context, year string) (*service.InvoicedByMonthResult, error)
}

// InvoicedByMonthHandler serves the Invoiced by Month report. It is a RouteRegistrar, mounted under ReportsPrefix.
type InvoicedByMonthHandler struct {
	svc    InvoicedByMonthService
	logger *slog.Logger
}

// NewInvoicedByMonthHandler returns the Invoiced by Month report handler.
func NewInvoicedByMonthHandler(svc InvoicedByMonthService, logger *slog.Logger) *InvoicedByMonthHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &InvoicedByMonthHandler{svc: svc, logger: logger}
}

// Register mounts GET /invoiced-by-month.
func (h *InvoicedByMonthHandler) Register(rg *gin.RouterGroup) {
	rg.GET("/invoiced-by-month", h.Get)
}

// Get serves the twelve monthly totals of one year.
func (h *InvoicedByMonthHandler) Get(c *gin.Context) {
	values, err := parseStrictQuery(c.Request.URL.RawQuery, []string{"year"}, nil)
	if errors.Is(err, errMalformedQuery) {
		WriteError(c, http.StatusBadRequest, "invalid_request", "query string is malformed")
		return
	}
	if err != nil {
		RespondError(c, h.logger, err)
		return
	}

	res, err := h.svc.Get(c.Request.Context(), values.Get("year"))
	if err != nil {
		RespondError(c, h.logger, err)
		return
	}
	months, taxes := make([]string, len(res.Months)), make([]string, len(res.TaxMonths))
	for i, m := range res.Months {
		months[i], taxes[i] = m.String(), res.TaxMonths[i].String()
	}
	c.JSON(http.StatusOK, dto.InvoicedByMonthResponse{Year: res.Year, Months: months, Total: res.Total.String(),
		TaxMonths: taxes, Tax: res.Tax.String()})
}
