package repository

import (
	"fmt"
	"strings"
	"time"

	"reportsgo/internal/model"
)

// serviceLookupAlias is the jobs alias in the Service Lookup queries.
const serviceLookupAlias = "j"

// serviceLookupNever is the sort value of a job without a schedule: before every real time, so such jobs come first
// when ascending. It is in the same fixed UTC form as serviceLookupAtText.
const serviceLookupNever = `0001-01-01T00:00:00.000000Z`

// serviceLookupAtText renders the scheduled time as fixed-format UTC text, whatever the session time zone is, so a
// cursor built from it always means the same instant.
const serviceLookupAtText = `CASE WHEN j.scheduled_at IS NULL THEN '` + serviceLookupNever + `'
    ELSE to_char(j.scheduled_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"') END`

// serviceLookupNotCancelled keeps a cancelled job out of the money totals of the summary. The job still counts as a
// row and in the counts, since the list shows it.
const serviceLookupNotCancelled = `j.status <> 'cancelled'`

// serviceLookupSorts is the complete list of things the report can be sorted by. SQL text for ORDER BY and the
// keyset condition comes only from this table, never from the caller. An unscheduled job sorts
// as the earliest.
var serviceLookupSorts = map[model.ServiceLookupSortKey]sortSpec{
	model.ServiceLookupSortCustomer:    {expr: `lower(c.display_name)`, cast: "text"},
	model.ServiceLookupSortServiceType: {expr: `lower(st.name)`, cast: "text"},
	model.ServiceLookupSortScheduledAt: {
		expr: `coalesce(j.scheduled_at, '0001-01-01 00:00:00+00'::timestamptz)`, text: serviceLookupAtText, cast: "timestamptz",
	},
	model.ServiceLookupSortAddress:      {expr: `lower(sl.address_line1)`, cast: "text"},
	model.ServiceLookupSortCity:         {expr: `lower(sl.city)`, cast: "text"},
	model.ServiceLookupSortZip:          {expr: `lower(sl.postal_code)`, cast: "text"},
	model.ServiceLookupSortCounty:       {expr: `lower(sl.county)`, cast: "text"},
	model.ServiceLookupSortInvoiceValue: {expr: `j.invoice_value`, cast: "numeric"},
	model.ServiceLookupSortStatus:       {expr: `j.status::text`, cast: "text"},
}

// serviceLookupTabConds are the conditions of the tabs. They are constants, so they are safe to embed in SQL text.
var serviceLookupTabConds = map[model.ServiceLookupTab]string{
	model.ServiceLookupActive:  `(j.deleted_at IS NULL)`,
	model.ServiceLookupDeleted: `(j.deleted_at IS NOT NULL)`,
}

// serviceLookupBaseFrom joins what the filters, the search and the sort expressions can refer to, for both the list
// and the summary, so they always agree about which jobs are in scope. The phone is the customer's first one
// (lowest id) taken in a lateral join, so each job stays one row.
const serviceLookupBaseFrom = `
FROM jobs j
JOIN customers c ON c.id = j.customer_id
JOIN service_types st ON st.id = j.service_type_id
JOIN service_locations sl ON sl.id = j.location_id
LEFT JOIN LATERAL (
    SELECT p.number FROM customer_phones p WHERE p.customer_id = c.id ORDER BY p.id LIMIT 1
) ph ON true`

// serviceLookupRange returns the condition on the scheduled time for the half-open range from to before, or "" when
// the range is open on both sides. A job that was never scheduled matches a bounded range only when unscheduled is set.
// Its bind arguments are registered once, so the condition may be used in several places of one statement.
func serviceLookupRange(w *whereBuilder, from, before time.Time, unscheduled bool) string {
	var parts []string
	if !from.IsZero() {
		parts = append(parts, "j.scheduled_at >= "+w.arg(from.UTC())+"::timestamptz")
	}
	if !before.IsZero() {
		parts = append(parts, "j.scheduled_at < "+w.arg(before.UTC())+"::timestamptz")
	}
	if len(parts) == 0 {
		return ""
	}
	cond := strings.Join(parts, " AND ")
	if unscheduled {
		return "((" + cond + ") OR j.scheduled_at IS NULL)"
	}
	return "(" + cond + ")"
}

// andRange adds the range condition to a tab condition.
func andRange(tab, rng string) string {
	if rng == "" {
		return tab
	}
	return tab + " AND " + rng
}

// applyServiceLookupFilter adds the filter's conditions except the tab and the date range, which belong to the tab:
// the list adds them as plain conditions and the summary only as the selector of its aggregates. List and Summary
// share it.
func applyServiceLookupFilter(w *whereBuilder, f model.ServiceLookupFilter) {
	if len(f.Statuses) > 0 {
		w.add("j.status::text = ANY(" + w.arg(toStrings(f.Statuses)) + "::text[])")
	}
	if len(f.ServiceTypeIDs) > 0 {
		w.add("j.service_type_id = ANY(" + w.arg(f.ServiceTypeIDs) + "::bigint[])")
	}
	if !f.CompletedFrom.IsZero() {
		w.add("j.completed_at >= " + w.arg(f.CompletedFrom.UTC()) + "::timestamptz")
	}
	if !f.CompletedBefore.IsZero() {
		w.add("j.completed_at < " + w.arg(f.CompletedBefore.UTC()) + "::timestamptz")
	}
	applySearchOn(w, f.Search, "c.display_name", "c.account_number", "ph.number", "st.name", "sl.address_line1", "sl.city")
}

// serviceLookupTabCond returns the condition of tab; the empty tab is Active.
func serviceLookupTabCond(tab model.ServiceLookupTab) (string, error) {
	if tab == "" {
		tab = model.ServiceLookupActive
	}
	cond, ok := serviceLookupTabConds[tab]
	if !ok {
		return "", fmt.Errorf("%w: unknown tab %q", ErrInvalidQuery, tab)
	}
	return cond, nil
}

// BuildServiceLookupListQuery builds the statement for one page of Service Lookup. It selects limit+1 rows so the
// caller can tell whether another page follows.
func BuildServiceLookupListQuery(q model.ServiceLookupQuery) (Statement, error) {
	if q.Limit < 1 {
		return Statement{}, fmt.Errorf("%w: limit must be at least 1", ErrInvalidQuery)
	}
	spec, ok := serviceLookupSorts[q.Sort.Key]
	if !ok {
		return Statement{}, fmt.Errorf("%w: unknown sort key %q", ErrInvalidQuery, q.Sort.Key)
	}
	tab, err := serviceLookupTabCond(q.Filter.Tab)
	if err != nil {
		return Statement{}, err
	}

	var w whereBuilder
	w.add(andRange(tab, serviceLookupRange(&w, q.Filter.ScheduledFrom, q.Filter.ScheduledBefore, q.Filter.IncludeUnscheduled)))
	applyServiceLookupFilter(&w, q.Filter)
	if q.After != nil {
		applyKeyset(&w, serviceLookupAlias, spec, q.Sort.Desc, q.After.SortValue, q.After.ID)
	}
	limit := w.arg(q.Limit + 1)

	sql := `SELECT j.id, c.id, c.display_name, ph.number, st.id, st.name, j.scheduled_at,
    sl.address_line1, sl.address_line2, sl.city, sl.state, sl.postal_code, sl.county,
    (j.invoice_value * 100)::bigint, j.status::text,
    (` + spec.sortText() + `)::text AS sort_value` +
		serviceLookupBaseFrom + w.where() + orderAndLimit(serviceLookupAlias, spec, q.Sort.Desc, limit)
	return Statement{SQL: sql, Args: w.args}, nil
}

// BuildServiceLookupDailyQuery builds the statement that counts the selected tab's filtered, scheduled jobs per
// scheduled day (in f.Zone) and status.
func BuildServiceLookupDailyQuery(f model.ServiceLookupFilter) (Statement, error) {
	selected, err := serviceLookupTabCond(f.Tab)
	if err != nil {
		return Statement{}, err
	}

	var w whereBuilder
	applyServiceLookupFilter(&w, f)
	w.add("(" + andRange(selected, serviceLookupRange(&w, f.ScheduledFrom, f.ScheduledBefore, f.IncludeUnscheduled)) + ")")
	w.add("j.scheduled_at IS NOT NULL")
	zone := f.Zone
	if zone == "" {
		zone = "UTC"
	}

	sql := `SELECT to_char((j.scheduled_at AT TIME ZONE ` + w.arg(zone) + `::text)::date, 'YYYY-MM-DD'), j.status::text, count(*)` +
		serviceLookupBaseFrom + w.where() + `
GROUP BY 1, 2
ORDER BY 1, 2`
	return Statement{SQL: sql, Args: w.args}, nil
}

// BuildServiceLookupSummaryQuery builds the statement that totals the selected tab's filtered set (cancelled jobs are
// counted but add no money) and counts both tabs under the same filters. The tab is not a condition here: each
// aggregate picks its own tab with FILTER, so all numbers come from the same rows.
func BuildServiceLookupSummaryQuery(f model.ServiceLookupFilter) (Statement, error) {
	selected, err := serviceLookupTabCond(f.Tab)
	if err != nil {
		return Statement{}, err
	}

	var w whereBuilder
	applyServiceLookupFilter(&w, f)
	inRange := serviceLookupRange(&w, f.ScheduledFrom, f.ScheduledBefore, f.IncludeUnscheduled)

	active := andRange(serviceLookupTabConds[model.ServiceLookupActive], inRange)
	deleted := andRange(serviceLookupTabConds[model.ServiceLookupDeleted], inRange)
	selectedCond := andRange(selected, inRange)

	sql := `SELECT count(*) FILTER (WHERE ` + selectedCond + `),
    COALESCE(SUM(j.invoice_value * 100) FILTER (WHERE ` + selectedCond + ` AND ` + serviceLookupNotCancelled + `), 0)::bigint,
    count(*) FILTER (WHERE ` + active + `),
    count(*) FILTER (WHERE ` + deleted + `)` +
		serviceLookupBaseFrom + w.where()
	return Statement{SQL: sql, Args: w.args}, nil
}
