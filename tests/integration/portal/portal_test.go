//go:build integration

// Package portal_test checks the views in db/portal/reports_live.sql: ClientPortalGO's schema is created next to
// ReportsGO's, and the existing report queries run over the views.
package portal_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"reportsgo/internal/model"
	"reportsgo/internal/repository"
	"reportsgo/internal/seed"
	"reportsgo/tests/integration/testdb"
)

func poolFor(t *testing.T, dbURL, searchPath string) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(dbURL)
	require.NoError(t, err)
	if searchPath != "" {
		cfg.ConnConfig.RuntimeParams["search_path"] = searchPath
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func execFile(t *testing.T, pool *pgxpool.Pool, path string) {
	t.Helper()
	sql, err := os.ReadFile(path)
	require.NoError(t, err)
	_, err = pool.Exec(context.Background(), string(sql))
	require.NoError(t, err, path)
}

// world is one database holding ReportsGO's seeded tables in public, the portal's tables with a few rows in
// schema portal, and the views in reports_live.
type world struct {
	reports, portal, rj *pgxpool.Pool // rj is nil unless withRecurringJob ran
	url                 string
}

func newWorld(t *testing.T) world {
	t.Helper()
	ctx := context.Background()
	root := testdb.RepoRoot(t)
	portalMigrations := filepath.Join(root, "..", "ClientPortalGO", "migrations")
	if _, err := os.Stat(portalMigrations); err != nil {
		t.Skip("ClientPortalGO is not next to ReportsGO")
	}

	dbURL := testdb.NewDatabase(t)
	require.NoError(t, testdb.NewMigrator(t, dbURL).Up())
	public := poolFor(t, dbURL, "")
	script, err := seed.Load(filepath.Join(root, "db", "seed", "seed.sql"))
	require.NoError(t, err)
	require.NoError(t, seed.Run(ctx, public, script))

	_, err = public.Exec(ctx, `CREATE SCHEMA portal`)
	require.NoError(t, err)
	portal := poolFor(t, dbURL, "portal")
	files, err := filepath.Glob(filepath.Join(portalMigrations, "*.up.sql"))
	require.NoError(t, err)
	sort.Strings(files)
	for _, f := range files {
		execFile(t, portal, f)
	}
	// Jane's October 12 estimate became invoice 85001; a second estimate belongs to a cancelled booking.
	// The 1000-cent payment is made at 22:30 on October 12 in Chicago, which is already October 13 in UTC.
	_, err = portal.Exec(ctx, `
INSERT INTO customers (name, email, phone) VALUES ('Jane Doe', 'jane@example.com', '555-0100'), ('Lena Lead', 'lena@example.com', NULL);
INSERT INTO locations (customer_id, street, city, state, postal_code) VALUES (1, '1 Main St', 'Austin', 'TX', '78701');
INSERT INTO services (name, duration_minutes, price_cents) VALUES ('Weekly Service', 30, 4500);
INSERT INTO billing_documents (parent_type, number, customer_id, location_id, title, status, document_date, total_cents, converted_from_id)
VALUES ('estimate', 5001, 1, 1, 'Weekly Service', 'accepted', '2026-10-12', 4500, NULL),
       ('estimate', 5002, 1, 1, 'Weekly Service', 'declined', '2026-10-19', 4500, NULL);
INSERT INTO billing_documents (parent_type, number, customer_id, location_id, title, status, document_date, total_cents, amount_paid_cents, converted_from_id)
VALUES ('invoice', 85001, 1, 1, 'Weekly Service', 'partially_paid', '2026-10-12', 4500, 1500, 1);
INSERT INTO bookings (customer_id, location_id, service_id, estimate_id, starts_at, ends_at, cancelled_at)
VALUES (1, 1, 1, 1, '2026-10-12 14:00Z', '2026-10-12 14:30Z', NULL),
       (1, 1, 1, 2, '2026-10-19 14:00Z', '2026-10-19 14:30Z', now());
INSERT INTO work_orders (booking_id, customer_id, service_id, status) VALUES (1, 1, 1, 'completed'), (2, 1, 1, 'scheduled');
INSERT INTO payments (billing_document_id, amount_cents, paid_at, method, card_brand, card_last4)
VALUES (3, 1000, '2026-10-13 03:30:00Z', 'card', 'visa', '4242'), (3, 500, '2026-10-14 15:00:00Z', 'cash', NULL, NULL);
-- A weekly series of the service, every 2 weeks from Thursday October 1, ending after 6 jobs; its template has one line.
UPDATE services SET repeat_unit = 'weekly', repeat_every = 2, ends_kind = 'after', ends_after = 6 WHERE id = 1;
INSERT INTO booking_series (customer_id, location_id, service_id, first_starts_at, generated_through)
VALUES (1, 1, 1, '2026-10-01 14:00Z', '2026-10-01');
INSERT INTO service_items (service_id, position, name, quantity, unit_price_cents) VALUES (1, 1, 'Weekly Service', 2, 1500);
-- Two lines on invoice 85001: two of one item and one of another.
INSERT INTO billing_document_items (billing_document_id, position, name, quantity, unit_price_cents)
VALUES (3, 1, 'Weekly Service', 2, 1500), (3, 2, 'Travel Fee', 1, 1500);`)
	require.NoError(t, err)

	execFile(t, public, filepath.Join(root, "db", "portal", "reports_live.sql"))
	return world{reports: poolFor(t, dbURL, "reports_live,public"), portal: portal, url: dbURL}
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestReportsReadPortalData(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	october := func() (time.Time, time.Time) { return day(2026, 10, 1), day(2026, 10, 31) }

	t.Run("Total Sales has the portal invoice and nothing from the seed", func(t *testing.T) {
		from, to := october()
		page, err := repository.NewTotalSalesRepository(w.reports).Page(ctx, model.TotalSaleQuery{
			Filter: model.TotalSaleFilter{DateFrom: from, DateTo: to},
			Sort:   model.TotalSaleSort{Key: model.TotalSaleSortInvoiceNumber}, Limit: 100}, false)
		require.NoError(t, err)
		require.Len(t, page.Rows, 1)
		r := page.Rows[0]
		assert.Equal(t, "85001", r.InvoiceNumber)
		assert.Equal(t, "Jane Doe", r.CustomerName)
		assert.Equal(t, model.Money(4500), r.Amount)
		assert.Equal(t, model.TotalSalePartial, r.Status)
	})

	t.Run("a payment's status comes from the portal, and only paid ones are collected", func(t *testing.T) {
		_, err := w.portal.Exec(ctx, `INSERT INTO payments (billing_document_id, amount_cents, paid_at, method, card_brand, card_last4, status)
			VALUES (3, 700, '2026-10-15 15:00:00Z', 'card', 'visa', '4242', 'failed'),
			       (3, 800, '2026-10-16 15:00:00Z', 'card', 'visa', '4242', 'refunded')`)
		require.NoError(t, err)
		from, to := october()
		all, err := repository.NewPaymentRepository(w.reports).Page(ctx, model.PaymentQuery{
			Filter: model.PaymentFilter{DateFrom: from, DateTo: to},
			Sort:   model.PaymentSort{Key: model.PaymentSortDate}, Limit: 100}, false)
		require.NoError(t, err)
		var got []string
		for _, r := range all.Rows {
			got = append(got, string(r.Status))
		}
		assert.ElementsMatch(t, []string{"paid", "paid", "failed", "refunded"}, got, "the Payments report shows every status")

		collected, err := repository.NewPaymentsCollectedRepository(w.reports).Page(ctx, model.PaymentCollectedQuery{
			Filter: model.PaymentCollectedFilter{DateFrom: from, DateTo: to},
			Sort:   model.PaymentCollectedSort{Key: model.PaymentCollectedSortDate}, Limit: 100}, false)
		require.NoError(t, err)
		assert.Len(t, collected.Rows, 2, "failed and refunded payments are not collected")
		_, err = w.portal.Exec(ctx, `DELETE FROM payments WHERE status <> 'paid'`)
		require.NoError(t, err)
	})

	t.Run("Payments Collected has the method and card, and dates payments in the business timezone", func(t *testing.T) {
		from, to := october()
		page, err := repository.NewPaymentsCollectedRepository(w.reports).Page(ctx, model.PaymentCollectedQuery{
			Filter: model.PaymentCollectedFilter{DateFrom: from, DateTo: to},
			Sort:   model.PaymentCollectedSort{Key: model.PaymentCollectedSortDate}, Limit: 100}, false)
		require.NoError(t, err)
		require.Len(t, page.Rows, 2)
		card, cash := page.Rows[0], page.Rows[1]
		assert.Equal(t, day(2026, 10, 12), card.Date, "22:30 on the 12th in Chicago is already the 13th in UTC")
		assert.Equal(t, model.Money(1000), card.Amount)
		assert.Equal(t, model.MethodCard, card.Method)
		require.NotNil(t, card.CardBrand)
		require.NotNil(t, card.CardLast4)
		assert.Equal(t, "visa", *card.CardBrand)
		assert.Equal(t, "4242", *card.CardLast4)
		assert.Equal(t, "85001", *card.InvoiceNumber)
		require.NotNil(t, card.ServiceState)
		assert.Equal(t, "TX", *card.ServiceState, "through the invoice's job and its location")
		assert.Equal(t, model.MethodCash, cash.Method)
		assert.Nil(t, cash.CardBrand)
		assert.Equal(t, day(2026, 10, 14), cash.Date)
	})

	t.Run("Invoices and Estimates", func(t *testing.T) {
		inv, err := repository.NewInvoiceRepository(w.reports).Page(ctx, model.InvoiceQuery{
			Sort: model.InvoiceSort{Key: model.SortInvoiceNumber}, Limit: 100}, false)
		require.NoError(t, err)
		assert.Len(t, inv.Rows, 1)
		est, err := repository.NewEstimateRepository(w.reports).Page(ctx, model.EstimateQuery{
			Sort: model.EstimateSort{Key: model.EstimateSortNumber}, Limit: 100}, false)
		require.NoError(t, err)
		assert.Len(t, est.Rows, 2)
	})

	t.Run("New Jobs lists each work order, a cancelled booking as cancelled", func(t *testing.T) {
		jobs, err := repository.NewJobRepository(w.reports).Page(ctx, model.JobQuery{
			Sort: model.JobSort{Key: model.JobSortCustomer}, Limit: 100}, false)
		require.NoError(t, err)
		var got []string
		for _, r := range jobs.Rows {
			got = append(got, strings.Join([]string{r.ServiceType, string(r.Status)}, ":"))
		}
		assert.ElementsMatch(t, []string{"Weekly Service:completed", "Weekly Service:cancelled"}, got)
	})

	t.Run("a job is booked online unless its booking says staff made it", func(t *testing.T) {
		jobs := func(online *bool) int {
			page, err := repository.NewJobRepository(w.reports).Page(ctx, model.JobQuery{
				Filter: model.JobFilter{BookedOnline: online},
				Sort:   model.JobSort{Key: model.JobSortCustomer}, Limit: 100}, false)
			require.NoError(t, err)
			return len(page.Rows)
		}
		yes, no := true, false
		assert.Equal(t, 2, jobs(&yes), "both portal bookings are online")
		assert.Zero(t, jobs(&no))

		_, err := w.portal.Exec(ctx, `UPDATE bookings SET source = 'staff' WHERE id = 1`)
		require.NoError(t, err)
		assert.Equal(t, 1, jobs(&yes))
		assert.Equal(t, 1, jobs(&no))
		_, err = w.portal.Exec(ctx, `UPDATE bookings SET source = 'online' WHERE id = 1`)
		require.NoError(t, err)
	})

	t.Run("a job's completion time comes from the work order", func(t *testing.T) {
		_, err := w.portal.Exec(ctx, `UPDATE work_orders SET completed_at = '2026-10-12T15:00:00Z' WHERE booking_id = 1`)
		require.NoError(t, err)

		page, err := repository.NewServiceLookupRepository(w.reports).Page(ctx, model.ServiceLookupQuery{
			Filter: model.ServiceLookupFilter{
				Statuses:      []model.JobStatus{model.JobCompleted},
				CompletedFrom: time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC), CompletedBefore: time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC),
			},
			Sort: model.ServiceLookupSort{Key: model.ServiceLookupSortCustomer}, Limit: 100}, false)
		require.NoError(t, err)
		assert.Len(t, page.Rows, 1, "only the work order completed that day")
	})

	t.Run("Accounts Aging counts the unpaid balance", func(t *testing.T) {
		page, err := repository.NewAccountsAgingRepository(w.reports).Page(ctx, model.AgingQuery{
			Filter: model.AgingFilter{AsOf: day(2026, 10, 31)},
			Sort:   model.AgingSort{Key: model.AgingSortCustomer}, Limit: 100}, false)
		require.NoError(t, err)
		require.Len(t, page.Rows, 1)
	})
}

func TestRecurringInvoicesComeFromBookingSeries(t *testing.T) {
	w := newWorld(t)

	page, err := repository.NewRecurringRepository(w.reports).Page(context.Background(), model.RecurringQuery{
		Sort: model.RecurringSort{Key: model.RecurringSortCustomer}, Limit: 100}, false)

	require.NoError(t, err)
	require.Len(t, page.Rows, 1)
	r := page.Rows[0]
	assert.Equal(t, "Jane Doe", r.CustomerName)
	assert.Equal(t, model.FrequencyWeek, r.Unit)
	assert.Equal(t, 2, r.Interval)
	require.NotNil(t, r.Weekday)
	assert.Equal(t, 4, *r.Weekday, "October 1 2026 is a Thursday")
	require.NotNil(t, r.Occurrences)
	assert.Equal(t, 6, *r.Occurrences)
	assert.Equal(t, model.RecurringActive, r.Status)
	assert.Equal(t, model.Money(3000), r.TotalValue, "2 x 15.00 from the template's line")
	assert.Equal(t, day(2026, 10, 1), r.StartedOn)
	require.NotNil(t, r.GeneratedThrough)
	assert.Equal(t, day(2026, 10, 1), *r.GeneratedThrough)
}

func TestVisitsBeforeASplitComeOffTheOccurrences(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	check := func(t *testing.T) {
		four, zero := 4, 0
		for _, tc := range []struct {
			name, rule string
			prior      int
			want       *int
		}{
			{"2 of the 6 visits came before the split", "ends_kind = 'after', ends_after = 6", 2, &four},
			{"a rule shortened below the visits already placed has none left", "ends_kind = 'after', ends_after = 6", 7, &zero},
			{"a rule without a count stays without one", "ends_kind = 'never', ends_after = NULL", 2, nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := w.portal.Exec(ctx, `UPDATE services SET `+tc.rule+` WHERE id = 1`)
				require.NoError(t, err)
				_, err = w.portal.Exec(ctx, `UPDATE booking_series SET prior_visits = $1 WHERE id = 1`, tc.prior)
				require.NoError(t, err)
				var got *int
				require.NoError(t, w.reports.QueryRow(ctx, `SELECT occurrences FROM recurring_invoices WHERE id = 1`).Scan(&got))
				assert.Equal(t, tc.want, got)
			})
		}
	}

	t.Run("portal views", check)
	w.withRecurringJob(t)
	t.Run("a series RecurringJob never saw", check)
}

func TestRecurringInvoiceOfATemplateWithoutLinesUsesItsPrice(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	_, err := w.portal.Exec(ctx, `DELETE FROM service_items WHERE service_id = 1`)
	require.NoError(t, err)

	page, err := repository.NewRecurringRepository(w.reports).Page(ctx, model.RecurringQuery{
		Sort: model.RecurringSort{Key: model.RecurringSortCustomer}, Limit: 100}, false)
	require.NoError(t, err)
	require.Len(t, page.Rows, 1)
	assert.Equal(t, model.Money(4500), page.Rows[0].TotalValue, "the template's 45.00 price, as it has no lines")
}

func TestInvoiceItemsComeFromBillingDocumentItems(t *testing.T) {
	w := newWorld(t)

	rows, err := w.reports.Query(context.Background(), `SELECT it.name, sum(l.line_total)::text
		FROM invoice_items l JOIN items it ON it.id = l.item_id GROUP BY it.name ORDER BY it.name`)
	require.NoError(t, err)
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var name, total string
		require.NoError(t, rows.Scan(&name, &total))
		got[name] = total
	}
	require.NoError(t, rows.Err())

	assert.Equal(t, map[string]string{"Travel Fee": "15.00", "Weekly Service": "30.00"}, got)
}

func TestLeadsAndOnlineBookingsAreDerivedFromBookings(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()

	t.Run("a customer who never booked is a lead; booking makes them active", func(t *testing.T) {
		rows, err := repository.NewInboundLeadRepository(w.reports).List(ctx, model.InboundLeadQuery{
			NameFormat: model.NameFirst, Sort: model.InboundLeadSort{Key: model.InboundLeadSortCustomer}, Limit: 100})
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, "Lena Lead", rows[0].CustomerName, "the portal keeps one name, so first_name shows the full one")
		assert.Nil(t, rows[0].Source, "the portal records no lead source")
	})

	t.Run("every portal job is an online booking, the cancelled one included", func(t *testing.T) {
		rows, err := repository.NewOnlineBookingRepository(w.reports).List(ctx, model.OnlineBookingQuery{
			NameFormat: model.NameFull, Sort: model.OnlineBookingSort{Key: model.OnlineBookingSortScheduledAt}, Limit: 100})
		require.NoError(t, err)
		var got []string
		for _, r := range rows {
			got = append(got, r.CustomerName+":"+string(r.Status))
		}
		assert.ElementsMatch(t, []string{"Jane Doe:completed", "Jane Doe:cancelled"}, got)
	})

	t.Run("the source filters have no choices", func(t *testing.T) {
		leads, err := repository.NewInboundLeadRepository(w.reports).LeadSources(ctx)
		require.NoError(t, err)
		assert.Empty(t, leads)
		online, err := repository.NewOnlineBookingRepository(w.reports).LeadSources(ctx)
		require.NoError(t, err)
		assert.Empty(t, online)
	})
}

// moreCustomers adds two more leads (no booking) and two customers with one booking each, so the restored reports
// have enough rows to sort, filter and page over a real database. The earlier test data has Jane (two jobs) and
// Lena (a lead).
func (w world) moreCustomers(t *testing.T) {
	t.Helper()
	_, err := w.portal.Exec(context.Background(), `
UPDATE customers SET created_at = '2026-10-10 12:00Z' WHERE name = 'Lena Lead';
INSERT INTO customers (name, email, phone, created_at) VALUES
  ('Aaron Lead', 'aaron@example.com', '555-0201', '2026-10-05 12:00Z'),
  ('Zed Lead', 'zed@example.com', NULL, '2026-10-20 12:00Z'),
  ('Ben Booked', 'ben@example.com', '555-0301', '2026-10-01 12:00Z'),
  ('Cara Booked', 'cara@example.com', NULL, '2026-10-01 12:00Z');
INSERT INTO locations (customer_id, street, city, state, postal_code)
  SELECT id, '2 Side St', 'Dallas', 'TX', '75001' FROM customers WHERE name = 'Ben Booked'
  UNION ALL SELECT id, '3 Hill Rd', 'Houston', 'TX', '77001' FROM customers WHERE name = 'Cara Booked';
INSERT INTO billing_documents (parent_type, number, customer_id, location_id, title, status, document_date, total_cents)
  SELECT 'estimate', 5100 + l.id, l.customer_id, l.id, 'Weekly Service', 'open', '2026-10-14', 4500 FROM locations l
  WHERE l.customer_id IN (SELECT id FROM customers WHERE name IN ('Ben Booked', 'Cara Booked'));
INSERT INTO bookings (customer_id, location_id, service_id, estimate_id, starts_at, ends_at)
  SELECT d.customer_id, d.location_id, 1, d.id,
         CASE c.name WHEN 'Ben Booked' THEN '2026-10-14 15:00Z'::timestamptz ELSE '2026-10-16 15:00Z'::timestamptz END,
         CASE c.name WHEN 'Ben Booked' THEN '2026-10-14 15:30Z'::timestamptz ELSE '2026-10-16 15:30Z'::timestamptz END
  FROM billing_documents d JOIN customers c ON c.id = d.customer_id WHERE c.name IN ('Ben Booked', 'Cara Booked');
INSERT INTO work_orders (booking_id, customer_id, service_id, status)
  SELECT b.id, b.customer_id, 1, 'scheduled' FROM bookings b
  WHERE b.customer_id IN (SELECT id FROM customers WHERE name IN ('Ben Booked', 'Cara Booked'));`)
	require.NoError(t, err)
}

func TestInboundLeadsFilterSortAndPage(t *testing.T) {
	w := newWorld(t)
	w.moreCustomers(t)
	ctx := context.Background()
	repo := repository.NewInboundLeadRepository(w.reports)
	list := func(f model.InboundLeadFilter, key model.InboundLeadSortKey, desc bool, limit int, after *model.InboundLeadCursor) []model.InboundLeadRow {
		t.Helper()
		rows, err := repo.List(ctx, model.InboundLeadQuery{Filter: f, NameFormat: model.NameFull,
			Sort: model.InboundLeadSort{Key: key, Desc: desc}, Limit: limit, After: after})
		require.NoError(t, err)
		return rows
	}
	names := func(rows []model.InboundLeadRow) []string {
		var out []string
		for _, r := range rows {
			out = append(out, r.CustomerName)
		}
		return out
	}
	all := model.InboundLeadFilter{}

	assert.Equal(t, []string{"Aaron Lead", "Lena Lead", "Zed Lead"}, names(list(all, model.InboundLeadSortCustomer, false, 10, nil)))
	assert.Equal(t, []string{"Aaron Lead", "Lena Lead", "Zed Lead"}, names(list(all, model.InboundLeadSortDateAdded, false, 10, nil)))
	assert.Equal(t, []string{"Zed Lead", "Lena Lead", "Aaron Lead"}, names(list(all, model.InboundLeadSortDateAdded, true, 10, nil)))

	t.Run("every sort key runs, and descending is the exact reverse of ascending", func(t *testing.T) {
		for _, key := range model.InboundLeadSortKeys {
			asc := names(list(all, key, false, 10, nil))
			desc := names(list(all, key, true, 10, nil))
			require.Len(t, asc, 3, key)
			for i := range asc {
				assert.Equal(t, asc[i], desc[len(desc)-1-i], key)
			}
		}
	})

	t.Run("search, date range and source filters", func(t *testing.T) {
		assert.Equal(t, []string{"Zed Lead"}, names(list(model.InboundLeadFilter{Search: "ZED"}, model.InboundLeadSortCustomer, false, 10, nil)))
		assert.Empty(t, list(model.InboundLeadFilter{Search: "%"}, model.InboundLeadSortCustomer, false, 10, nil), "LIKE wildcards are literal")
		assert.Equal(t, []string{"Aaron Lead"}, names(list(model.InboundLeadFilter{Search: "555-0201"}, model.InboundLeadSortCustomer, false, 10, nil)))
		assert.Equal(t, []string{"Lena Lead"}, names(list(model.InboundLeadFilter{CreatedFrom: day(2026, 10, 8), CreatedBefore: day(2026, 10, 15)},
			model.InboundLeadSortCustomer, false, 10, nil)))
		assert.Len(t, list(model.InboundLeadFilter{NoSource: true}, model.InboundLeadSortCustomer, false, 10, nil), 3, "no lead has a source")
		assert.Empty(t, list(model.InboundLeadFilter{LeadSourceIDs: []int64{1}}, model.InboundLeadSortCustomer, false, 10, nil))
	})

	t.Run("a customer who booked is no longer a lead", func(t *testing.T) {
		assert.NotContains(t, names(list(all, model.InboundLeadSortCustomer, false, 10, nil)), "Ben Booked")
	})

	t.Run("pages walk every row once", func(t *testing.T) {
		var got []string
		var after *model.InboundLeadCursor
		for range 5 {
			rows := list(all, model.InboundLeadSortCustomer, false, 2, after)
			if len(rows) > 2 {
				last := rows[1]
				after = &model.InboundLeadCursor{SortValue: last.SortValue, ID: last.ID}
				rows = rows[:2]
			} else {
				after = nil
			}
			got = append(got, names(rows)...)
			if after == nil {
				break
			}
		}
		assert.Equal(t, []string{"Aaron Lead", "Lena Lead", "Zed Lead"}, got)
	})
}

func TestOnlineBookingsFilterSortAndPage(t *testing.T) {
	w := newWorld(t)
	w.moreCustomers(t)
	ctx := context.Background()
	repo := repository.NewOnlineBookingRepository(w.reports)
	list := func(f model.OnlineBookingFilter, key model.OnlineBookingSortKey, desc bool, limit int, after *model.OnlineBookingCursor) []model.OnlineBookingRow {
		t.Helper()
		rows, err := repo.List(ctx, model.OnlineBookingQuery{Filter: f, NameFormat: model.NameFull,
			Sort: model.OnlineBookingSort{Key: key, Desc: desc}, Limit: limit, After: after})
		require.NoError(t, err)
		return rows
	}
	labels := func(rows []model.OnlineBookingRow) []string {
		var out []string
		for _, r := range rows {
			out = append(out, r.CustomerName+":"+string(r.Status))
		}
		return out
	}
	all := model.OnlineBookingFilter{}

	assert.Equal(t, []string{"Jane Doe:completed", "Ben Booked:unconfirmed", "Cara Booked:unconfirmed", "Jane Doe:cancelled"},
		labels(list(all, model.OnlineBookingSortScheduledAt, false, 10, nil)), "by appointment; Lena, a lead, has no job")

	t.Run("every sort key runs, and descending is the exact reverse of ascending", func(t *testing.T) {
		for _, key := range model.OnlineBookingSortKeys {
			asc := list(all, key, false, 10, nil)
			desc := list(all, key, true, 10, nil)
			require.Len(t, asc, 4, key)
			for i := range asc {
				assert.Equal(t, asc[i].ID, desc[len(desc)-1-i].ID, key)
			}
		}
	})

	t.Run("search, appointment range and source filters", func(t *testing.T) {
		assert.Equal(t, []string{"Ben Booked:unconfirmed"}, labels(list(model.OnlineBookingFilter{Search: "dallas"}, model.OnlineBookingSortScheduledAt, false, 10, nil)))
		assert.Equal(t, []string{"Cara Booked:unconfirmed"}, labels(list(model.OnlineBookingFilter{Search: "CARA@"}, model.OnlineBookingSortScheduledAt, false, 10, nil)))
		assert.Empty(t, list(model.OnlineBookingFilter{Search: "_"}, model.OnlineBookingSortScheduledAt, false, 10, nil), "LIKE wildcards are literal")
		assert.Equal(t, []string{"Ben Booked:unconfirmed", "Cara Booked:unconfirmed"},
			labels(list(model.OnlineBookingFilter{ScheduledFrom: day(2026, 10, 13), ScheduledBefore: day(2026, 10, 17)}, model.OnlineBookingSortScheduledAt, false, 10, nil)))
		assert.Len(t, list(model.OnlineBookingFilter{NoSource: true}, model.OnlineBookingSortScheduledAt, false, 10, nil), 4)
		assert.Empty(t, list(model.OnlineBookingFilter{LeadSourceIDs: []int64{1}}, model.OnlineBookingSortScheduledAt, false, 10, nil))
	})

	t.Run("pages walk every row once", func(t *testing.T) {
		var got []string
		var after *model.OnlineBookingCursor
		for range 6 {
			rows := list(all, model.OnlineBookingSortScheduledAt, false, 1, after)
			if len(rows) > 1 {
				after = &model.OnlineBookingCursor{SortValue: rows[0].SortValue, ID: rows[0].ID}
				rows = rows[:1]
			} else {
				after = nil
			}
			got = append(got, labels(rows)...)
			if after == nil {
				break
			}
		}
		assert.Equal(t, []string{"Jane Doe:completed", "Ben Booked:unconfirmed", "Cara Booked:unconfirmed", "Jane Doe:cancelled"}, got)
	})
}
