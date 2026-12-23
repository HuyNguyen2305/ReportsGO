//go:build integration

package invoicedbymonthreport_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"reportsgo/internal/dto"
	"reportsgo/internal/handler"
	"reportsgo/internal/middleware"
	"reportsgo/internal/repository"
	"reportsgo/internal/service"
	"reportsgo/tests/integration/testdb"
)

func init() { gin.SetMode(gin.TestMode) }

const path = "/api/v1/reports/invoiced-by-month"

var october21 = time.Date(2026, 10, 21, 9, 30, 0, 0, time.UTC)

func newServer(t *testing.T) (*httptest.Server, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.SeededPool(t)
	logger := slog.New(slog.DiscardHandler)
	svc := service.NewInvoicedByMonthService(repository.NewInvoicedByMonthRepository(pool), func() time.Time { return october21 })
	engine := handler.NewRouter(handler.Deps{
		Logger:     logger,
		Pinger:     pool,
		Middleware: middleware.Default(logger, nil),
		Reports:    []handler.RouteRegistrar{handler.NewInvoicedByMonthHandler(svc, logger)},
	})
	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)
	return srv, pool
}

func get(t *testing.T, srv *httptest.Server, target string) (*http.Response, []byte) {
	t.Helper()
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(srv.URL + target)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, body
}

func TestInvoicedByMonthMatchesTheInvoices(t *testing.T) {
	srv, pool := newServer(t)

	// The expected figures come from a separate query over the same rule Total Sales uses.
	want := make([]string, 12)
	for m := range want {
		require.NoError(t, pool.QueryRow(context.Background(), `
SELECT to_char(COALESCE(SUM(total), 0), 'FM999999990.00') FROM billing_documents
WHERE parent_type = 'invoice' AND deleted_at IS NULL AND status IN ('sent', 'partial_paid', 'paid')
  AND document_date >= make_date(2026, $1, 1) AND document_date < make_date(2026, $1, 1) + interval '1 month'`, m+1).Scan(&want[m]))
	}

	for _, target := range []string{path, path + "?year=2026"} { // no year means the clock's year
		t.Run(target, func(t *testing.T) {
			resp, body := get(t, srv, target)
			require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
			assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"))

			var got dto.InvoicedByMonthResponse
			require.NoError(t, json.Unmarshal(body, &got))
			assert.Equal(t, 2026, got.Year)
			assert.Equal(t, want, got.Months)
			assert.NotEqual(t, "0.00", got.Total, "the seed has invoices in 2026")
		})
	}
}

func TestInvoicedByMonthTotalEqualsTotalSales(t *testing.T) {
	srv, pool := newServer(t)
	svc := service.NewTotalSalesService(repository.NewTotalSalesRepository(pool), func() time.Time { return october21 })
	res, err := svc.List(context.Background(), service.ListTotalSalesParams{From: "2026-01-01", To: "2026-12-31", Limit: "1"})
	require.NoError(t, err)

	_, body := get(t, srv, path+"?year=2026")
	var got dto.InvoicedByMonthResponse
	require.NoError(t, json.Unmarshal(body, &got))
	assert.Equal(t, res.Summary.Amount.String(), got.Total, "the same invoices as the Total Sales report")
}

func TestInvoicedByMonthReportsTheTax(t *testing.T) {
	srv, pool := newServer(t)
	_, err := pool.Exec(context.Background(), `UPDATE billing_documents SET tax = 1.25
WHERE id = (SELECT min(id) FROM billing_documents WHERE parent_type = 'invoice' AND deleted_at IS NULL AND status = 'paid'
            AND total >= 1.25 AND document_date BETWEEN '2026-10-01' AND '2026-10-31')`)
	require.NoError(t, err)

	_, body := get(t, srv, path+"?year=2026")
	var got dto.InvoicedByMonthResponse
	require.NoError(t, json.Unmarshal(body, &got))
	require.Len(t, got.TaxMonths, 12)
	assert.Equal(t, "1.25", got.TaxMonths[9], "October")
	assert.Equal(t, "0.00", got.TaxMonths[8], "September")
	assert.Equal(t, "1.25", got.Tax)
}

func TestInvoicedByMonthRejectsBadInput(t *testing.T) {
	srv, _ := newServer(t)
	for _, tc := range []struct{ target, field string }{
		{path + "?year=1999", "year"},
		{path + "?year=abc", "year"},
		{path + "?years=2026", "years"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			resp, body := get(t, srv, tc.target)
			require.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode, string(body))
			assert.Contains(t, string(body), fmt.Sprintf("%q", tc.field))
		})
	}
}
