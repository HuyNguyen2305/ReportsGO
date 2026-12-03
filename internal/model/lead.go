package model

// NameFormat is how the report shows the customer's name (the "First name" dropdown of the screen). It changes the
// display only: a customer with no first (or last) name shows the full display name instead.
type NameFormat string

// Name formats.
const (
	NameFirst NameFormat = "first_name"
	NameLast  NameFormat = "last_name"
	NameFull  NameFormat = "full_name"
)

// NameFormats lists every valid NameFormat.
var NameFormats = []NameFormat{NameFirst, NameLast, NameFull}

// LeadSource is a lead source option for the report's Source filter.
type LeadSource struct {
	ID   int64
	Name string
}
