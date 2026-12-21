//go:build integration

package salesbreakdownrepo_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"reportsgo/internal/model"
	"reportsgo/internal/repository"
	"reportsgo/tests/integration/testdb"
)

// env is a migrated, seeded throwaway database with a sales breakdown repository on top.
type env struct {
	pool *pgxpool.Pool
	repo *repository.SalesBreakdownRepository
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := testdb.SeededPool(t)
	return env{pool: pool, repo: repository.NewSalesBreakdownRepository(pool)}
}

// filter is the 2026 grid of ty by by, with the months read in loc.
func filter(ty model.SalesBreakdownType, by model.SalesBreakdownBy, loc *time.Location) model.SalesBreakdownFilter {
	f := model.SalesBreakdownFilter{
		Type: ty, By: by, Year: 2026,
		YearFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		YearTo:   time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
	}
	for m := range f.MonthStarts {
		f.MonthStarts[m] = time.Date(2026, time.Month(m+1), 1, 0, 0, 0, 0, loc)
	}
	if ty == model.SalesBreakdownRevenue {
		f.Measure = model.SalesBreakdownCollected
	}
	return f
}

func query(f model.SalesBreakdownFilter, key model.SalesBreakdownSortKey, desc bool, limit int) model.SalesBreakdownQuery {
	return model.SalesBreakdownQuery{Filter: f, Sort: model.SalesBreakdownSort{Key: key, Desc: desc}, Limit: limit}
}

func (e env) page(t *testing.T, f model.SalesBreakdownFilter) model.SalesBreakdownPage {
	t.Helper()
	page, err := e.repo.Page(context.Background(), query(f, model.SalesBreakdownSortName, false, 1000), true)
	require.NoError(t, err)
	return page
}

func scalar[T any](t *testing.T, e env, sql string, args ...any) T {
	t.Helper()
	var v T
	require.NoError(t, e.pool.QueryRow(context.Background(), sql, args...).Scan(&v))
	return v
}

// The facts of 2026 in UTC, computed independently of the report.
const (
	forecastFactsCents = `SELECT (COALESCE((SELECT SUM(invoice_value) FROM jobs
		WHERE deleted_at IS NULL AND status <> 'cancelled'
		  AND scheduled_at >= '2026-01-01 00:00+00' AND scheduled_at < '2027-01-01 00:00+00'), 0) * 100
	  + COALESCE((SELECT SUM(total) FROM billing_documents
		WHERE parent_type = 'invoice' AND job_id IS NULL AND status IN ('sent', 'partial_paid', 'paid')
		  AND deleted_at IS NULL AND document_date BETWEEN '2026-01-01' AND '2026-12-31'), 0) * 100)::bigint`
	revenueFactsCents = `SELECT ((SELECT COALESCE(SUM(amount), 0) FROM payments
		WHERE invoice_id IS NOT NULL AND status = 'paid' AND deleted_at IS NULL
		  AND payment_date BETWEEN '2026-01-01' AND '2026-12-31') * 100)::bigint`
	// revenueCardFactsCents is the same for the card method.
	revenueCardFactsCents = `SELECT ((SELECT COALESCE(SUM(amount), 0) FROM payments
		WHERE invoice_id IS NOT NULL AND status = 'paid' AND deleted_at IS NULL AND method_type = 'card'
		  AND payment_date BETWEEN '2026-01-01' AND '2026-12-31') * 100)::bigint`
)

func rowsPlusUnassigned(p model.SalesBreakdownPage) model.SalesBreakdownAmounts {
	var sum model.SalesBreakdownAmounts
	for _, r := range p.Rows {
		for i := range sum.Months {
			sum.Months[i] += r.Months[i]
		}
		sum.Total += r.Total
	}
	if p.Unassigned != nil {
		for i := range sum.Months {
			sum.Months[i] += p.Unassigned.Months[i]
		}
		sum.Total += p.Unassigned.Total
	}
	return sum
}

func TestPageEveryTypeAndGroupingAgreesWithTheFacts(t *testing.T) {
	e := newEnv(t)
	facts := map[model.SalesBreakdownType]model.Money{
		model.SalesBreakdownForecast: model.Money(scalar[int64](t, e, forecastFactsCents)),
		model.SalesBreakdownRevenue:  model.Money(scalar[int64](t, e, revenueFactsCents)),
	}
	require.Equal(t, model.Money(185740), facts[model.SalesBreakdownForecast])
	require.Equal(t, model.Money(82106), facts[model.SalesBreakdownRevenue])

	for _, ty := range model.SalesBreakdownTypes {
		for _, by := range model.SalesBreakdownBys {
			t.Run(fmt.Sprintf("%s by %s", ty, by), func(t *testing.T) {
				page := e.page(t, filter(ty, by, time.UTC))

				require.Equal(t, int64(len(page.Rows)), page.Summary.Count)
				var months model.Money
				for _, m := range page.Summary.Months {
					months += m
				}
				require.Equal(t, page.Summary.Total, months, "the months add up to the total")

				switch by {
				case model.SalesBreakdownByItem:
					// the biggest line takes the rounding remainder, so the shares add up to the facts exactly
					require.Equal(t, rowsPlusUnassigned(page), page.Summary.SalesBreakdownAmounts)
					require.Equal(t, facts[ty], page.Summary.Total)
				default:
					require.Equal(t, facts[ty], page.Summary.Total)
					require.Equal(t, rowsPlusUnassigned(page), page.Summary.SalesBreakdownAmounts,
						"a single-valued grouping: rows and unassigned add up to the total")
				}
			})
		}
	}
}

func TestPageSeedFigures(t *testing.T) {
	e := newEnv(t)

	t.Run("forecast by client", func(t *testing.T) {
		page := e.page(t, filter(model.SalesBreakdownForecast, model.SalesBreakdownByClient, time.UTC))
		require.Nil(t, page.Unassigned, "every amount has a client")
		var saliba model.SalesBreakdownRow
		for _, r := range page.Rows {
			if r.Name == "William Saliba" {
				saliba = r
			}
		}
		require.NotNil(t, saliba.AccountNumber)
		require.Equal(t, "5001", *saliba.AccountNumber)
		require.Equal(t, model.Money(97500), saliba.Months[9], "October")
		require.Equal(t, model.Money(97500), saliba.Total)
	})

	t.Run("revenue by payment method", func(t *testing.T) {
		f := filter(model.SalesBreakdownRevenue, model.SalesBreakdownByClient, time.UTC)
		f.Methods = []model.PaymentMethod{model.MethodCard}
		page := e.page(t, f)
		require.Equal(t, model.Money(scalar[int64](t, e, revenueCardFactsCents)), page.Summary.Total)
	})
}

func TestPageForecastCountsOnlyScheduledLiveJobs(t *testing.T) {
	e := newEnv(t)
	before := e.page(t, filter(model.SalesBreakdownForecast, model.SalesBreakdownByClient, time.UTC)).Summary.Total

	for _, sql := range []string{
		`INSERT INTO jobs (customer_id, location_id, service_type_id, status, scheduled_at, invoice_value)
		 SELECT customer_id, location_id, service_type_id, 'cancelled', '2026-10-10 08:00+00', 1000 FROM jobs LIMIT 1`,
		`INSERT INTO jobs (customer_id, location_id, service_type_id, status, scheduled_at, invoice_value, deleted_at)
		 SELECT customer_id, location_id, service_type_id, 'confirmed', '2026-10-10 08:00+00', 1000, now() FROM jobs LIMIT 1`,
		`INSERT INTO jobs (customer_id, location_id, service_type_id, status, invoice_value)
		 SELECT customer_id, location_id, service_type_id, 'confirmed', 1000 FROM jobs LIMIT 1`,
		`INSERT INTO jobs (customer_id, location_id, service_type_id, status, scheduled_at, invoice_value)
		 SELECT customer_id, location_id, service_type_id, 'confirmed', '2027-01-01 00:00+00', 1000 FROM jobs LIMIT 1`,
	} {
		_, err := e.pool.Exec(context.Background(), sql)
		require.NoError(t, err)
	}

	after := e.page(t, filter(model.SalesBreakdownForecast, model.SalesBreakdownByClient, time.UTC)).Summary.Total
	require.Equal(t, before, after, "cancelled, deleted, unscheduled and next year's jobs are not forecast")
}

func TestPageRevenueCountsOnlyPaidInvoicePayments(t *testing.T) {
	e := newEnv(t)
	before := e.page(t, filter(model.SalesBreakdownRevenue, model.SalesBreakdownByClient, time.UTC)).Summary.Total

	_, err := e.pool.Exec(context.Background(), `INSERT INTO payments (customer_id, invoice_id, method_type, amount, payment_date, status)
		SELECT customer_id, id, 'cash', 500, '2026-10-20', 'pending' FROM billing_documents WHERE document_number = '85031'`)
	require.NoError(t, err)

	after := e.page(t, filter(model.SalesBreakdownRevenue, model.SalesBreakdownByClient, time.UTC)).Summary.Total
	require.Equal(t, before, after, "a pending payment is not revenue")
	require.Equal(t, model.Money(scalar[int64](t, e, revenueFactsCents)), after, "credit payments are left out")
}

func TestPageForecastMonthsAreReadInTheBusinessTimeZone(t *testing.T) {
	e := newEnv(t)
	_, err := e.pool.Exec(context.Background(), `INSERT INTO jobs (customer_id, location_id, service_type_id, status, scheduled_at, invoice_value)
		SELECT c.id, l.id, (SELECT min(id) FROM service_types), 'confirmed', '2026-10-31 23:30+00', 7.77
		FROM customers c JOIN service_locations l ON l.customer_id = c.id WHERE c.account_number = '5002'`)
	require.NoError(t, err)

	alaba := func(loc *time.Location) model.SalesBreakdownRow {
		f := filter(model.SalesBreakdownForecast, model.SalesBreakdownByClient, loc)
		f.Search = "Alaba"
		page := e.page(t, f)
		require.Len(t, page.Rows, 1)
		return page.Rows[0]
	}

	require.Equal(t, model.Money(777), alaba(time.UTC).Months[9], "October in UTC")
	require.Equal(t, model.Money(777), alaba(time.FixedZone("UTC+7", 7*3600)).Months[10], "already November in UTC+7")
}

func TestPageGroupAndSearchFiltersDropTheUnassignedLine(t *testing.T) {
	e := newEnv(t)
	saliba := scalar[int64](t, e, `SELECT id FROM customers WHERE account_number = '5001'`)

	f := filter(model.SalesBreakdownRevenue, model.SalesBreakdownByClient, time.UTC)
	f.GroupIDs = []int64{saliba}
	byGroup := e.page(t, f)

	f = filter(model.SalesBreakdownRevenue, model.SalesBreakdownByClient, time.UTC)
	f.Search = "saliba"
	bySearch := e.page(t, f)

	for _, page := range []model.SalesBreakdownPage{byGroup, bySearch} {
		require.Len(t, page.Rows, 1)
		require.Nil(t, page.Unassigned)
		require.Equal(t, page.Rows[0].SalesBreakdownAmounts, page.Summary.SalesBreakdownAmounts, "the summary covers the kept groups only")
	}

	t.Run("a client by account number, wildcards literal", func(t *testing.T) {
		f := filter(model.SalesBreakdownForecast, model.SalesBreakdownByClient, time.UTC)
		f.Search = "5001"
		require.Len(t, e.page(t, f).Rows, 1)
		f.Search = "%"
		require.Empty(t, e.page(t, f).Rows)
	})
}

func TestPageItemSharesFollowTheInvoiceLines(t *testing.T) {
	e := newEnv(t)
	// 85000 (65.00) has a Bi-Monthly Service line of 65.00 and two Travel Fees of 20.00: a 10.00 payment on it is
	// split 10 * 65/85 = 7.65 and 10 * 20/85 = 2.35, the two September cells of the seed.
	page := e.page(t, filter(model.SalesBreakdownRevenue, model.SalesBreakdownByItem, time.UTC))

	sep := map[string]model.Money{}
	for _, r := range page.Rows {
		sep[r.Name] = r.Months[8]
	}
	require.Equal(t, model.Money(765), sep["Bi-Monthly Service"])
	require.Equal(t, model.Money(235), sep["Travel Fee"])
}

func TestPageKeysetPagingReproducesTheUnpagedOrderForEverySort(t *testing.T) {
	e := newEnv(t)

	for _, ty := range model.SalesBreakdownTypes {
		for _, by := range []model.SalesBreakdownBy{model.SalesBreakdownByClient, model.SalesBreakdownByItem} {
			for _, key := range model.SalesBreakdownSortKeysFor(by) {
				for _, desc := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s %s %s desc=%v", ty, by, key, desc), func(t *testing.T) {
						f := filter(ty, by, time.UTC)
						all, err := e.repo.Page(context.Background(), query(f, key, desc, 1000), false)
						require.NoError(t, err)
						require.GreaterOrEqual(t, len(all.Rows), 3)

						var got []int64
						var after *model.SalesBreakdownCursor
						for range len(all.Rows) + 2 {
							q := query(f, key, desc, 2)
							q.After = after
							page, err := e.repo.Page(context.Background(), q, false)
							require.NoError(t, err)
							rows := page.Rows
							more := len(rows) > 2
							if more {
								rows = rows[:2]
							}
							for _, r := range rows {
								got = append(got, r.ID)
							}
							if !more {
								break
							}
							last := rows[len(rows)-1]
							after = &model.SalesBreakdownCursor{SortValue: last.SortValue, ID: last.ID}
						}

						want := make([]int64, len(all.Rows))
						for i, r := range all.Rows {
							want[i] = r.ID
						}
						require.Equal(t, want, got)
					})
				}
			}
		}
	}
}

func TestPageRejectsInvalidQueries(t *testing.T) {
	e := newEnv(t)

	measured := filter(model.SalesBreakdownForecast, model.SalesBreakdownByClient, time.UTC)
	measured.Measure = model.SalesBreakdownCollected
	noYear := filter(model.SalesBreakdownRevenue, model.SalesBreakdownByClient, time.UTC)
	noYear.YearFrom = time.Time{}

	tests := []struct {
		name string
		q    model.SalesBreakdownQuery
	}{
		{"unknown type", query(filter("budget", model.SalesBreakdownByClient, time.UTC), model.SalesBreakdownSortName, false, 10)},
		{"unknown grouping", query(filter(model.SalesBreakdownRevenue, "region", time.UTC), model.SalesBreakdownSortName, false, 10)},
		{"unknown sort key", query(filter(model.SalesBreakdownRevenue, model.SalesBreakdownByClient, time.UTC), "name; DROP TABLE jobs", false, 10)},
		{"account number outside clients", query(filter(model.SalesBreakdownRevenue, model.SalesBreakdownByItem, time.UTC), model.SalesBreakdownSortAccountNumber, false, 10)},
		{"a measure on the forecast", query(measured, model.SalesBreakdownSortName, false, 10)},
		{"no year", query(noYear, model.SalesBreakdownSortName, false, 10)},
		{"no limit", query(filter(model.SalesBreakdownRevenue, model.SalesBreakdownByClient, time.UTC), model.SalesBreakdownSortName, false, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := e.repo.Page(context.Background(), tt.q, true)
			require.ErrorIs(t, err, repository.ErrInvalidQuery)
		})
	}
}

func TestGroupOptions(t *testing.T) {
	e := newEnv(t)

	opts, err := e.repo.GroupOptions(context.Background())

	require.NoError(t, err)
	require.NotEmpty(t, opts.ServiceTypes)
	require.NotEmpty(t, opts.Items)
}

// addInvoice inserts a sent, job-less invoice of customer 5002 in October 2026 with the given total and returns its id.
func (e env) addInvoice(t *testing.T, number string, total float64) int64 {
	t.Helper()
	return scalar[int64](t, e, `INSERT INTO billing_documents (parent_type, document_number, customer_id, document_date, total, status)
		SELECT 'invoice', $1, id, '2026-10-10', $2, 'sent' FROM customers WHERE account_number = '5002' RETURNING id`, number, total)
}

func TestPageItemSharesOfAnUnevenSplitAddUpToTheAmount(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	// 10.00 paid on an invoice of three equal lines: thirds do not round to the cent, the first line takes the cent over
	invoice := e.addInvoice(t, "R-1", 30)
	for _, name := range []string{"Item A", "Item B", "Item C"} {
		_, err := e.pool.Exec(ctx, `INSERT INTO items (name) VALUES ($1)`, name)
		require.NoError(t, err)
		_, err = e.pool.Exec(ctx, `INSERT INTO invoice_items (invoice_id, item_id, line_total)
			SELECT $1, id, 10 FROM items WHERE name = $2`, invoice, name)
		require.NoError(t, err)
	}
	_, err := e.pool.Exec(ctx, `INSERT INTO payments (customer_id, invoice_id, method_type, amount, payment_date, status)
		SELECT customer_id, id, 'cash', 10, '2026-12-05', 'paid' FROM billing_documents WHERE id = $1`, invoice)
	require.NoError(t, err)

	page := e.page(t, filter(model.SalesBreakdownRevenue, model.SalesBreakdownByItem, time.UTC))
	dec := map[string]model.Money{}
	for _, r := range page.Rows {
		dec[r.Name] = r.Months[11]
	}

	require.Equal(t, model.Money(334), dec["Item A"], "the lowest id among equal lines takes the remainder")
	require.Equal(t, model.Money(333), dec["Item B"])
	require.Equal(t, model.Money(333), dec["Item C"])
	require.Equal(t, model.Money(1000), dec["Item A"]+dec["Item B"]+dec["Item C"])
	byClient := e.page(t, filter(model.SalesBreakdownRevenue, model.SalesBreakdownByClient, time.UTC))
	require.Equal(t, byClient.Summary.Total, page.Summary.Total, "the item grouping totals the same as clients")
}
