//go:build integration

package seed_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"reportsgo/internal/seed"
	"reportsgo/tests/integration/testdb"
)

func loadScript(t *testing.T) string {
	t.Helper()
	script, err := seed.Load(filepath.Join(testdb.RepoRoot(t), "db", "seed", "seed.sql"))
	require.NoError(t, err)
	return script
}

func TestSeedIsIdempotentAndPopulatesEveryTable(t *testing.T) {
	ctx := context.Background()
	pool := testdb.MigratedPool(t)
	script := loadScript(t)

	require.NoError(t, seed.Run(ctx, pool, script))
	first, err := seed.Counts(ctx, pool)
	require.NoError(t, err)

	require.NoError(t, seed.Run(ctx, pool, script))
	second, err := seed.Counts(ctx, pool)
	require.NoError(t, err)

	require.Equal(t, first, second, "re-running the seed must give identical counts")
	for _, table := range seed.Tables {
		require.Positive(t, first[table], "table %s should have rows", table)
	}
	require.Equal(t, 40, first["jobs"], "29 original + 8 for the New Jobs report + 1 unscheduled + 2 in November")
	require.Equal(t, 20, first["customers"], "11 original + 8 for the New Customers report + #1 from the November screenshots")
	require.Equal(t, 10, first["customer_phones"], "4 original + 5 for the New Customers report + #1")
	require.Equal(t, 7, first["recurring_invoices"], "1 original + 6 for the Recurring Invoices report")
	require.Equal(t, 43, first["billing_documents"], "23 invoices + 20 estimates")
	require.Equal(t, 15, first["payments"], "10 original + 5 in other states")
	require.Equal(t, 7, first["items"], "5 service types + 2 extra items")
	require.Equal(t, 27, first["invoice_items"], "23 invoices + 4 extra lines")
}

func TestSeedRollsBackOnError(t *testing.T) {
	ctx := context.Background()
	pool := testdb.MigratedPool(t)
	require.NoError(t, seed.Run(ctx, pool, loadScript(t)))
	before, err := seed.Counts(ctx, pool)
	require.NoError(t, err)

	// TRUNCATE succeeds, then the invalid statement fails: nothing may be committed.
	err = seed.Run(ctx, pool, "TRUNCATE payments; SELECT * FROM no_such_table;")
	require.Error(t, err)

	after, err := seed.Counts(ctx, pool)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestSeededDataSupportsReportQueries(t *testing.T) {
	ctx := context.Background()
	pool := testdb.MigratedPool(t)
	require.NoError(t, seed.Run(ctx, pool, loadScript(t)))

	t.Run("billing documents split into invoices and estimates", func(t *testing.T) {
		counts := map[string]int{}
		rows, err := pool.Query(ctx, `SELECT parent_type::text, count(*) FROM billing_documents GROUP BY 1`)
		require.NoError(t, err)
		defer rows.Close()
		for rows.Next() {
			var kind string
			var n int
			require.NoError(t, rows.Scan(&kind, &n))
			counts[kind] = n
		}
		require.NoError(t, rows.Err())
		require.Equal(t, map[string]int{"invoice": 23, "estimate": 20}, counts, "19 original + 3 sent + 1 deleted invoices")
	})

	t.Run("october invoice total matches the screenshot filter", func(t *testing.T) {
		var n int
		require.NoError(t, pool.QueryRow(ctx,
			`SELECT count(*) FROM billing_documents
			  WHERE parent_type = 'invoice' AND document_date BETWEEN '2026-10-01' AND '2026-10-31' AND deleted_at IS NULL`).Scan(&n))
		require.Equal(t, 21, n, "18 original + 3 sent; the deleted invoice is excluded")
	})

	t.Run("recurring invoice points at its next invoice", func(t *testing.T) {
		var number string
		require.NoError(t, pool.QueryRow(ctx,
			`SELECT i.document_number FROM recurring_invoices r JOIN billing_documents i ON i.id = r.next_invoice_id ORDER BY r.id LIMIT 1`).Scan(&number))
		require.Equal(t, "84890", number)
	})
}
