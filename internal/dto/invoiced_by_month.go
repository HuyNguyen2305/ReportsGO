package dto

// InvoicedByMonthResponse is one year of monthly invoice totals; Months holds January to December as decimal strings.
type InvoicedByMonthResponse struct {
	Year   int      `json:"year"`
	Months []string `json:"months"`
	Total  string   `json:"total"`
}
