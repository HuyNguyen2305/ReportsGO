//go:build integration

package schema_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"reportsgo/tests/integration/testdb"
)

func TestMigrationsRoundTrip(t *testing.T) {
	dbURL := testdb.NewDatabase(t)
	m := testdb.NewMigrator(t, dbURL)

	require.NoError(t, m.Up())
	require.NoError(t, m.Down())
	require.NoError(t, m.Up())
}

// seed inserts one row in every table and returns the ids needed by other tests.
type seeded struct {
	customerID, invoiceID, estimateID int64
}

func seed(t *testing.T, pool *pgxpool.Pool) seeded {
	t.Helper()
	ctx := context.Background()

	var s seeded
	var serviceID, locationID, jobID, recurringID int64

	insert := func(dst *int64, sql string, args ...any) {
		t.Helper()
		require.NoError(t, pool.QueryRow(ctx, sql+" RETURNING id", args...).Scan(dst))
	}

	insert(&serviceID, `INSERT INTO service_types (name) VALUES ('Bi-Monthly Service')`)
	insert(&s.customerID, `INSERT INTO customers (account_number, display_name) VALUES ('5001', 'William Saliba')`)
	_, err := pool.Exec(ctx, `INSERT INTO customer_phones (customer_id, number) VALUES ($1, '012222222')`, s.customerID)
	require.NoError(t, err)
	insert(&locationID, `INSERT INTO service_locations (customer_id, address_line1) VALUES ($1, 'West Loop 1604 South')`, s.customerID)
	insert(&jobID, `INSERT INTO jobs (customer_id, location_id, service_type_id, invoice_value) VALUES ($1, $2, $3, 65)`, s.customerID, locationID, serviceID)

	insert(&recurringID, `INSERT INTO recurring_invoices (customer_id, job_id, frequency_unit, weekday, occurrences, total_value, started_on)
		VALUES ($1, $2, 'week', 4, 3, 65, '2026-09-14')`, s.customerID, jobID)
	insert(&s.invoiceID, `INSERT INTO billing_documents (document_number, customer_id, job_id, document_date, total)
		VALUES ('84936', $1, $2, '2026-10-26', 65)`, s.customerID, jobID)
	_, err = pool.Exec(ctx, `UPDATE recurring_invoices SET next_invoice_id = $1, next_invoice_date = '2026-10-29' WHERE id = $2`, s.invoiceID, recurringID)
	require.NoError(t, err)

	insert(&s.estimateID, `INSERT INTO billing_documents (parent_type, document_number, customer_id, document_date, total)
		VALUES ('estimate', '123187', $1, '2026-10-20', 24.40)`, s.customerID)
	return s
}

func TestSchemaAcceptsOneRowPerTable(t *testing.T) {
	pool := testdb.MigratedPool(t)
	s := seed(t, pool)

	_, err := pool.Exec(context.Background(),
		`INSERT INTO payments (customer_id, invoice_id, method_type, card_brand, card_last4, amount, payment_date)
		 VALUES ($1, $2, 'card', 'Credit', '4242', 65, '2026-10-16')`, s.customerID, s.invoiceID)
	require.NoError(t, err)
}

func TestUniqueConstraints(t *testing.T) {
	pool := testdb.MigratedPool(t)
	s := seed(t, pool)

	tests := []struct {
		name string
		sql  string
		args []any
	}{
		{"account number", `INSERT INTO customers (account_number, display_name) VALUES ('5001', 'Dup')`, nil},
		{"invoice number", `INSERT INTO billing_documents (document_number, customer_id, document_date) VALUES ('84936', $1, '2026-10-01')`, []any{s.customerID}},
		{"estimate number", `INSERT INTO billing_documents (parent_type, document_number, customer_id, document_date) VALUES ('estimate', '123187', $1, '2026-10-01')`, []any{s.customerID}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(context.Background(), tt.sql, tt.args...)
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			require.Equal(t, "23505", pgErr.Code) // unique_violation
		})
	}
}

func TestPaymentsBelongToAnInvoice(t *testing.T) {
	pool := testdb.MigratedPool(t)
	s := seed(t, pool)

	_, err := pool.Exec(context.Background(),
		`INSERT INTO payments (customer_id, method_type, amount, payment_date) VALUES ($1, 'cash', 10, '2026-10-16')`, s.customerID)

	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "23502", pgErr.Code) // not_null_violation
}
