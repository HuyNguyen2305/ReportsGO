package service

import (
	"errors"
	"strings"
	"time"

	"reportsgo/internal/model"
)

// ListPaymentsCollectedParams are the request values as received, all strings, so that every problem can be
// reported as a field-level validation error. Field names in errors are the query parameter names.
type ListPaymentsCollectedParams struct {
	From, To string // from, to: YYYY-MM-DD

	Method      []string // method
	CustomerIDs []string // customer_id

	Search string // q
	Sort   string // sort
	Order  string // order: asc | desc
	Limit  string // limit
	Cursor string // cursor
}

// paymentsCollectedRequest is the validated form of ListPaymentsCollectedParams.
type paymentsCollectedRequest struct {
	query    model.PaymentCollectedQuery
	from, to time.Time // effective dates, including a defaulted month; zero when that side is open
}

// parsePaymentsCollectedParams validates and normalizes p. All problems are returned together as one
// model.InvalidInput error. now supplies the default date range.
func parsePaymentsCollectedParams(p ListPaymentsCollectedParams, now time.Time) (paymentsCollectedRequest, error) {
	var v validator
	filter := model.PaymentCollectedFilter{}

	from, to := v.dateRange(p.From, p.To, now)
	filter.DateFrom, filter.DateTo = from, to

	filter.Methods = parseEnums(&v, "method", p.Method, model.PaymentMethods)
	filter.CustomerIDs = v.ids("customer_id", p.CustomerIDs)
	filter.Search = v.search(p.Search)

	key, desc := parseSort(&v, p.Sort, p.Order, model.PaymentCollectedSortKeys, model.PaymentCollectedSortDate)
	sort := model.PaymentCollectedSort{Key: key, Desc: desc}
	limit := v.limit(p.Limit)

	var after *model.PaymentCollectedCursor
	if raw := strings.TrimSpace(p.Cursor); raw != "" && !v.failed("sort") && !v.failed("order") {
		cur, err := DecodePaymentCollectedCursor(raw, sort)
		if err != nil {
			var ce *InvalidCursorError
			if errors.As(err, &ce) {
				v.add("cursor", ce.Reason)
			} else {
				v.add("cursor", "is not a valid cursor")
			}
		}
		after = cur
	}

	if err := v.err(); err != nil {
		return paymentsCollectedRequest{}, err
	}
	return paymentsCollectedRequest{
		query: model.PaymentCollectedQuery{Filter: filter, Sort: sort, Limit: limit, After: after},
		from:  from,
		to:    to,
	}, nil
}
