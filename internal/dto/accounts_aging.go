package dto

// AgingResponse is one line of the Accounts Aging report: a customer and service location with their open balance.
// Money is a decimal string.
type AgingResponse struct {
	CustomerID   int64   `json:"customer_id"`
	LocationID   *int64  `json:"location_id"`
	Customer     string  `json:"customer"`
	Location     *string `json:"location"`
	BillingEmail *string `json:"billing_email"`
	Phone        *string `json:"phone"`

	Current string `json:"d_current"`
	D1to30  string `json:"d1_30"`
	D31to60 string `json:"d31_60"`
	D61to90 string `json:"d61_90"`
	D90Plus string `json:"d90_plus"`
	Total   string `json:"total"`
}

// AgingListResponse is one page of the Accounts Aging report.
type AgingListResponse struct {
	Data []AgingResponse `json:"data"`
	Page PageResponse    `json:"page"`
	// Summary totals the whole filtered set. It is null on every page after the first.
	Summary *AgingSummaryResponse `json:"summary"`
	// AsOf is the day the balances are read at (YYYY-MM-DD), including a defaulted today.
	AsOf string `json:"as_of"`
}

// AgingSummaryResponse totals the filtered rows.
type AgingSummaryResponse struct {
	Count   int64  `json:"count"`
	Current string `json:"d_current"`
	D1to30  string `json:"d1_30"`
	D31to60 string `json:"d31_60"`
	D61to90 string `json:"d61_90"`
	D90Plus string `json:"d90_plus"`
	Total   string `json:"total"`
	// N* count invoices per bucket; Count counts customer and location rows.
	NCurrent int64 `json:"n_current"`
	N1to30   int64 `json:"n1_30"`
	N31to60  int64 `json:"n31_60"`
	N61to90  int64 `json:"n61_90"`
	N90Plus  int64 `json:"n90_plus"`
}

// AgingFiltersResponse has everything the report screen needs to build its filter controls.
type AgingFiltersResponse struct {
	Days         []int              `json:"days"`
	ServiceTypes []OptionResponse   `json:"service_types"`
	SortKeys     []string           `json:"sort_keys"`
	DefaultSort  SortResponse       `json:"default_sort"`
	Limits       PageLimitsResponse `json:"limits"`
}
