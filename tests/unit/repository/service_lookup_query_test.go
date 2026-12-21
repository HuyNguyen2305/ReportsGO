package repository_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"reportsgo/internal/model"
	"reportsgo/internal/repository"
)

func serviceLookupQuery(f model.ServiceLookupFilter, key model.ServiceLookupSortKey, desc bool) model.ServiceLookupQuery {
	return model.ServiceLookupQuery{Filter: f, Sort: model.ServiceLookupSort{Key: key, Desc: desc}, Limit: 50}
}

func fullServiceLookupFilter() model.ServiceLookupFilter {
	return model.ServiceLookupFilter{
		Tab:             model.ServiceLookupActive,
		ScheduledFrom:   time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		ScheduledBefore: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		Statuses:        []model.JobStatus{model.JobConfirmed, model.JobCompleted},
		ServiceTypeIDs:  []int64{3, 4},
		Search:          "elm",
	}
}

func TestBuildServiceLookupListQueryFilters(t *testing.T) {
	stmt, err := repository.BuildServiceLookupListQuery(serviceLookupQuery(fullServiceLookupFilter(), model.ServiceLookupSortScheduledAt, false))
	require.NoError(t, err)

	require.Contains(t, stmt.SQL, "(j.deleted_at IS NULL)")
	require.Contains(t, stmt.SQL, "j.scheduled_at >= $1::timestamptz")
	require.Contains(t, stmt.SQL, "j.scheduled_at < $2::timestamptz")
	require.Contains(t, stmt.SQL, "j.status::text = ANY($3::text[])")
	require.Contains(t, stmt.SQL, "j.service_type_id = ANY($4::bigint[])")
	require.Contains(t, stmt.SQL, "sl.address_line1 ILIKE $5 ESCAPE '\\'")
	require.Equal(t, []any{
		time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		[]string{"confirmed", "completed"}, []int64{3, 4}, "%elm%", 51,
	}, stmt.Args)
	requirePlaceholdersMatchArgs(t, stmt)
}

func TestBuildServiceLookupQueriesFilterByCompletionTime(t *testing.T) {
	f := model.ServiceLookupFilter{
		CompletedFrom:   time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		CompletedBefore: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		Statuses:        []model.JobStatus{model.JobCompleted},
	}
	list, err := repository.BuildServiceLookupListQuery(serviceLookupQuery(f, model.ServiceLookupSortScheduledAt, false))
	require.NoError(t, err)
	summary, err := repository.BuildServiceLookupSummaryQuery(f)
	require.NoError(t, err)
	daily, err := repository.BuildServiceLookupDailyQuery(f)
	require.NoError(t, err)

	for name, stmt := range map[string]repository.Statement{"list": list, "summary": summary, "daily": daily} {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, stmt.SQL, "j.completed_at >= $", "a job with no completion time never matches")
			require.Contains(t, stmt.SQL, "j.completed_at < $")
			require.Contains(t, stmt.Args, f.CompletedFrom)
			require.Contains(t, stmt.Args, f.CompletedBefore)
			requirePlaceholdersMatchArgs(t, stmt)
		})
	}

	t.Run("open sides add no condition", func(t *testing.T) {
		stmt, err := repository.BuildServiceLookupListQuery(serviceLookupQuery(model.ServiceLookupFilter{}, model.ServiceLookupSortScheduledAt, false))
		require.NoError(t, err)
		require.NotContains(t, stmt.SQL, "completed_at")
	})
}

func TestBuildServiceLookupListQueryJoins(t *testing.T) {
	stmt, err := repository.BuildServiceLookupListQuery(serviceLookupQuery(model.ServiceLookupFilter{}, model.ServiceLookupSortCustomer, false))
	require.NoError(t, err)

	require.Contains(t, stmt.SQL, "JOIN service_locations sl ON sl.id = j.location_id")
	require.NotContains(t, stmt.SQL, "::date", "no date condition without a range")
	require.NotContains(t, stmt.SQL, "ILIKE", "no search")
	require.Len(t, stmt.Args, 1, "only the limit")
}

func TestBuildServiceLookupListQueryTabs(t *testing.T) {
	tests := []struct {
		tab  model.ServiceLookupTab
		want string
	}{
		{model.ServiceLookupActive, "(j.deleted_at IS NULL)"},
		{"", "(j.deleted_at IS NULL)"},
		{model.ServiceLookupDeleted, "(j.deleted_at IS NOT NULL)"},
	}
	for _, tt := range tests {
		t.Run(string(tt.tab), func(t *testing.T) {
			stmt, err := repository.BuildServiceLookupListQuery(serviceLookupQuery(model.ServiceLookupFilter{Tab: tt.tab}, model.ServiceLookupSortCustomer, false))
			require.NoError(t, err)
			require.Contains(t, stmt.SQL, "\nWHERE "+tt.want)
		})
	}
}

func TestBuildServiceLookupListQueryKeyset(t *testing.T) {
	q := serviceLookupQuery(model.ServiceLookupFilter{}, model.ServiceLookupSortScheduledAt, false)
	q.After = &model.ServiceLookupCursor{SortValue: "2026-10-15T08:00:00.000000Z", ID: 11}

	stmt, err := repository.BuildServiceLookupListQuery(q)
	require.NoError(t, err)

	require.Contains(t, stmt.SQL, "(coalesce(j.scheduled_at, '0001-01-01 00:00:00+00'::timestamptz), j.id) > (($1::text)::timestamptz, $2::bigint)")
	require.Contains(t, stmt.SQL, "THEN '0001-01-01T00:00:00.000000Z'", "an unscheduled job has a fixed sort value")
	require.Equal(t, []any{"2026-10-15T08:00:00.000000Z", int64(11), 51}, stmt.Args)
	requirePlaceholdersMatchArgs(t, stmt)
}

func TestBuildServiceLookupListQueryEverySortKeyAndDirection(t *testing.T) {
	wantExpr := map[model.ServiceLookupSortKey]string{
		model.ServiceLookupSortCustomer:     "left(lower(c.display_name), 200)",
		model.ServiceLookupSortServiceType:  "left(lower(st.name), 200)",
		model.ServiceLookupSortScheduledAt:  "coalesce(j.scheduled_at, '0001-01-01 00:00:00+00'::timestamptz)",
		model.ServiceLookupSortAddress:      "left(lower(sl.address_line1), 200)",
		model.ServiceLookupSortCity:         "left(lower(sl.city), 200)",
		model.ServiceLookupSortZip:          "left(lower(sl.postal_code), 200)",
		model.ServiceLookupSortCounty:       "left(lower(sl.county), 200)",
		model.ServiceLookupSortInvoiceValue: "j.invoice_value",
		model.ServiceLookupSortStatus:       "left(j.status::text, 200)",
	}
	require.Len(t, wantExpr, len(model.ServiceLookupSortKeys), "every key must be covered by this test")

	for _, key := range model.ServiceLookupSortKeys {
		want, ok := wantExpr[key]
		require.True(t, ok, "no expectation for sort key %s", key)

		for _, desc := range []bool{false, true} {
			dir := "ASC"
			if desc {
				dir = "DESC"
			}
			t.Run(string(key)+" "+dir, func(t *testing.T) {
				stmt, err := repository.BuildServiceLookupListQuery(serviceLookupQuery(model.ServiceLookupFilter{}, key, desc))
				require.NoError(t, err)
				require.True(t, strings.HasSuffix(stmt.SQL, "ORDER BY "+want+" "+dir+", j.id "+dir+"\nLIMIT $1"), stmt.SQL)
			})
		}
	}
}

func TestBuildServiceLookupSummaryQuery(t *testing.T) {
	f := fullServiceLookupFilter()
	f.Tab = model.ServiceLookupDeleted

	stmt, err := repository.BuildServiceLookupSummaryQuery(f)
	require.NoError(t, err)

	selected := "FILTER (WHERE (j.deleted_at IS NOT NULL) AND (j.scheduled_at >= $4::timestamptz AND j.scheduled_at < $5::timestamptz))"
	require.True(t, strings.HasPrefix(stmt.SQL, "SELECT count(*) "+selected), stmt.SQL)
	money := "FILTER (WHERE (j.deleted_at IS NOT NULL) AND (j.scheduled_at >= $4::timestamptz AND j.scheduled_at < $5::timestamptz) AND j.status <> 'cancelled')"
	require.Contains(t, stmt.SQL, "SUM(j.invoice_value * 100) "+money, "a cancelled job adds no money")
	rng := "(j.scheduled_at >= $4::timestamptz AND j.scheduled_at < $5::timestamptz)"
	for _, cond := range []string{"(j.deleted_at IS NULL) AND " + rng, "(j.deleted_at IS NOT NULL) AND " + rng} {
		require.Contains(t, stmt.SQL, "count(*) FILTER (WHERE "+cond+")", "a count for every tab")
	}
	require.NotContains(t, stmt.SQL, "\nWHERE (j.", "the tab is a selector of the aggregates, not a condition")
	require.Contains(t, stmt.SQL, "WHERE j.status::text = ANY($1::text[])", "the other filters apply to every tab")
	require.NotContains(t, stmt.SQL, "LIMIT $")
	requirePlaceholdersMatchArgs(t, stmt)
}

func TestBuildServiceLookupDailyQuery(t *testing.T) {
	f := fullServiceLookupFilter()
	f.Zone = "America/Chicago"

	stmt, err := repository.BuildServiceLookupDailyQuery(f)
	require.NoError(t, err)

	require.Contains(t, stmt.SQL, "AT TIME ZONE $6::text", "days are grouped in the report's zone")
	require.Contains(t, stmt.SQL, "j.status::text = ANY($1::text[])", "the list's filters apply")
	require.Contains(t, stmt.SQL, "((j.deleted_at IS NULL) AND (j.scheduled_at >= $4::timestamptz AND j.scheduled_at < $5::timestamptz))")
	require.Contains(t, stmt.SQL, "j.scheduled_at IS NOT NULL", "an unscheduled job has no day")
	require.Contains(t, stmt.SQL, "GROUP BY 1, 2")
	require.Equal(t, "America/Chicago", stmt.Args[len(stmt.Args)-1])
	requirePlaceholdersMatchArgs(t, stmt)

	f.Zone = ""
	stmt, err = repository.BuildServiceLookupDailyQuery(f)
	require.NoError(t, err)
	require.Equal(t, "UTC", stmt.Args[len(stmt.Args)-1], "an empty zone is UTC")

	f.Tab = "nope"
	_, err = repository.BuildServiceLookupDailyQuery(f)
	require.Error(t, err)
}

func TestBuildServiceLookupQueryRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name string
		q    model.ServiceLookupQuery
	}{
		{"unknown sort key", serviceLookupQuery(model.ServiceLookupFilter{}, "name; DROP TABLE jobs", false)},
		{"empty sort key", model.ServiceLookupQuery{Limit: 5}},
		{"another report's sort key", serviceLookupQuery(model.ServiceLookupFilter{}, "amount", false)},
		{"unknown tab", serviceLookupQuery(model.ServiceLookupFilter{Tab: "archived"}, model.ServiceLookupSortCustomer, false)},
		{"no limit", model.ServiceLookupQuery{Sort: model.ServiceLookupSort{Key: model.ServiceLookupSortCustomer}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := repository.BuildServiceLookupListQuery(tt.q)
			require.ErrorIs(t, err, repository.ErrInvalidQuery)
		})
	}

	t.Run("the summary rejects an unknown tab", func(t *testing.T) {
		_, err := repository.BuildServiceLookupSummaryQuery(model.ServiceLookupFilter{Tab: "archived"})
		require.ErrorIs(t, err, repository.ErrInvalidQuery)
	})
}

func TestBuildServiceLookupQueryNeverPutsCallerTextInSQL(t *testing.T) {
	hostile := `'; DROP TABLE jobs; --`
	f := model.ServiceLookupFilter{Search: hostile, Statuses: []model.JobStatus{model.JobStatus(hostile)}}

	stmt, err := repository.BuildServiceLookupListQuery(serviceLookupQuery(f, model.ServiceLookupSortCustomer, false))
	require.NoError(t, err)

	require.NotContains(t, stmt.SQL, "DROP")
	require.NotContains(t, stmt.SQL, hostile)
	flat := ""
	for _, a := range stmt.Args {
		flat += strings.ToLower(toString(a)) + "|"
	}
	require.Contains(t, flat, "drop table jobs", "hostile text must travel as a bind argument")
	requirePlaceholdersMatchArgs(t, stmt)
}

func TestBuildServiceLookupSummaryQueryTabRanges(t *testing.T) {
	oct, nov := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	active := "(j.deleted_at IS NULL)"
	deleted := "(j.deleted_at IS NOT NULL)"

	t.Run("the defaulted month takes unscheduled jobs", func(t *testing.T) {
		stmt, err := repository.BuildServiceLookupSummaryQuery(model.ServiceLookupFilter{
			Tab: model.ServiceLookupActive, ScheduledFrom: oct, ScheduledBefore: nov, IncludeUnscheduled: true,
		})
		require.NoError(t, err)

		rng := "((j.scheduled_at >= $1::timestamptz AND j.scheduled_at < $2::timestamptz) OR j.scheduled_at IS NULL)"
		require.Contains(t, stmt.SQL, "count(*) FILTER (WHERE "+active+" AND "+rng+"),\n    COALESCE(")
		require.Contains(t, stmt.SQL, "count(*) FILTER (WHERE "+deleted+" AND "+rng+")")
		require.Equal(t, []any{oct, nov}, stmt.Args, "each bound is bound once")
		requirePlaceholdersMatchArgs(t, stmt)
	})

	t.Run("an explicit range applies to every tab, and excludes unscheduled jobs", func(t *testing.T) {
		stmt, err := repository.BuildServiceLookupSummaryQuery(model.ServiceLookupFilter{
			Tab: model.ServiceLookupDeleted, ScheduledFrom: oct, ScheduledBefore: nov,
		})
		require.NoError(t, err)

		rng := "(j.scheduled_at >= $1::timestamptz AND j.scheduled_at < $2::timestamptz)"
		require.Contains(t, stmt.SQL, "count(*) FILTER (WHERE "+deleted+" AND "+rng+")")
		require.Contains(t, stmt.SQL, "count(*) FILTER (WHERE "+active+" AND "+rng+")")
		require.NotContains(t, stmt.SQL, "OR j.scheduled_at IS NULL", "no unscheduled jobs")
		requirePlaceholdersMatchArgs(t, stmt)
	})
}
