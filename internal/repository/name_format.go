package repository

import "reportsgo/internal/model"

// customerNameSQL is the SQL that shows a customer's name (joined as "c") in each format. A customer with no first (or
// last) name shows the full display name instead. The fragments are constants chosen here, never caller input. Reports
// that offer a name format share it.
var customerNameSQL = map[model.NameFormat]string{
	model.NameFirst: `COALESCE(NULLIF(c.first_name, ''), c.display_name)`,
	model.NameLast:  `COALESCE(NULLIF(c.last_name, ''), c.display_name)`,
	model.NameFull:  `c.display_name`,
}
