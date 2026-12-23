package repository

import (
	"context"
	"fmt"
	"time"

	"reportsgo/internal/model"
	"reportsgo/internal/repository/db"
)

// InvoicedByMonthRepository totals invoices per month. It works on a pool or inside a transaction.
type InvoicedByMonthRepository struct {
	conn db.DBTX
}

// NewInvoicedByMonthRepository returns a repository using conn, typically the shared pool.
func NewInvoicedByMonthRepository(conn db.DBTX) *InvoicedByMonthRepository {
	return &InvoicedByMonthRepository{conn: conn}
}

// Months returns the invoice totals of each month of year, January first, and the sales tax included in them. It counts
// what Total Sales counts: active invoices that are sent or paid, by invoice date. One statement, so it needs no snapshot.
func (r *InvoicedByMonthRepository) Months(ctx context.Context, year int) (out, taxes [12]model.Money, err error) {
	var w whereBuilder
	err = applyCommonFilter(&w, totalSaleAlias, commonFilter{
		parent:   parentInvoice,
		dateFrom: time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC),
		dateTo:   time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC),
		statuses: []string{string(model.InvoiceSent), string(model.InvoicePartialPaid), string(model.InvoicePaid)},
	})
	if err != nil {
		return out, taxes, err
	}

	sql := `SELECT EXTRACT(MONTH FROM i.document_date)::int, COALESCE(SUM(i.total * 100), 0)::bigint,
    COALESCE(SUM(i.tax * 100), 0)::bigint
FROM billing_documents i` + w.where() + `
GROUP BY 1`
	rows, err := r.conn.Query(ctx, sql, w.args...)
	if err != nil {
		return out, taxes, fmt.Errorf("query invoiced by month: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var month int
		var cents, tax int64
		if err := rows.Scan(&month, &cents, &tax); err != nil {
			return out, taxes, fmt.Errorf("scan invoiced by month: %w", err)
		}
		out[month-1], taxes[month-1] = model.Money(cents), model.Money(tax)
	}
	if err := rows.Err(); err != nil {
		return out, taxes, fmt.Errorf("read invoiced by month: %w", err)
	}
	return out, taxes, nil
}
