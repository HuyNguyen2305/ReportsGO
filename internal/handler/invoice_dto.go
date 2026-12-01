package handler

import (
	"time"

	"reportsgo/internal/dto"
	"reportsgo/internal/model"
	"reportsgo/internal/service"
)

const dateLayout = "2006-01-02"

func toInvoiceListResponse(res *service.ListInvoicesResult) dto.InvoiceListResponse {
	out := dto.InvoiceListResponse{
		Data: make([]dto.InvoiceResponse, len(res.Items)),
		Page: dto.PageResponse{Limit: res.Limit, HasMore: res.HasMore},
		Range: dto.DateRangeResponse{
			From: optionalDate(res.From),
			To:   optionalDate(res.To),
		},
	}
	for i, row := range res.Items {
		out.Data[i] = toInvoiceResponse(row)
	}
	if res.NextCursor != "" {
		cursor := res.NextCursor
		out.Page.NextCursor = &cursor
	}
	if res.Summary != nil {
		out.Summary = &dto.InvoiceSummaryResponse{
			Count:       res.Summary.Count,
			Total:       res.Summary.Total.String(),
			Outstanding: res.Summary.Outstanding.String(),
		}
	}
	return out
}

func toInvoiceResponse(r model.InvoiceRow) dto.InvoiceResponse {
	out := dto.InvoiceResponse{
		ID:            r.ID,
		InvoiceNumber: r.InvoiceNumber,
		AccountNumber: r.AccountNumber,
		Customer:      dto.CustomerRef{ID: r.CustomerID, Name: r.CustomerName},
		Job:           r.Job,
		BillingEmail:  r.BillingEmail,
		Date:          r.Date.Format(dateLayout),
		Total:         r.Total.String(),
		Status:        string(r.Status),
	}
	return out
}

func optionalDate(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

func toInvoiceFiltersResponse(opts *service.InvoiceFilterOptions) dto.InvoiceFiltersResponse {
	out := dto.InvoiceFiltersResponse{
		ServiceTypes: make([]dto.OptionResponse, len(opts.ServiceTypes)),
		Statuses:     toStrings(model.InvoiceStatuses),
		Lifecycles:   toStrings(model.Lifecycles),
		SortKeys:     toStrings(model.InvoiceSortKeys),
		DefaultSort:  dto.SortResponse{Key: string(model.SortDate), Order: "desc"},
		Limits:       dto.PageLimitsResponse{Default: service.DefaultPageSize, Max: service.MaxPageSize},
	}
	for i, s := range opts.ServiceTypes {
		out.ServiceTypes[i] = dto.OptionResponse{ID: s.ID, Name: s.Name}
	}
	return out
}

func toStrings[T ~string](in []T) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = string(v)
	}
	return out
}
