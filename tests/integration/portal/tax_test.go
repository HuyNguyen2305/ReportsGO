//go:build integration

package portal_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"reportsgo/internal/model"
	"reportsgo/internal/repository"
)

// Tax is part of what is invoiced, owed and paid, but not of what a job is worth or of the forecast. Both view files
// are checked, because the RecurringJob layer replaces the same views.
func TestPortalTaxIsReportedApart(t *testing.T) {
	for _, withRJ := range []bool{false, true} {
		name := map[bool]string{false: "portal views", true: "RecurringJob views"}[withRJ]
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			if withRJ {
				w.withRecurringJob(t)
			}
			ctx := context.Background()
			// 45.00 plus 3.71 tax on the first job's estimate and its invoice, and an invoice of 20.00 plus 1.65 with no job.
			_, err := w.portal.Exec(ctx, `UPDATE billing_documents SET tax_cents = 371, total_cents = 4871 WHERE id IN (1, 3)`)
			require.NoError(t, err)
			_, err = w.portal.Exec(ctx, `INSERT INTO billing_documents
				(parent_type, number, customer_id, location_id, title, status, document_date, tax_cents, total_cents)
				VALUES ('invoice', 85002, 1, 1, 'Extra', 'open', '2026-10-20', 165, 2165)`)
			require.NoError(t, err)

			page, err := repository.NewTotalSalesRepository(w.reports).Page(ctx, model.TotalSaleQuery{
				Filter: model.TotalSaleFilter{DateFrom: day(2026, 10, 1), DateTo: day(2026, 10, 31)},
				Sort:   model.TotalSaleSort{Key: model.TotalSaleSortInvoiceNumber}, Limit: 10}, true)
			require.NoError(t, err)
			require.Len(t, page.Rows, 2)
			assert.Equal(t, model.Money(371), page.Rows[0].Tax)
			assert.Equal(t, &model.TotalSaleSummary{Count: 2, Amount: 7036, Tax: 536}, page.Summary)

			totals, taxes, err := repository.NewInvoicedByMonthRepository(w.reports).Months(ctx, 2026)
			require.NoError(t, err)
			assert.Equal(t, model.Money(7036), totals[9])
			assert.Equal(t, model.Money(536), taxes[9])

			filter := model.SalesBreakdownFilter{Type: model.SalesBreakdownForecast, YearFrom: day(2026, 1, 1), YearTo: day(2026, 12, 31)}
			for i := range filter.MonthStarts {
				filter.MonthStarts[i] = day(2026, time.Month(i+1), 1)
			}
			for _, by := range []model.SalesBreakdownBy{model.SalesBreakdownByClient, model.SalesBreakdownByItem} {
				filter.By = by
				grid, err := repository.NewSalesBreakdownRepository(w.reports).Page(ctx, model.SalesBreakdownQuery{
					Filter: filter, Sort: model.SalesBreakdownSort{Key: model.SalesBreakdownSortName}, Limit: 10}, true)
				require.NoError(t, err)
				assert.Equal(t, model.Money(6500), grid.Summary.Months[9], "45.00 for the job and 20.00 for the invoice, by %s", by)
			}
			var value string
			require.NoError(t, w.reports.QueryRow(ctx, `SELECT invoice_value::text FROM jobs WHERE id = 1`).Scan(&value))
			assert.Equal(t, "45.00", value, "a job is worth its price without tax")
		})
	}
}
