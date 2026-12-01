//go:build integration

package schema_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"reportsgo/tests/integration/testdb"
)

// TestUnusedColumnsAreDropped pins migrations 000022 to 000024: no report reads these columns, so they must stay gone.
func TestUnusedColumnsAreDropped(t *testing.T) {
	pool := testdb.MigratedPool(t)

	for table, columns := range map[string][]string{
		"customers":         {"billing_email", "first_name", "last_name", "top_note", "lead_source_id", "booked_online", "status"},
		"customer_phones":   {"kind"},
		"jobs":              {"assigned_to", "in_work_pool", "tax_amount", "lead_source_id"},
		"payments":          {"credit_id", "received_by"},
		"billing_documents": {"recurring_invoice_id", "discount", "payment_terms_id", "signature_status", "frequency_label", "created_by", "archived_at"},
		"items":             {"unit_price", "active"},
		"invoice_items":     {"description", "quantity", "unit_price", "taxable"},
	} {
		for _, column := range columns {
			t.Run(table+"."+column, func(t *testing.T) {
				var n int
				require.NoError(t, pool.QueryRow(context.Background(),
					`SELECT count(*) FROM information_schema.columns
					 WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`, table, column).Scan(&n))
				require.Zero(t, n)
			})
		}
	}
}

// TestUnusedTablesAreDropped pins the tables of the dropped features.
func TestUnusedTablesAreDropped(t *testing.T) {
	pool := testdb.MigratedPool(t)

	for _, table := range []string{
		"users", "lead_sources", "payment_terms", "invoice_tags", "invoice_tag_links", "job_tags", "job_tag_links",
		"tax_rates", "invoice_tax_lines", "credits", "credit_applications", "customer_payment_methods",
	} {
		t.Run(table, func(t *testing.T) {
			var n int
			require.NoError(t, pool.QueryRow(context.Background(),
				`SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1`, table).Scan(&n))
			require.Zero(t, n)
		})
	}
}
