package service

import (
	"context"
	"fmt"

	"reportsgo/internal/model"
)

// InvoicedByMonthRepository is what the service needs from storage. *repository.InvoicedByMonthRepository satisfies it.
type InvoicedByMonthRepository interface {
	Months(ctx context.Context, year int) (totals, taxes [12]model.Money, err error)
}

// InvoicedByMonthService implements the Invoiced by Month report.
type InvoicedByMonthService struct {
	repo InvoicedByMonthRepository
	now  Clock
}

// NewInvoicedByMonthService returns a service over repo. A nil clock reads the current time in UTC.
func NewInvoicedByMonthService(repo InvoicedByMonthRepository, clock Clock) *InvoicedByMonthService {
	if clock == nil {
		clock = utcNow
	}
	return &InvoicedByMonthService{repo: repo, now: clock}
}

// InvoicedByMonthResult is one year of monthly invoice totals.
type InvoicedByMonthResult struct {
	Year      int
	Months    [12]model.Money // January first
	Total     model.Money
	TaxMonths [12]model.Money // the part of Months that is sales tax
	Tax       model.Money
}

// Get validates year (empty means the current year) and returns the monthly totals. A bad year is reported as
// model.InvalidInput on the "year" field.
func (s *InvoicedByMonthService) Get(ctx context.Context, year string) (*InvoicedByMonthResult, error) {
	var v validator
	y := v.salesBreakdownYear(year, s.now())
	if err := v.err(); err != nil {
		return nil, err
	}

	months, taxes, err := s.repo.Months(ctx, y)
	if err != nil {
		return nil, fmt.Errorf("invoiced by month: %w", err)
	}
	res := &InvoicedByMonthResult{Year: y, Months: months, TaxMonths: taxes}
	for i, m := range months {
		res.Total += m
		res.Tax += taxes[i]
	}
	return res, nil
}
