//go:build integration

package schema_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"reportsgo/tests/integration/testdb"
)

// Rolling back must not lose a partly paid invoice: it goes back to sent, which is still owed.
func TestPartialPaidMigrationRollsBackToSent(t *testing.T) {
	ctx := context.Background()
	dbURL := testdb.NewDatabase(t)
	m := testdb.NewMigrator(t, dbURL)
	require.NoError(t, m.Migrate(27))

	pool, err := pgxpool.New(ctx, dbURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	for _, stmt := range []string{
		`INSERT INTO customers (account_number, display_name) VALUES ('5001', 'William Saliba')`,
		`INSERT INTO billing_documents (parent_type, document_number, customer_id, document_date, total, status)
		 SELECT 'invoice', 'PP1', id, '2026-10-26', 65, 'partial_paid' FROM customers`,
	} {
		_, err := pool.Exec(ctx, stmt)
		require.NoError(t, err, stmt)
	}

	require.NoError(t, m.Migrate(26))
	var status string
	require.NoError(t, pool.QueryRow(ctx, `SELECT status::text FROM billing_documents WHERE document_number = 'PP1'`).Scan(&status))
	require.Equal(t, "sent", status)

	require.NoError(t, m.Migrate(27))
	_, err = pool.Exec(ctx, `UPDATE billing_documents SET status = 'partial_paid' WHERE document_number = 'PP1'`)
	require.NoError(t, err)
}
