package handler

import (
	"reportsgo/internal/dto"
	"reportsgo/internal/model"
	"reportsgo/internal/service"
)

func toPaymentCollectedListResponse(res *service.ListPaymentsCollectedResult) dto.PaymentCollectedListResponse {
	out := dto.PaymentCollectedListResponse{
		Data: make([]dto.PaymentCollectedResponse, len(res.Items)),
		Page: dto.PageResponse{Limit: res.Limit, HasMore: res.HasMore},
		Range: dto.DateRangeResponse{
			From: optionalDate(res.From),
			To:   optionalDate(res.To),
		},
	}
	for i, row := range res.Items {
		out.Data[i] = toPaymentCollectedResponse(row)
	}
	if res.NextCursor != "" {
		cursor := res.NextCursor
		out.Page.NextCursor = &cursor
	}
	if res.Summary != nil {
		out.Summary = &dto.PaymentCollectedSummaryResponse{
			Count:  res.Summary.Count,
			Amount: res.Summary.Amount.String(),
		}
	}
	return out
}

func toPaymentCollectedResponse(r model.PaymentCollectedRow) dto.PaymentCollectedResponse {
	out := dto.PaymentCollectedResponse{
		ID:           r.ID,
		PaymentFor:   toPaymentForResponse(r.InvoiceID, r.InvoiceNumber),
		Customer:     dto.CustomerRef{ID: r.CustomerID, Name: r.CustomerName},
		Method:       dto.PaymentMethodResponse{Type: string(r.Method), CardBrand: r.CardBrand, CardLast4: r.CardLast4},
		ServiceState: r.ServiceState,
		Date:         r.Date.Format(dateLayout),
		Amount:       r.Amount.String(),
	}
	return out
}

func toPaymentsCollectedFiltersResponse() dto.PaymentCollectedFiltersResponse {
	out := dto.PaymentCollectedFiltersResponse{
		Methods:     toStrings(model.PaymentMethods),
		SortKeys:    toStrings(model.PaymentCollectedSortKeys),
		DefaultSort: dto.SortResponse{Key: string(model.PaymentCollectedSortDate), Order: "desc"},
		Limits:      dto.PageLimitsResponse{Default: service.DefaultPageSize, Max: service.MaxPageSize},
	}
	return out
}
