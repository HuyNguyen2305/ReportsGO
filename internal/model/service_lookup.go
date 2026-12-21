package model

import "time"

// ServiceLookupTab says which jobs Service Lookup shows. Active jobs are the ones not deleted; deleted jobs are
// the deleted ones.
type ServiceLookupTab string

// Service Lookup tabs.
const (
	ServiceLookupActive  ServiceLookupTab = "active"
	ServiceLookupDeleted ServiceLookupTab = "deleted"
)

// ServiceLookupTabs lists every valid ServiceLookupTab.
var ServiceLookupTabs = []ServiceLookupTab{ServiceLookupActive, ServiceLookupDeleted}

// ServiceLookupSortKey names a column Service Lookup can be sorted by. It is a closed set: the repository maps each
// key to a fixed SQL expression, so no caller-supplied text ever reaches the SQL.
type ServiceLookupSortKey string

// Service Lookup sort keys.
const (
	ServiceLookupSortCustomer     ServiceLookupSortKey = "customer"
	ServiceLookupSortServiceType  ServiceLookupSortKey = "service_type"
	ServiceLookupSortScheduledAt  ServiceLookupSortKey = "scheduled_at"
	ServiceLookupSortAddress      ServiceLookupSortKey = "address"
	ServiceLookupSortCity         ServiceLookupSortKey = "city"
	ServiceLookupSortZip          ServiceLookupSortKey = "zip"
	ServiceLookupSortCounty       ServiceLookupSortKey = "county"
	ServiceLookupSortInvoiceValue ServiceLookupSortKey = "invoice_value"
	ServiceLookupSortStatus       ServiceLookupSortKey = "status"
)

// ServiceLookupSortKeys lists every valid ServiceLookupSortKey.
var ServiceLookupSortKeys = []ServiceLookupSortKey{
	ServiceLookupSortCustomer, ServiceLookupSortServiceType, ServiceLookupSortScheduledAt, ServiceLookupSortAddress,
	ServiceLookupSortCity, ServiceLookupSortZip, ServiceLookupSortCounty, ServiceLookupSortInvoiceValue,
	ServiceLookupSortStatus,
}

// ServiceLookupSort is a sort key and direction. Ties are always broken by job id in the same direction.
type ServiceLookupSort struct {
	Key  ServiceLookupSortKey
	Desc bool
}

// ServiceLookupFilter narrows Service Lookup. An empty list means "All".
type ServiceLookupFilter struct {
	Tab ServiceLookupTab
	// ScheduledFrom is the first instant included and ScheduledBefore the first instant excluded. The service builds
	// them from calendar days in the business time zone. A zero value leaves that side open; a job without a
	// schedule never matches a bounded side.
	ScheduledFrom, ScheduledBefore time.Time
	// CompletedFrom is the first instant included and CompletedBefore the first instant excluded, on the time the
	// job was completed. A zero value leaves that side open; a job with no completion time never matches a bounded side.
	CompletedFrom, CompletedBefore time.Time
	// IncludeUnscheduled lets a job without a schedule match the range above. It is set when the range was not sent
	// but defaulted to the current month, so the Active and Deleted tabs do not hide jobs nobody has scheduled yet.
	IncludeUnscheduled bool
	// Zone names the time zone that groups the summary's daily counts into days; empty means UTC.
	Zone           string
	Statuses       []JobStatus
	ServiceTypeIDs []int64
	// Search matches, case-insensitively and as a substring, the customer name, account number, phone, service type
	// and the address and city. It is plain text: LIKE wildcards in it are matched literally.
	Search string
}

// ServiceLookupCursor identifies the last row of a page: its sort value (as text) and id.
type ServiceLookupCursor struct {
	SortValue string
	ID        int64
}

// ServiceLookupQuery is one page request. Limit is the number of rows wanted; the repository returns up to Limit+1 so
// the caller can tell whether another page exists.
type ServiceLookupQuery struct {
	Filter ServiceLookupFilter
	Sort   ServiceLookupSort
	Limit  int
	After  *ServiceLookupCursor
}

// LookupAddress is the service address of a job.
type LookupAddress struct {
	Line1, Line2, City, State, Zip, County string
}

// ServiceLookupRow is one job of Service Lookup.
type ServiceLookupRow struct {
	ID            int64
	CustomerID    int64
	CustomerName  string
	Phone         *string
	ServiceTypeID int64
	ServiceType   string
	// ScheduledAt is nil for a job that was never scheduled.
	ScheduledAt  *time.Time
	Address      LookupAddress
	InvoiceValue Money
	Status       JobStatus
	// SortValue is this row's value for the sort key, as text, used to build the next page's cursor.
	SortValue string
}

// ServiceLookupTabCounts is the number of jobs each tab would show under the same filters.
type ServiceLookupTabCounts struct {
	Active, Deleted int64
}

// ServiceLookupSummary totals the whole filtered set of the selected tab, not just one page, and counts the other tabs.
type ServiceLookupSummary struct {
	Count        int64
	InvoiceValue Money
	Tabs         ServiceLookupTabCounts
	// Daily counts the filtered, scheduled jobs of the selected tab per scheduled day and status.
	Daily []ServiceLookupDay
}

// ServiceLookupDay is the number of jobs with Status scheduled on Day (YYYY-MM-DD, in the report's time zone).
type ServiceLookupDay struct {
	Day    string
	Status JobStatus
	Count  int64
}

// ServiceLookupPage is one page of the report read from a single database snapshot. Summary is nil unless it was
// requested, and when set it totals exactly the filtered set the rows were taken from.
type ServiceLookupPage struct {
	Rows    []ServiceLookupRow
	Summary *ServiceLookupSummary
}
