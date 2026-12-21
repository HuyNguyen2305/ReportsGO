package model

import "time"

// InvoiceStatus is the lifecycle state of an invoice.
type InvoiceStatus string

// Invoice statuses, matching the invoice_status enum.
const (
	InvoiceDraft       InvoiceStatus = "draft"
	InvoiceSent        InvoiceStatus = "sent"
	InvoicePartialPaid InvoiceStatus = "partial_paid"
	InvoicePaid        InvoiceStatus = "paid"
	InvoiceVoid        InvoiceStatus = "void"
)

// InvoiceStatuses lists every valid InvoiceStatus.
var InvoiceStatuses = []InvoiceStatus{InvoiceDraft, InvoiceSent, InvoicePartialPaid, InvoicePaid, InvoiceVoid}

// Lifecycle selects the Active / Deleted tab.
type Lifecycle string

// Lifecycle tabs. Active excludes deleted rows.
const (
	LifecycleActive  Lifecycle = "active"
	LifecycleDeleted Lifecycle = "deleted"
)

// Lifecycles lists every valid Lifecycle.
var Lifecycles = []Lifecycle{LifecycleActive, LifecycleDeleted}

// InvoiceSortKey names a column the invoice report can be sorted by. It is a closed set: the repository
// maps each key to a fixed SQL expression, so no caller-supplied text ever reaches the SQL.
type InvoiceSortKey string

// Invoice sort keys.
const (
	SortAccountNumber InvoiceSortKey = "account_number"
	SortInvoiceNumber InvoiceSortKey = "invoice_number"
	SortCustomer      InvoiceSortKey = "customer"
	SortJob           InvoiceSortKey = "job"
	SortBillingEmail  InvoiceSortKey = "billing_email"
	SortDate          InvoiceSortKey = "date"
	SortTotal         InvoiceSortKey = "total"
	SortStatus        InvoiceSortKey = "status"
)

// InvoiceSortKeys lists every valid InvoiceSortKey.
var InvoiceSortKeys = []InvoiceSortKey{
	SortAccountNumber, SortInvoiceNumber, SortCustomer, SortJob, SortBillingEmail, SortDate,
	SortTotal, SortStatus,
}

// InvoiceSort is a sort key and direction. Ties are always broken by invoice id in the same direction.
type InvoiceSort struct {
	Key  InvoiceSortKey
	Desc bool
}

// InvoiceFilter narrows the invoice report. An empty list means "All". Dates are inclusive calendar dates.
type InvoiceFilter struct {
	DateFrom, DateTo time.Time
	Lifecycle        Lifecycle
	Statuses         []InvoiceStatus
	ServiceTypeIDs   []int64
	// Search matches, case-insensitively and as a substring, the invoice number, account number,
	// customer name and billing email. It is plain text: LIKE wildcards in it are matched literally.
	Search string
}

// InvoiceCursor identifies the last row of a page: its sort value (as text) and id.
type InvoiceCursor struct {
	SortValue string
	ID        int64
}

// InvoiceQuery is one page request. Limit is the number of rows wanted; the repository returns up to
// Limit+1 so the caller can tell whether another page exists.
type InvoiceQuery struct {
	Filter InvoiceFilter
	Sort   InvoiceSort
	Limit  int
	After  *InvoiceCursor
}

// InvoiceRow is one line of the invoice report.
type InvoiceRow struct {
	ID            int64
	InvoiceNumber string
	AccountNumber string
	CustomerID    int64
	CustomerName  string
	Job           *string // "Service Type (address line 1)", nil when the invoice has no job
	BillingEmail  *string
	Date          time.Time
	Total         Money
	Status        InvoiceStatus
	// SortValue is this row's value for the sort key, as text, used to build the next page's cursor.
	SortValue string
}

// InvoiceSummary totals the whole filtered set, not just one page.
type InvoiceSummary struct {
	Count int64
	Total Money
	// Outstanding is the unpaid balance (total minus payments) of the filtered invoices with status "sent" or "partial_paid".
	Outstanding Money
}

// InvoicePage is one page of the report read from a single database snapshot. Summary is nil unless it was
// requested, and when set it totals exactly the filtered set the rows were taken from.
type InvoicePage struct {
	Rows    []InvoiceRow
	Summary *InvoiceSummary
}

// ServiceType is a service type option for the report's Service filter.
type ServiceType struct {
	ID   int64
	Name string
}
