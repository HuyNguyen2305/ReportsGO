//go:build integration

package servicelookuprepo_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"reportsgo/internal/model"
	"reportsgo/internal/repository"
	"reportsgo/tests/integration/testdb"
)

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// env is a migrated, seeded throwaway database with a Service Lookup repository on top.
type env struct {
	pool *pgxpool.Pool
	repo *repository.ServiceLookupRepository
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := testdb.SeededPool(t)
	return env{pool: pool, repo: repository.NewServiceLookupRepository(pool)}
}

func query(f model.ServiceLookupFilter, key model.ServiceLookupSortKey, desc bool, limit int) model.ServiceLookupQuery {
	return model.ServiceLookupQuery{Filter: f, Sort: model.ServiceLookupSort{Key: key, Desc: desc}, Limit: limit}
}

func (e env) page(t *testing.T, f model.ServiceLookupFilter) model.ServiceLookupPage {
	t.Helper()
	page, err := e.repo.Page(context.Background(), query(f, model.ServiceLookupSortScheduledAt, false, 1000), true)
	require.NoError(t, err)
	return page
}

func ids(rows []model.ServiceLookupRow) []int64 {
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func tab(t model.ServiceLookupTab) model.ServiceLookupFilter {
	return model.ServiceLookupFilter{Tab: t}
}

// explicitRange sets the range the caller sent; it applies to every tab and
// leaves out the jobs that are not scheduled.
func explicitRange(f *model.ServiceLookupFilter, from, before time.Time) {
	f.ScheduledFrom, f.ScheduledBefore = from, before
}

// scalar runs a query that returns one value.
func scalar[T any](t *testing.T, e env, sql string, args ...any) T {
	t.Helper()
	var v T
	require.NoError(t, e.pool.QueryRow(context.Background(), sql, args...).Scan(&v))
	return v
}

// job describes a job to insert for customer 5001's only location.
type job struct {
	status    string
	scheduled string // empty: unscheduled
	deleted   bool
	value     float64
	completed string // empty: no completion time
}

func (e env) addJob(t *testing.T, j job) int64 {
	t.Helper()
	return scalar[int64](t, e, `INSERT INTO jobs (customer_id, location_id, service_type_id, status, scheduled_at,
			deleted_at, invoice_value, completed_at)
		SELECT c.id, l.id, (SELECT min(id) FROM service_types), $1::job_status, NULLIF($2, '')::timestamptz,
		       CASE WHEN $3 THEN now() END, $4, NULLIF($5, '')::timestamptz
		FROM customers c JOIN service_locations l ON l.customer_id = c.id WHERE c.account_number = '5001'
		RETURNING id`, j.status, j.scheduled, j.deleted, j.value, j.completed)
}

// The completion range is half-open on instants: a job finished at the very start of the range is in, one finished
// at the instant the range ends is out, and one with no completion time is never in.
func TestPageFiltersByCompletionTime(t *testing.T) {
	e := newEnv(t)
	first := e.addJob(t, job{status: "completed", scheduled: "2026-09-30T10:00:00Z", completed: "2026-10-01T00:00:00Z", value: 10})
	last := e.addJob(t, job{status: "completed", scheduled: "2026-10-02T10:00:00Z", completed: "2026-10-31T23:59:59Z", value: 20})
	e.addJob(t, job{status: "completed", scheduled: "2026-10-05T10:00:00Z", completed: "2026-11-01T00:00:00Z", value: 40}) // the first instant after
	e.addJob(t, job{status: "completed", scheduled: "2026-10-05T10:00:00Z", completed: "2026-09-30T23:59:59Z", value: 80}) // the last instant before
	e.addJob(t, job{status: "completed", scheduled: "2026-10-05T10:00:00Z", value: 160})                                   // finished before the time was recorded
	e.addJob(t, job{status: "confirmed", scheduled: "2026-10-05T10:00:00Z", value: 320})

	f := model.ServiceLookupFilter{
		Tab:             model.ServiceLookupActive,
		Statuses:        []model.JobStatus{model.JobCompleted},
		CompletedFrom:   day(2026, time.October, 1),
		CompletedBefore: day(2026, time.November, 1),
	}
	page := e.page(t, f)

	require.ElementsMatch(t, []int64{first, last}, ids(page.Rows), "the scheduled day is not what decides")
	require.EqualValues(t, 2, page.Summary.Count, "the summary counts the same jobs")
	require.Equal(t, model.Money(3000), page.Summary.InvoiceValue)

	t.Run("an open end", func(t *testing.T) {
		f.CompletedBefore = time.Time{}
		page := e.page(t, f)
		require.Len(t, page.Rows, 3, "the first two and the one completed in November")
	})
}

func TestPageSeedTabsAgreeWithIndependentSQL(t *testing.T) {
	e := newEnv(t)
	conds := map[model.ServiceLookupTab]string{
		model.ServiceLookupActive:  "deleted_at IS NULL",
		model.ServiceLookupDeleted: "deleted_at IS NOT NULL",
	}

	for _, tb := range model.ServiceLookupTabs {
		t.Run(string(tb), func(t *testing.T) {
			page := e.page(t, tab(tb))

			count := scalar[int64](t, e, "SELECT count(*) FROM jobs WHERE "+conds[tb])
			value := scalar[int64](t, e, "SELECT COALESCE(sum(invoice_value * 100), 0)::bigint FROM jobs WHERE status <> 'cancelled' AND "+conds[tb])
			require.Equal(t, count, int64(len(page.Rows)))
			require.Equal(t, count, page.Summary.Count)
			require.Equal(t, model.Money(value), page.Summary.InvoiceValue)
		})
	}

	page := e.page(t, tab(model.ServiceLookupActive))
	require.Equal(t, model.ServiceLookupTabCounts{Active: 39, Deleted: 1}, page.Summary.Tabs)
	require.Equal(t, model.Money(185740), page.Summary.InvoiceValue, "less the cancelled jobs")
}

func TestPageSeedRowContents(t *testing.T) {
	e := newEnv(t)

	rows := e.page(t, tab(model.ServiceLookupActive)).Rows
	var callBack, fullService *model.ServiceLookupRow
	for i, r := range rows {
		switch {
		case r.ServiceType == "Call Back Service" && r.CustomerName == "AAA1 ccc1":
			callBack = &rows[i]
		case r.ServiceType == "Full service" && r.CustomerName == "AAA1 ccc1":
			fullService = &rows[i]
		}
	}

	require.NotNil(t, callBack)
	require.Equal(t, model.Money(1033), callBack.InvoiceValue)
	require.Equal(t, model.JobConfirmed, callBack.Status)
	require.Equal(t, "Miami-Dade County", callBack.Address.County)
	require.Equal(t, "Miami", callBack.Address.City)
	require.Equal(t, "FL", callBack.Address.State)
	require.Equal(t, "33139", callBack.Address.Zip)
	require.NotNil(t, callBack.Phone)
	require.Equal(t, "(098) 765-4321", *callBack.Phone)
	require.NotNil(t, callBack.ScheduledAt)
	require.NotNil(t, fullService)

}

func TestPageScheduledRangeAndUnscheduledJobs(t *testing.T) {
	e := newEnv(t)
	f := tab(model.ServiceLookupActive) // the seed has one unscheduled job
	all := e.page(t, f)

	explicitRange(&f, day(2026, 10, 1), day(2026, 11, 1))
	october := e.page(t, f)

	require.Equal(t, int64(39), all.Summary.Count, "the seed's live jobs, scheduled or not")
	inOctober := scalar[int64](t, e, `SELECT count(*) FROM jobs WHERE deleted_at IS NULL
		AND scheduled_at >= '2026-10-01 00:00+00' AND scheduled_at < '2026-11-01 00:00+00'`)
	require.Equal(t, inOctober, october.Summary.Count, "an unscheduled job never matches a range")

	var scheduledDays int64
	for _, d := range october.Summary.Daily {
		require.Equal(t, "2026-10", d.Day[:7])
		scheduledDays += d.Count
	}
	require.Equal(t, inOctober, scheduledDays, "the daily counts add up to the jobs in the range")
	var withDefaultMonth int64
	for _, d := range e.page(t, tab(model.ServiceLookupActive)).Summary.Daily {
		withDefaultMonth += d.Count
	}
	require.Less(t, withDefaultMonth, all.Summary.Count, "the unscheduled job has no day")

	t.Run("the defaulted month also lists the unscheduled job", func(t *testing.T) {
		d := tab(model.ServiceLookupActive)
		d.ScheduledFrom, d.ScheduledBefore, d.IncludeUnscheduled = day(2026, 10, 1), day(2026, 11, 1), true
		page := e.page(t, d)

		require.Equal(t, inOctober+1, page.Summary.Count, "those in October and the unscheduled job")
		require.Equal(t, inOctober+1, int64(len(page.Rows)))
		require.Equal(t, inOctober+1, page.Summary.Tabs.Active)
	})

	t.Run("one side open", func(t *testing.T) {
		from := tab(model.ServiceLookupActive)
		from.ScheduledFrom = day(2026, 10, 13)
		page := e.page(t, from)
		for _, r := range page.Rows {
			require.NotNil(t, r.ScheduledAt)
			require.False(t, r.ScheduledAt.Before(day(2026, 10, 13)))
		}
	})
}

func TestPageTabsAreExclusive(t *testing.T) {
	e := newEnv(t)
	deletedJob := e.addJob(t, job{status: "unconfirmed", scheduled: "2026-10-20 08:00+00", deleted: true, value: 1})

	active := e.page(t, tab(model.ServiceLookupActive))
	deleted := e.page(t, tab(model.ServiceLookupDeleted))

	require.NotContains(t, ids(active.Rows), deletedJob)
	require.Contains(t, ids(deleted.Rows), deletedJob)
	require.Equal(t, model.ServiceLookupTabCounts{Active: 39, Deleted: 2}, active.Summary.Tabs)
}

func TestPageFilters(t *testing.T) {
	e := newEnv(t)
	serviceTypeID := scalar[int64](t, e, `SELECT id FROM service_types WHERE name = 'Call Back Service'`)

	t.Run("status", func(t *testing.T) {
		f := tab(model.ServiceLookupActive)
		f.Statuses = []model.JobStatus{model.JobConfirmed, model.JobCancelled}
		page := e.page(t, f)
		require.Equal(t, scalar[int64](t, e, `SELECT count(*) FROM jobs WHERE deleted_at IS NULL
			AND status IN ('confirmed', 'cancelled')`), page.Summary.Count)
		for _, r := range page.Rows {
			require.Contains(t, []model.JobStatus{model.JobConfirmed, model.JobCancelled}, r.Status)
		}
	})

	t.Run("service type", func(t *testing.T) {
		f := tab(model.ServiceLookupActive)
		f.ServiceTypeIDs = []int64{serviceTypeID}
		page := e.page(t, f)
		require.Len(t, page.Rows, 2)
		for _, r := range page.Rows {
			require.Equal(t, "Call Back Service", r.ServiceType)
		}
	})

}

func TestPageSearch(t *testing.T) {
	e := newEnv(t)

	tests := []struct {
		name, search string
		wantCustomer string
	}{
		{"customer", "SAKA", "Bukayo Saka"},
		{"account number", "63701", "PerfTest"},
		{"phone", "233960066", "Bukayo Saka"},
		{"address", "Boardwalk", "AAA1 ccc1"},
		{"city", "San Antonio", "William Saliba"},
		{"service type", "Full service", "AAA1 ccc1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := tab(model.ServiceLookupActive)
			f.Search = tt.search
			page := e.page(t, f)

			require.NotEmpty(t, page.Rows)
			require.Equal(t, int64(len(page.Rows)), page.Summary.Count)
			for _, r := range page.Rows {
				if tt.name == "service type" {
					require.Equal(t, "Full service", r.ServiceType)
				}
				if tt.name != "service type" {
					require.Equal(t, tt.wantCustomer, r.CustomerName)
				}
			}
		})
	}

	t.Run("wildcards are literal", func(t *testing.T) {
		f := tab(model.ServiceLookupActive)
		f.Search = "%"
		require.Empty(t, e.page(t, f).Rows)
	})
}

func TestPageUnscheduledJobsSortFirstAscending(t *testing.T) {
	e := newEnv(t)
	unscheduled := scalar[int64](t, e, `SELECT id FROM jobs WHERE scheduled_at IS NULL AND deleted_at IS NULL`) // the seed's

	bySchedule, err := e.repo.Page(context.Background(), query(tab(model.ServiceLookupActive), model.ServiceLookupSortScheduledAt, false, 5), false)
	require.NoError(t, err)
	byScheduleDesc, err := e.repo.Page(context.Background(), query(tab(model.ServiceLookupActive), model.ServiceLookupSortScheduledAt, true, 5), false)
	require.NoError(t, err)

	require.Equal(t, unscheduled, bySchedule.Rows[0].ID)
	require.Nil(t, bySchedule.Rows[0].ScheduledAt)
	require.Equal(t, "0001-01-01T00:00:00.000000Z", bySchedule.Rows[0].SortValue)
	require.NotContains(t, ids(byScheduleDesc.Rows), unscheduled)
}

func TestPageKeysetPagingReproducesTheUnpagedOrderForEverySort(t *testing.T) {
	e := newEnv(t)
	e.addJob(t, job{status: "confirmed", value: 5}) // unscheduled

	for _, tb := range []model.ServiceLookupTab{model.ServiceLookupActive} {
		for _, key := range model.ServiceLookupSortKeys {
			for _, desc := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s %s desc=%v", tb, key, desc), func(t *testing.T) {
					f := tab(tb)
					all, err := e.repo.Page(context.Background(), query(f, key, desc, 1000), false)
					require.NoError(t, err)
					require.GreaterOrEqual(t, len(all.Rows), 3)

					var got []int64
					var after *model.ServiceLookupCursor
					for range len(all.Rows) + 2 {
						q := query(f, key, desc, 7)
						q.After = after
						page, err := e.repo.Page(context.Background(), q, false)
						require.NoError(t, err)
						rows := page.Rows
						more := len(rows) > 7
						if more {
							rows = rows[:7]
						}
						got = append(got, ids(rows)...)
						if !more {
							break
						}
						last := rows[len(rows)-1]
						after = &model.ServiceLookupCursor{SortValue: last.SortValue, ID: last.ID}
					}

					require.Equal(t, ids(all.Rows), got)
				})
			}
		}
	}
}

func TestPageSummaryEqualsTheUnpagedTotals(t *testing.T) {
	e := newEnv(t)
	e.addJob(t, job{status: "confirmed", scheduled: "2026-10-20 08:00+00", value: 12.34})

	for _, tb := range model.ServiceLookupTabs {
		page := e.page(t, tab(tb))

		var value model.Money
		for _, r := range page.Rows {
			if r.Status == model.JobCancelled {
				continue // listed and counted, but no money
			}
			value += r.InvoiceValue
		}
		require.Equal(t, int64(len(page.Rows)), page.Summary.Count, tb)
		require.Equal(t, value, page.Summary.InvoiceValue, tb)
	}
}

func TestPageRejectsInvalidQueries(t *testing.T) {
	e := newEnv(t)

	tests := []struct {
		name string
		q    model.ServiceLookupQuery
	}{
		{"unknown sort key", query(tab(model.ServiceLookupActive), "name; DROP TABLE jobs", false, 10)},
		{"empty sort key", model.ServiceLookupQuery{Filter: tab(model.ServiceLookupActive), Limit: 5}},
		{"another report's sort key", query(tab(model.ServiceLookupActive), "amount", false, 10)},
		{"unknown tab", query(tab("archived"), model.ServiceLookupSortCustomer, false, 10)},
		{"no limit", query(tab(model.ServiceLookupActive), model.ServiceLookupSortCustomer, false, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := e.repo.Page(context.Background(), tt.q, true)
			require.ErrorIs(t, err, repository.ErrInvalidQuery)
		})
	}
}

func TestFilterLookups(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	types, err := e.repo.ServiceTypes(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, types)

}

func TestPageSummaryCountsACancelledJobButAddsNoMoney(t *testing.T) {
	e := newEnv(t)
	before := e.page(t, tab(model.ServiceLookupActive)).Summary

	e.addJob(t, job{status: "cancelled", scheduled: "2026-10-20 08:00+00", value: 50})
	after := e.page(t, tab(model.ServiceLookupActive))

	require.Equal(t, before.Count+1, after.Summary.Count, "the cancelled job is listed and counted")
	require.Equal(t, before.Tabs.Active+1, after.Summary.Tabs.Active)
	require.Equal(t, before.InvoiceValue, after.Summary.InvoiceValue, "but it adds no money")
}
