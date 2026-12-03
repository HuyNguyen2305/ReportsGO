package service

import (
	"strings"

	"reportsgo/internal/model"
)

// parseNameFormat reads the name_format parameter; empty means first_name, anything unknown is a field error.
func parseNameFormat(v *validator, raw string) model.NameFormat {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return model.NameFirst
	}
	for _, f := range model.NameFormats {
		if raw == string(f) {
			return f
		}
	}
	v.add("name_format", "must be one of: "+joinValues(model.NameFormats))
	return model.NameFirst
}
