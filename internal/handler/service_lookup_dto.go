package handler

import (
	"reportsgo/internal/dto"
	"reportsgo/internal/model"
	"reportsgo/internal/service"
)

func toServiceLookupListResponse(res *service.ListServiceLookupResult) dto.ServiceLookupListResponse {
	out := dto.ServiceLookupListResponse{
		Data: make([]dto.ServiceLookupResponse, len(res.Items)),
		Page: dto.PageResponse{Limit: res.Limit, HasMore: res.HasMore},
		Range: dto.DateRangeResponse{
			From: optionalDate(res.From),
			To:   optionalDate(res.To),
		},
	}
	for i, row := range res.Items {
		out.Data[i] = toServiceLookupResponse(row)
	}
	if res.NextCursor != "" {
		cursor := res.NextCursor
		out.Page.NextCursor = &cursor
	}
	if s := res.Summary; s != nil {
		out.Summary = &dto.ServiceLookupSummaryResponse{
			Count:        s.Count,
			InvoiceValue: s.InvoiceValue.String(),
			Tabs:         dto.ServiceLookupTabCountsResponse{Active: s.Tabs.Active, Deleted: s.Tabs.Deleted},
			Daily:        make([]dto.ServiceLookupDayResponse, len(s.Daily)),
		}
		for i, d := range s.Daily {
			out.Summary.Daily[i] = dto.ServiceLookupDayResponse{Date: d.Day, Status: string(d.Status), Count: d.Count}
		}
	}
	return out
}

func toServiceLookupResponse(r model.ServiceLookupRow) dto.ServiceLookupResponse {
	out := dto.ServiceLookupResponse{
		ID:          r.ID,
		Customer:    dto.CustomerRef{ID: r.CustomerID, Name: r.CustomerName},
		Phone:       r.Phone,
		ServiceType: dto.OptionResponse{ID: r.ServiceTypeID, Name: r.ServiceType},
		Address: dto.ServiceLookupAddressResponse{
			Line1: r.Address.Line1, Line2: r.Address.Line2, City: r.Address.City,
			State: r.Address.State, Zip: r.Address.Zip, County: r.Address.County,
		},
		InvoiceValue: r.InvoiceValue.String(),
		Status:       string(r.Status),
	}
	if r.ScheduledAt != nil {
		s := r.ScheduledAt.UTC().Format(timestampLayout)
		out.ScheduledAt = &s
	}
	return out
}

func toServiceLookupFiltersResponse(opts *service.ServiceLookupFilterOptions) dto.ServiceLookupFiltersResponse {
	out := dto.ServiceLookupFiltersResponse{
		Tabs:         toStrings(model.ServiceLookupTabs),
		Statuses:     toStrings(model.JobStatuses),
		ServiceTypes: make([]dto.OptionResponse, len(opts.ServiceTypes)),
		SortKeys:     toStrings(model.ServiceLookupSortKeys),
		DefaultSort:  dto.SortResponse{Key: string(model.ServiceLookupSortScheduledAt), Order: "asc"},
		Limits:       dto.PageLimitsResponse{Default: service.DefaultPageSize, Max: service.MaxPageSize},
	}
	for i, t := range opts.ServiceTypes {
		out.ServiceTypes[i] = dto.OptionResponse{ID: t.ID, Name: t.Name}
	}
	return out
}
