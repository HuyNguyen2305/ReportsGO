//go:build integration

package portal_test

import (
	"context"
	"path/filepath"
	"sort"
	"testing"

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

	// Booking 1 (Oct 12, Chicago) and series 1 are linked to RecurringJob jobs; the portal ids are bigint, the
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
}
