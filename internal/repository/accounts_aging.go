package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"reportsgo/internal/model"
	"reportsgo/internal/repository/db"
)

// AccountsAgingRepository reads the Accounts Aging report. It works on a pool or inside a transaction.
type AccountsAgingRepository struct {
	conn db.DBTX
}

// NewAccountsAgingRepository returns a repository using conn, typically the shared pool.
func NewAccountsAgingRepository(conn db.DBTX) *AccountsAgingRepository {
	return &AccountsAgingRepository{conn: conn}
}

// Page returns one page of the report (up to q.Limit+1 rows, so the caller can tell whether more follow) and,
// when withSummary is set, the totals of the whole filtered set. The rows and the totals come from one snapshot,
// so the summary always describes the rows' set even while other connections commit. On a pool that is a
// read-only REPEATABLE READ transaction; a repository already bound to a transaction uses the caller's, which
// is its snapshot.
func (r *AccountsAgingRepository) Page(ctx context.Context, q model.AgingQuery, withSummary bool) (model.AgingPage, error) {
	if !withSummary {
		rows, err := listAging(ctx, r.conn, q)
		if err != nil {
			return model.AgingPage{}, err
		}
		return model.AgingPage{Rows: rows}, nil
	}

	var page model.AgingPage
	read := func(ctx context.Context, conn db.DBTX) error {
		rows, err := listAging(ctx, conn, q)
		if err != nil {
			return err
		}
		summary, err := summarizeAging(ctx, conn, q.Filter)
		if err != nil {
			return err
		}
		page = model.AgingPage{Rows: rows, Summary: &summary}
		return nil
	}

	if pool, ok := r.conn.(TxOptionsBeginner); ok {
		err := WithReadSnapshot(ctx, pool, func(ctx context.Context, tx pgx.Tx) error { return read(ctx, tx) })
		return page, err
	}
	return page, read(ctx, r.conn)
}

func listAging(ctx context.Context, conn db.DBTX, q model.AgingQuery) ([]model.AgingRow, error) {
	stmt, err := BuildAccountsAgingListQuery(q)
	if err != nil {
		return nil, err
	}

	rows, err := conn.Query(ctx, stmt.SQL, stmt.Args...)
	if err != nil {
		return nil, fmt.Errorf("query accounts aging report: %w", err)
	}
	defer rows.Close()

	out := make([]model.AgingRow, 0, q.Limit+1)
	for rows.Next() {
		var (
			row                         model.AgingRow
			cur, d1, d31, d61, d90, tot int64
		)
		if err := rows.Scan(
			&row.ID, &row.CustomerID, &row.LocationID, &row.CustomerName, &row.Location, &row.BillingEmail, &row.Phone,
			&cur, &d1, &d31, &d61, &d90, &tot, &row.SortValue,
		); err != nil {
			return nil, fmt.Errorf("scan accounts aging report row: %w", err)
		}
		row.Current, row.D1to30, row.D31to60, row.D61to90, row.D90Plus = model.Money(cur), model.Money(d1), model.Money(d31), model.Money(d61), model.Money(d90)
		row.Total = model.Money(tot)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read accounts aging report rows: %w", err)
	}
	return out, nil
}

func summarizeAging(ctx context.Context, conn db.DBTX, f model.AgingFilter) (model.AgingSummary, error) {
	stmt, err := BuildAccountsAgingSummaryQuery(f)
	if err != nil {
		return model.AgingSummary{}, err
	}

	var (
		s                           model.AgingSummary
		cur, d1, d31, d61, d90, tot int64
	)
	if err := conn.QueryRow(ctx, stmt.SQL, stmt.Args...).Scan(&s.Count, &cur, &d1, &d31, &d61, &d90, &tot,
		&s.NCurrent, &s.N1to30, &s.N31to60, &s.N61to90, &s.N90Plus); err != nil {
		return model.AgingSummary{}, fmt.Errorf("query accounts aging summary: %w", err)
	}
	s.Current, s.D1to30, s.D31to60, s.D61to90, s.D90Plus = model.Money(cur), model.Money(d1), model.Money(d31), model.Money(d61), model.Money(d90)
	s.Total = model.Money(tot)
	return s, nil
}

// ServiceTypes lists the options for the Service Type filter.
func (r *AccountsAgingRepository) ServiceTypes(ctx context.Context) ([]model.ServiceType, error) {
	return lookup[model.ServiceType](ctx, r.conn, "service types", listServiceTypesSQL)
}
