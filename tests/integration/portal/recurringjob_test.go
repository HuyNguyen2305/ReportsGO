//go:build integration

package portal_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"reportsgo/tests/integration/testdb"
)

// withRecurringJob adds the RecurringJob_Go tenant schema rj (built from its migrations, as the portal's own tests
// do) to the world and applies db/portal/reports_live_rj.sql over the views.
func (w *world) withRecurringJob(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	root := testdb.RepoRoot(t)
	dir := filepath.Join(root, "..", "RecurringJob_Go", "migrations")
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	require.NoError(t, err)
	if len(files) == 0 {
		t.Skip("RecurringJob_Go is not next to ReportsGO")
	}
	sort.Strings(files)
	_, err = w.portal.Exec(ctx, `CREATE SCHEMA rj`)
	require.NoError(t, err)
	rj := poolFor(t, w.url, "rj,public")
	for _, f := range files {
		execFile(t, rj, f)
	}
	execFile(t, rj, filepath.Join(root, "db", "portal", "reports_live_rj.sql"))
	w.rj = rj
}

// linkJobs links portal booking 1 (Oct 12, Chicago) and series 1 to RecurringJob jobs.
func (w world) linkJobs(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	// The portal ids are bigint, the
	// RecurringJob ones uuid.
	_, err := w.rj.Exec(ctx, `
INSERT INTO customers (id, name) VALUES ('00000000-0000-0000-0000-0000000000c1', 'Jane Doe');
INSERT INTO locations (id, customer_id, address_line1) VALUES ('00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000c1', '1 Main St');
INSERT INTO service_types (id, name) VALUES ('00000000-0000-0000-0000-0000000000e1', 'Weekly Service');
INSERT INTO jobs (id, customer_id, location_id, service_type_id, date, start_time, length_minutes, recurrence) VALUES
  ('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000e1', '2026-10-12', '09:00', 30, NULL),
  ('00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000e1', '2026-10-01', '09:00', 30,
   '{"frequency":"weekly","interval":3,"endsType":"on_date","endsOnDate":"2020-01-01"}');`)
	require.NoError(t, err)
	_, err = w.portal.Exec(ctx, `INSERT INTO recurringjob_links (kind, local_id, remote_id) VALUES
  ('booking', 1, '00000000-0000-0000-0000-0000000000b1'), ('series', 1, '00000000-0000-0000-0000-0000000000b2')`)
	require.NoError(t, err)
}

func TestRecurringJobStatusOverridesPortalStatus(t *testing.T) {
	w := newWorld(t)
	w.withRecurringJob(t)
	ctx := context.Background()
	status := func(q string, id int) string {
		t.Helper()
		var s string
		require.NoError(t, w.reports.QueryRow(ctx, q, id).Scan(&s))
		return s
	}
	jobStatus := func(id int) string { return status(`SELECT status::text FROM jobs WHERE id = $1`, id) }
	invoiceStatus := func(id int) string { return status(`SELECT status::text FROM billing_documents WHERE id = $1`, id) }

	t.Run("a portal row RecurringJob never saw keeps the portal status", func(t *testing.T) {
		assert.Equal(t, "completed", jobStatus(1))
		assert.Equal(t, "cancelled", jobStatus(2))
		assert.Equal(t, "partial_paid", invoiceStatus(3), "partially paid shows as partial_paid")
	})

	w.linkJobs(t)

	t.Run("a linked job with no occurrence yet keeps the portal status", func(t *testing.T) {
		assert.Equal(t, "completed", jobStatus(1))
	})

	t.Run("a cancelled occurrence cancels the job", func(t *testing.T) {
		_, err := w.rj.Exec(ctx, `INSERT INTO job_occurrences (job_id, occurrence_date, status)
			VALUES ('00000000-0000-0000-0000-0000000000b1', '2026-10-12', 'canceled')`)
		require.NoError(t, err)
		assert.Equal(t, "cancelled", jobStatus(1), "the portal said completed")
		assert.Equal(t, "cancelled", jobStatus(2), "an unlinked row is untouched")
	})

	t.Run("a voided and a paid RecurringJob invoice show as void and paid", func(t *testing.T) {
		insert := func(status string) {
			_, err := w.rj.Exec(ctx, `INSERT INTO customer_documents (type, status, customer_id, location_id, service_type_id, job_id, job_snapshot, occurrence_date)
				VALUES ('invoice', $1, '00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000e1',
				        '00000000-0000-0000-0000-0000000000b1', '{}', '2026-10-12')`, status)
			require.NoError(t, err)
		}
		insert("void")
		assert.Equal(t, "void", invoiceStatus(3))
		insert("draft") // the voided invoice freed the occurrence; the live invoice is read, and a draft overrides nothing
		assert.Equal(t, "partial_paid", invoiceStatus(3))
		_, err := w.rj.Exec(ctx, `UPDATE customer_documents SET status = 'sent', number = 'INV-1' WHERE status = 'draft'`)
		require.NoError(t, err)
		_, err = w.rj.Exec(ctx, `UPDATE customer_documents SET status = 'paid', paid_at = now() WHERE status = 'sent'`)
		require.NoError(t, err)
		assert.Equal(t, "paid", invoiceStatus(3))
	})

	t.Run("the series takes its repeat rule from the RecurringJob job", func(t *testing.T) {
		var unit, st string
		var interval int
		var occurrences *int
		var endsOn *string
		require.NoError(t, w.reports.QueryRow(ctx, `SELECT frequency_unit::text, frequency_interval, occurrences, ends_on::text, status::text
			FROM recurring_invoices WHERE id = 1`).Scan(&unit, &interval, &occurrences, &endsOn, &st))
		assert.Equal(t, "week", unit)
		assert.Equal(t, 3, interval, "the portal said every 2 weeks")
		assert.Nil(t, occurrences, "the portal said 6; the RecurringJob rule ends on a date")
		require.NotNil(t, endsOn)
		assert.Equal(t, "2020-01-01", *endsOn)
		assert.Equal(t, "ended", st, "its end date has passed")
	})

	t.Run("a linked series keeps the RecurringJob count, already less the visits before a split", func(t *testing.T) {
		_, err := w.portal.Exec(ctx, `UPDATE booking_series SET prior_visits = 2 WHERE id = 1`)
		require.NoError(t, err)
		_, err = w.rj.Exec(ctx, `UPDATE jobs SET recurrence = '{"frequency":"weekly","interval":2,"endsType":"after","endsAfterCount":4}'
			WHERE id = '00000000-0000-0000-0000-0000000000b2'`)
		require.NoError(t, err)

		var occurrences *int
		var through string
		require.NoError(t, w.reports.QueryRow(ctx, `SELECT occurrences, generated_through::text FROM recurring_invoices WHERE id = 1`).
			Scan(&occurrences, &through))
		require.NotNil(t, occurrences)
		assert.Equal(t, 4, *occurrences)
		assert.Equal(t, "2026-10-01", through)
	})
}

// Staff move the Oct 12 visit to Oct 14 and then to Oct 20, as RecurringJob does it: each move leaves a rescheduled row
// behind, takes unpaid invoices along and leaves paid ones.
func TestAMovedVisitIsReportedOnItsNewDay(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (world, func(string)) {
		w := newWorld(t)
		w.withRecurringJob(t)
		w.linkJobs(t)
		_, err := w.portal.Exec(ctx, `UPDATE work_orders SET status = 'scheduled' WHERE booking_id = 1`)
		require.NoError(t, err)
		return w, func(sql string) {
			t.Helper()
			_, err := w.rj.Exec(ctx, sql)
			require.NoError(t, err)
		}
	}
	const b1 = `'00000000-0000-0000-0000-0000000000b1'`
	const moveOnce = `INSERT INTO job_occurrences (job_id, occurrence_date, status, rescheduled_to) VALUES (` + b1 + `, '2026-10-12', 'rescheduled', '2026-10-14');
		INSERT INTO job_occurrences (job_id, occurrence_date, status, rescheduled_from) VALUES (` + b1 + `, '2026-10-14', 'unconfirmed', '2026-10-12')`
	const moveAgain = `UPDATE job_occurrences SET status = 'rescheduled', rescheduled_to = '2026-10-20' WHERE job_id = ` + b1 + ` AND occurrence_date = '2026-10-14';
		INSERT INTO job_occurrences (job_id, occurrence_date, status, rescheduled_from) VALUES (` + b1 + `, '2026-10-20', 'unconfirmed', '2026-10-14')`
	job := func(t *testing.T, w world, id int) (at, status string, completed *string) {
		t.Helper()
		require.NoError(t, w.reports.QueryRow(ctx, `SELECT to_char(scheduled_at AT TIME ZONE 'America/Chicago', 'YYYY-MM-DD HH24:MI'),
			status::text, to_char(completed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') FROM jobs WHERE id = $1`, id).Scan(&at, &status, &completed))
		return at, status, completed
	}
	invoice := func(day, status string) string {
		return `INSERT INTO customer_documents (type, status, customer_id, location_id, service_type_id, job_id, job_snapshot, occurrence_date, sent_at)
			SELECT 'invoice', 'sent', customer_id, location_id, service_type_id, id, '{}', '` + day + `', now() FROM jobs WHERE id = ` + b1 + `;
			UPDATE customer_documents SET status = '` + status + `', paid_at = CASE WHEN '` + status + `' = 'paid' THEN now() END WHERE occurrence_date = '` + day + `'`
	}
	invoiceStatus := func(t *testing.T, w world) (s string) {
		t.Helper()
		require.NoError(t, w.reports.QueryRow(ctx, `SELECT status::text FROM billing_documents WHERE id = 3`).Scan(&s))
		return s
	}

	t.Run("moved, moved again and completed", func(t *testing.T) {
		w, exec := setup(t)
		at, status, _ := job(t, w, 1)
		assert.Equal(t, []string{"2026-10-12 09:00", "unconfirmed"}, []string{at, status})

		exec(moveOnce)
		at, status, _ = job(t, w, 1)
		assert.Equal(t, []string{"2026-10-14 09:00", "unconfirmed"}, []string{at, status}, "the time of day stays as booked")

		exec(moveAgain)
		exec(`UPDATE job_occurrences SET status = 'completed', completed_at = '2026-10-20T16:00:00Z' WHERE occurrence_date = '2026-10-20'`)
		at, status, completed := job(t, w, 1)
		assert.Equal(t, []string{"2026-10-20 09:00", "completed"}, []string{at, status})
		require.NotNil(t, completed)
		assert.Equal(t, "2026-10-20", *completed)

		at, status, _ = job(t, w, 2)
		assert.Equal(t, []string{"2026-10-19 09:00", "cancelled"}, []string{at, status}, "the other visit is untouched")
		var jobs int
		require.NoError(t, w.reports.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&jobs))
		assert.Equal(t, 2, jobs, "a moved visit is still one job")
	})

	t.Run("cancelled on its new day", func(t *testing.T) {
		w, exec := setup(t)
		exec(moveOnce)
		exec(`UPDATE job_occurrences SET status = 'canceled' WHERE occurrence_date = '2026-10-14'`)
		_, status, _ := job(t, w, 1)
		assert.Equal(t, "cancelled", status)
	})

	t.Run("a move across a clock change keeps the time of day", func(t *testing.T) {
		w, exec := setup(t)
		exec(`INSERT INTO job_occurrences (job_id, occurrence_date, status, rescheduled_to) VALUES (` + b1 + `, '2026-10-12', 'rescheduled', '2026-11-09')`)
		at, _, _ := job(t, w, 1)
		assert.Equal(t, "2026-11-09 09:00", at)
	})

	t.Run("an invoice paid after the move is on the new day", func(t *testing.T) {
		w, exec := setup(t)
		exec(moveOnce)
		exec(moveAgain)
		exec(invoice("2026-10-20", "paid"))
		assert.Equal(t, "paid", invoiceStatus(t, w))
	})

	t.Run("an invoice paid before the move stays on the day it was paid", func(t *testing.T) {
		for _, day := range []string{"2026-10-12", "2026-10-14"} {
			w, exec := setup(t)
			exec(invoice(day, "paid"))
			exec(moveOnce)
			exec(moveAgain)
			assert.Equal(t, "paid", invoiceStatus(t, w), day)
		}
	})
}

func TestMissedCancellationsListsOpenMovedVisits(t *testing.T) {
	w := newWorld(t)
	w.withRecurringJob(t)
	w.linkJobs(t)
	ctx := context.Background()
	query, err := os.ReadFile(filepath.Join(testdb.RepoRoot(t), "db", "portal", "missed_cancellations.sql"))
	require.NoError(t, err)
	listed := func() []string {
		t.Helper()
		rows, err := w.reports.Query(ctx, string(query))
		require.NoError(t, err)
		got, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
			v, err := row.Values()
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%s %s %s|%s|%s", v[0].(time.Time).Format(time.DateOnly), v[1], v[2], v[4], v[7].(time.Time).Format(time.DateOnly)), nil
		})
		require.NoError(t, err)
		return got
	}
	portal := func(sql string) {
		t.Helper()
		_, err := w.portal.Exec(ctx, sql)
		require.NoError(t, err)
	}
	rj := func(sql string) {
		t.Helper()
		_, err := w.rj.Exec(ctx, sql)
		require.NoError(t, err)
	}
	for job, days := range map[string][2]string{"b1": {"2026-10-12", "2026-10-14"}, "b2": {"2026-10-01", "2026-10-03"}} {
		id := "'00000000-0000-0000-0000-0000000000" + job + "'"
		rj(`INSERT INTO job_occurrences (job_id, occurrence_date, status, rescheduled_to) VALUES (` + id + `, '` + days[0] + `', 'rescheduled', '` + days[1] + `');
			INSERT INTO job_occurrences (job_id, occurrence_date, status, rescheduled_from) VALUES (` + id + `, '` + days[1] + `', 'confirmed', '` + days[0] + `')`)
	}
	assert.Empty(t, listed(), "moved but not cancelled")

	portal(`UPDATE bookings SET cancelled_at = now() WHERE id = 1`)
	portal(`UPDATE booking_series SET ended_at = '2026-09-28 12:00Z' WHERE id = 1`)
	const address = "1 Main St, Austin, TX, 78701"
	series, booking := "2026-10-03 09:00 Jane Doe|"+address+"|2026-10-01", "2026-10-14 09:00 Jane Doe|"+address+"|2026-10-12"
	assert.Equal(t, []string{series, booking}, listed())

	portal(`UPDATE booking_series SET ended_at = '2026-10-05 12:00Z' WHERE id = 1`)
	assert.Equal(t, []string{booking}, listed(), "a series that had begun keeps its first visit")

	rj(`UPDATE job_occurrences SET status = 'canceled' WHERE occurrence_date = '2026-10-14'`)
	assert.Empty(t, listed(), "gone once staff cancel it")

	// Series 1 ended October 5. Its October 22 visit, never booked, was moved twice.
	const b2 = `'00000000-0000-0000-0000-0000000000b2'`
	rj(`INSERT INTO job_occurrences (job_id, occurrence_date, status, rescheduled_to, rescheduled_from) VALUES
		(` + b2 + `, '2026-10-22', 'rescheduled', '2026-10-24', NULL), (` + b2 + `, '2026-10-24', 'rescheduled', '2026-10-26', '2026-10-22');
		INSERT INTO job_occurrences (job_id, occurrence_date, status, rescheduled_from) VALUES (` + b2 + `, '2026-10-26', 'unconfirmed', '2026-10-24')`)
	later := "2026-10-26 09:00 Jane Doe|" + address + "|2026-10-22"
	assert.Equal(t, []string{later}, listed(), "due after the end, listed once by its first day")

	portal(`UPDATE booking_series SET ended_at = NULL WHERE id = 1`)
	assert.Empty(t, listed(), "the series still runs")
	portal(`UPDATE booking_series SET ended_at = '2026-10-05 12:00Z' WHERE id = 1`)

	portal(`UPDATE bookings SET series_id = 1, cancelled_at = NULL, starts_at = '2026-10-22 14:00Z', ends_at = '2026-10-22 14:30Z' WHERE id = 1`)
	assert.Empty(t, listed(), "a booked visit is kept when its series ends")
	portal(`UPDATE bookings SET cancelled_at = now() WHERE id = 1`)
	assert.Equal(t, []string{later}, listed(), "a booked one that was cancelled is listed once")
}

func TestAnInvoiceAfterARefund(t *testing.T) {
	w := newWorld(t)
	w.withRecurringJob(t)
	w.linkJobs(t)
	ctx := context.Background()
	// Every status is reached the way RecurringJob allows it: sent, paid, refunded.
	_, err := w.rj.Exec(ctx, `INSERT INTO customer_documents (type, status, customer_id, location_id, service_type_id, job_id, job_snapshot, occurrence_date, sent_at)
		SELECT 'invoice', 'sent', customer_id, location_id, service_type_id, id, '{}', '2026-10-12', now() FROM jobs WHERE id = '00000000-0000-0000-0000-0000000000b1';
		UPDATE customer_documents SET status = 'paid', paid_at = now()`)
	require.NoError(t, err)
	check := func(name, portalStatus string, paidCents int, want string) {
		t.Helper()
		_, err := w.portal.Exec(ctx, `UPDATE billing_documents SET status = $1, amount_paid_cents = $2 WHERE id = 3`, portalStatus, paidCents)
		require.NoError(t, err)
		var got string
		require.NoError(t, w.reports.QueryRow(ctx, `SELECT status::text FROM billing_documents WHERE id = 3`).Scan(&got))
		assert.Equal(t, want, got, name)
	}

	check("staff marked it paid, no refund", "partially_paid", 1500, "paid")
	_, err = w.portal.Exec(ctx, `INSERT INTO payments (billing_document_id, amount_cents, paid_at, method, status) VALUES (3, 3000, '2026-10-15 15:00Z', 'card', 'refunded')`)
	require.NoError(t, err)
	check("one of two payments refunded", "partially_paid", 1500, "partial_paid")

	_, err = w.rj.Exec(ctx, `UPDATE customer_documents SET status = 'refunded', refunded_at = now()`)
	require.NoError(t, err)
	check("all refunded", "open", 0, "void")
	check("partly paid again", "partially_paid", 1500, "partial_paid")
	check("paid again", "paid", 4500, "paid")
}
