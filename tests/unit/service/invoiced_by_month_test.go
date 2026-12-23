package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"reportsgo/internal/model"
	"reportsgo/internal/service"
	servicemocks "reportsgo/tests/mocks/service"
)

func TestInvoicedByMonthGet(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC) }
	months := [12]model.Money{0, 0, 0, 0, 0, 0, 0, 0, 1000, 70880, 0, 0}
	taxes := [12]model.Money{0, 0, 0, 0, 0, 0, 0, 0, 76, 5400, 0, 0}

	tests := []struct {
		name      string
		year      string
		wantYear  int // the year the repository must be asked for; 0 means it must not be called
		repoErr   error
		wantTotal model.Money
		wantField string // field of the expected validation error
	}{
		{name: "defaults to the clock's year", year: "", wantYear: 2026, wantTotal: 71880},
		{name: "explicit year", year: " 2025 ", wantYear: 2025, wantTotal: 71880},
		{name: "not a number", year: "abc", wantField: "year"},
		{name: "below range", year: "1999", wantField: "year"},
		{name: "above range", year: "2101", wantField: "year"},
		{name: "storage failure is wrapped", year: "2026", wantYear: 2026, repoErr: errors.New("boom")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := servicemocks.NewMockInvoicedByMonthRepository(t)
			if tt.wantYear != 0 {
				repo.EXPECT().Months(mock.Anything, tt.wantYear).Return(months, taxes, tt.repoErr).Once()
			}

			res, err := service.NewInvoicedByMonthService(repo, now).Get(context.Background(), tt.year)

			switch {
			case tt.wantField != "":
				var invalid *model.InvalidInputError
				require.ErrorAs(t, err, &invalid)
				require.Len(t, invalid.Fields, 1)
				assert.Equal(t, tt.wantField, invalid.Fields[0].Field)
			case tt.repoErr != nil:
				require.ErrorIs(t, err, tt.repoErr)
			default:
				require.NoError(t, err)
				assert.Equal(t, tt.wantYear, res.Year)
				assert.Equal(t, months, res.Months)
				assert.Equal(t, tt.wantTotal, res.Total)
				assert.Equal(t, taxes, res.TaxMonths)
				assert.Equal(t, model.Money(5476), res.Tax)
			}
		})
	}
}
