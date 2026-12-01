package model

import "time"

// PaymentCollectedSortKey names a column the Payments Collected report can be sorted by. It is a closed set: the
// repository maps each key to a fixed SQL expression, so no caller-supplied text ever reaches the SQL.
type PaymentCollectedSortKey string

// Payments Collected sort keys.
const (
	PaymentCollectedSortPaymentFor   PaymentCollectedSortKey = "payment_for"
	PaymentCollectedSortCustomer     PaymentCollectedSortKey = "customer"
	PaymentCollectedSortMethod       PaymentCollectedSortKey = "method"
	PaymentCollectedSortServiceState PaymentCollectedSortKey = "service_state"
	PaymentCollectedSortDate         PaymentCollectedSortKey = "date"
	PaymentCollectedSortAmount       PaymentCollectedSortKey = "amount"
)

// PaymentCollectedSortKeys lists every valid PaymentCollectedSortKey.
var PaymentCollectedSortKeys = []PaymentCollectedSortKey{
	PaymentCollectedSortPaymentFor, PaymentCollectedSortCustomer, PaymentCollectedSortMethod,
	PaymentCollectedSortServiceState, PaymentCollectedSortDate, PaymentCollectedSortAmount,
}

// PaymentCollectedSort is a sort key and direction. Ties are always broken by payment id in the same direction.
type PaymentCollectedSort struct {
	Key  PaymentCollectedSortKey
	Desc bool
}

// PaymentCollectedFilter narrows the Payments Collected report. An empty list means "All". The report only ever
// covers payments that were paid and not deleted.
type PaymentCollectedFilter struct {
	// DateFrom and DateTo bound the payment date, both inclusive. A zero value leaves that side open.
	DateFrom, DateTo time.Time
	Methods          []PaymentMethod
	CustomerIDs      []int64
	// Search matches, case-insensitively and as a substring, the invoice number, account number and customer
	// name. It is plain text: LIKE wildcards in it are matched literally.
	Search string
}

// PaymentCollectedCursor identifies the last row of a page: its sort value (as text) and id.
type PaymentCollectedCursor struct {
	SortValue string
	ID        int64
}

// PaymentCollectedQuery is one page request. Limit is the number of rows wanted; the repository returns up to
// Limit+1 so the caller can tell whether another page exists.
type PaymentCollectedQuery struct {
	Filter PaymentCollectedFilter
	Sort   PaymentCollectedSort
	Limit  int
	After  *PaymentCollectedCursor
}

// PaymentCollectedRow is one line of the Payments Collected report.
type PaymentCollectedRow struct {
	ID           int64
	CustomerID   int64
	CustomerName string
	// InvoiceID and InvoiceNumber identify the invoice the payment is for.
	InvoiceID     *int64
	InvoiceNumber *string
	Method        PaymentMethod
	CardBrand     *string
	CardLast4     *string
	// ServiceState is the state of the service location of the invoice's job; nil when there is none.
	ServiceState *string
	Date         time.Time
	Amount       Money
	// SortValue is this row's value for the sort key, as text, used to build the next page's cursor.
	SortValue string
}

// PaymentCollectedSummary totals the whole filtered set, not just one page.
type PaymentCollectedSummary struct {
	Count  int64
	Amount Money
}

// PaymentCollectedPage is one page of the report read from a single database snapshot. Summary is nil unless it
// was requested, and when set it totals exactly the filtered set the rows were taken from.
type PaymentCollectedPage struct {
	Rows    []PaymentCollectedRow
	Summary *PaymentCollectedSummary
}
