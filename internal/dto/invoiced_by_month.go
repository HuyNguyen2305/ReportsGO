package dto

// InvoicedByMonthResponse is one year of monthly invoice totals; Months holds January to December as decimal
// strings, and TaxMonths the sales tax included in each.
type InvoicedByMonthResponse struct {
	Year      int      `json:"year"`
	Months    []string `json:"months"`
	Total     string   `json:"total"`
	TaxMonths []string `json:"tax_months"`
	Tax       string   `json:"tax"`
}
