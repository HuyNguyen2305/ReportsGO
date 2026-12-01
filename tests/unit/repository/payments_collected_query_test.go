package repository_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"reportsgo/internal/model"
	"reportsgo/internal/repository"
)

func defaultPaymentCollectedQuery() model.PaymentCollectedQuery {
	return model.PaymentCollectedQuery{
		Sort:  model.PaymentCollectedSort{Key: model.PaymentCollectedSortDate, Desc: true},
		Limit: 50,
	}
}

func fullPaymentCollectedFilter() model.PaymentCollectedFilter {
	return model.PaymentCollectedFilter{
		DateFrom:    time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		DateTo:      time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC),
		Methods:     []model.PaymentMethod{model.MethodCard, model.MethodCheck},
		CustomerIDs: []int64{3, 5},
		Search:      "85004",
	}
}

const stateSQL = "NULLIF(sl.state, '')"

func TestBuildPaymentsCollectedListQueryDefault(t *testing.T) {
	stmt, err := repository.BuildPaymentsCollectedListQuery(defaultPaymentCollectedQuery())
	require.NoError(t, err)

	require.Contains(t, stmt.SQL, "FROM payments p")
	require.Contains(t, stmt.SQL, "JOIN customers c ON c.id = p.customer_id")
	require.Contains(t, stmt.SQL, "LEFT JOIN billing_documents i ON i.id = p.invoice_id")
	require.Contains(t, stmt.SQL, "LEFT JOIN jobs j ON j.id = i.job_id")
	require.Contains(t, stmt.SQL, "LEFT JOIN service_locations sl ON sl.id = j.location_id")
	require.NotContains(t, stmt.SQL, "users")
	require.NotContains(t, stmt.SQL, "invoice_tax_lines")
	require.Contains(t, stmt.SQL, "p.status = 'paid' AND p.deleted_at IS NULL", "only collected payments")
	require.Contains(t, stmt.SQL, "p.invoice_id IS NOT NULL")
	require.Contains(t, stmt.SQL, "ORDER BY p.payment_date DESC, p.id DESC")
	require.Contains(t, stmt.SQL, "LIMIT $1")
	require.Equal(t, []any{51}, stmt.Args, "one extra row is fetched to detect another page")
	requirePlaceholdersMatchArgs(t, stmt)
}

func TestBuildPaymentsCollectedListQuerySelectsTheDerivedColumns(t *testing.T) {
	stmt, err := repository.BuildPaymentsCollectedListQuery(defaultPaymentCollectedQuery())
	require.NoError(t, err)

	require.Contains(t, stmt.SQL, stateSQL)
	require.Contains(t, stmt.SQL, "(p.amount * 100)::bigint")
}

func TestBuildPaymentsCollectedListQueryEverySortKeyAndDirection(t *testing.T) {
	wantExpr := map[model.PaymentCollectedSortKey]struct{ expr, cast string }{
		model.PaymentCollectedSortPaymentFor:   {"lower(i.document_number)", "text"},
		model.PaymentCollectedSortCustomer:     {"lower(c.display_name)", "text"},
		model.PaymentCollectedSortMethod:       {"p.method_type::text", "text"},
		model.PaymentCollectedSortServiceState: {"lower(coalesce(" + stateSQL + ", ''))", "text"},
		model.PaymentCollectedSortDate:         {"p.payment_date", "date"},
		model.PaymentCollectedSortAmount:       {"p.amount", "numeric"},
	}
	require.Len(t, wantExpr, len(model.PaymentCollectedSortKeys), "every key must be covered by this test")

	for _, key := range model.PaymentCollectedSortKeys {
		want, ok := wantExpr[key]
		require.True(t, ok, "no expectation for sort key %s", key)

		for _, desc := range []bool{false, true} {
			dir, cmp := "ASC", ">"
			if desc {
				dir, cmp = "DESC", "<"
			}
			t.Run(string(key)+" "+dir, func(t *testing.T) {
				q := defaultPaymentCollectedQuery()
				q.Sort = model.PaymentCollectedSort{Key: key, Desc: desc}
				q.After = &model.PaymentCollectedCursor{SortValue: "x", ID: 7}

				stmt, err := repository.BuildPaymentsCollectedListQuery(q)
				require.NoError(t, err)

				require.Contains(t, stmt.SQL, "ORDER BY "+sortKeySQL(want.expr, want.cast)+" "+dir+", p.id "+dir)
				require.Contains(t, stmt.SQL, "("+sortKeySQL(want.expr, want.cast)+", p.id) "+cmp+" (($")
				require.Contains(t, stmt.SQL, "::text)::"+want.cast+", $")
				require.Contains(t, stmt.SQL, "AS sort_value")
				requirePlaceholdersMatchArgs(t, stmt)
			})
		}
	}
}

func TestBuildPaymentsCollectedListQueryFiltersAddClausesAndArgsInOrder(t *testing.T) {
	q := defaultPaymentCollectedQuery()
	q.Filter = fullPaymentCollectedFilter()
	q.After = &model.PaymentCollectedCursor{SortValue: "2026-10-12", ID: 9}

	stmt, err := repository.BuildPaymentsCollectedListQuery(q)
	require.NoError(t, err)

	require.Equal(t, []any{
		time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC),
		[]string{"card", "check"},
		[]int64{3, 5},
		"%85004%",
		"2026-10-12",
		int64(9),
		51,
	}, stmt.Args)

	for _, want := range []string{
		"p.payment_date >= $1::date",
		"p.payment_date <= $2::date",
		"p.method_type::text = ANY($3::text[])",
		"p.customer_id = ANY($4::bigint[])",
		"i.document_number ILIKE $5",
		"c.account_number ILIKE $5",
		"c.display_name ILIKE $5",
		"(($6::text)::date, $7::bigint)",
		"LIMIT $8",
	} {
		require.Contains(t, stmt.SQL, want)
	}
	requirePlaceholdersMatchArgs(t, stmt)
}

func TestBuildPaymentsCollectedListQueryEmptyFiltersAddNothingBeyondTheCollectedSet(t *testing.T) {
	stmt, err := repository.BuildPaymentsCollectedListQuery(defaultPaymentCollectedQuery())
	require.NoError(t, err)

	for _, absent := range []string{"payment_date >=", "payment_date <=", "method_type::text = ANY", "customer_id = ANY", "ILIKE", "(($"} {
		require.NotContains(t, stmt.SQL, absent)
	}
	require.Len(t, stmt.Args, 1)
}

func TestBuildPaymentsCollectedListQuerySearchEscapesLikeWildcards(t *testing.T) {
	tests := []struct{ search, want string }{
		{"85004", `%85004%`},
		{"50%", `%50\%%`},
		{"a_b", `%a\_b%`},
		{`%_\`, `%\%\_\\%`},
	}
	for _, tt := range tests {
		t.Run(tt.search, func(t *testing.T) {
			q := defaultPaymentCollectedQuery()
			q.Filter.Search = tt.search
			stmt, err := repository.BuildPaymentsCollectedListQuery(q)
			require.NoError(t, err)
			require.Equal(t, tt.want, stmt.Args[0])
			require.Contains(t, stmt.SQL, `ESCAPE '\'`)
		})
	}
}

func TestBuildPaymentsCollectedListQueryRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*model.PaymentCollectedQuery)
	}{
		{"unknown sort key", func(q *model.PaymentCollectedQuery) { q.Sort.Key = "id; DROP TABLE payments" }},
		{"another report's sort key", func(q *model.PaymentCollectedQuery) { q.Sort.Key = "payment_date" }},
		{"removed sort key", func(q *model.PaymentCollectedQuery) { q.Sort.Key = "staff" }},
		{"empty sort key", func(q *model.PaymentCollectedQuery) { q.Sort.Key = "" }},
		{"zero limit", func(q *model.PaymentCollectedQuery) { q.Limit = 0 }},
		{"negative limit", func(q *model.PaymentCollectedQuery) { q.Limit = -5 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := defaultPaymentCollectedQuery()
			tt.mutate(&q)
			_, err := repository.BuildPaymentsCollectedListQuery(q)
			require.ErrorIs(t, err, repository.ErrInvalidQuery)
		})
	}
}

func TestBuildPaymentsCollectedListQueryNeverPutsCallerTextInSQL(t *testing.T) {
	hostile := `'; DROP TABLE payments; --`
	q := defaultPaymentCollectedQuery()
	q.Filter.Search = hostile
	q.Filter.Methods = []model.PaymentMethod{model.PaymentMethod(hostile)}
	q.After = &model.PaymentCollectedCursor{SortValue: hostile, ID: 1}

	stmt, err := repository.BuildPaymentsCollectedListQuery(q)
	require.NoError(t, err)

	require.NotContains(t, stmt.SQL, "DROP")
	require.NotContains(t, stmt.SQL, hostile)
	flat := ""
	for _, a := range stmt.Args {
		flat += strings.ToLower(strings.TrimSpace(toString(a))) + "|"
	}
	require.Contains(t, flat, "drop table payments", "hostile text must travel as a bind argument")
	requirePlaceholdersMatchArgs(t, stmt)
}

func TestBuildPaymentsCollectedSummaryQuery(t *testing.T) {
	stmt := repository.BuildPaymentsCollectedSummaryQuery(fullPaymentCollectedFilter())

	require.Contains(t, stmt.SQL, "SELECT count(*)")
	require.Contains(t, stmt.SQL, "COALESCE(SUM(p.amount * 100), 0)::bigint")
	require.NotContains(t, stmt.SQL, "ORDER BY")
	require.NotContains(t, stmt.SQL, "LIMIT")
	requirePlaceholdersMatchArgs(t, stmt)
}

func TestPaymentsCollectedListAndSummaryShareTheSameFilterConditions(t *testing.T) {
	f := fullPaymentCollectedFilter()

	q := defaultPaymentCollectedQuery()
	q.Filter = f
	list, err := repository.BuildPaymentsCollectedListQuery(q)
	require.NoError(t, err)
	summary := repository.BuildPaymentsCollectedSummaryQuery(f)

	require.Equal(t, list.Args[:len(list.Args)-1], summary.Args)

	where := func(sql string) string {
		_, after, _ := strings.Cut(sql, "\nWHERE ")
		before, _, _ := strings.Cut(after, "\nORDER BY")
		return before
	}
	require.Equal(t, where(list.SQL), where(summary.SQL))
}
