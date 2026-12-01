//go:build integration

package schema_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"reportsgo/tests/integration/testdb"
)

// seededJobID returns the job created by seed.
func seededJobID(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	var id int64
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT id FROM jobs LIMIT 1`).Scan(&id))
	return id
}

func TestJobsDefaultToTheActiveTab(t *testing.T) {
	pool := testdb.MigratedPool(t)
	seed(t, pool)

	var deletedAt *string
	require.NoError(t, pool.QueryRow(context.Background(),
		`SELECT deleted_at::text FROM jobs WHERE id = $1`, seededJobID(t, pool)).Scan(&deletedAt))

	require.Nil(t, deletedAt)
}

func TestLocationsHaveACounty(t *testing.T) {
	pool := testdb.MigratedPool(t)
	s := seed(t, pool)
	ctx := context.Background()

	var county string
	require.NoError(t, pool.QueryRow(ctx, `SELECT county FROM service_locations WHERE customer_id = $1`, s.customerID).Scan(&county))
	require.Empty(t, county, "a county is optional")

	_, err := pool.Exec(ctx, `UPDATE service_locations SET county = 'Bexar County' WHERE customer_id = $1`, s.customerID)
	require.NoError(t, err)
}

func TestServiceLookupFiltersHaveIndexes(t *testing.T) {
	pool := testdb.MigratedPool(t)

	for _, name := range []string{
		"jobs_active_scheduled_idx", "service_locations_state_city_postal_idx",
	} {
		var n int
		require.NoError(t, pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_indexes WHERE indexname = $1`, name).Scan(&n))
		require.Equal(t, 1, n, name)
	}
}
