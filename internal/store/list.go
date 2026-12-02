package store

import (
	"context"
	"database/sql"
	"time"

	"repair-ledger/internal/domain"
)

func (s *Store) List(ctx context.Context, options domain.ListOptions, asOf time.Time) ([]domain.Case, []domain.DuplicateWarning, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM cases`)
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()
	all := make([]domain.Case, 0, len(ids))
	for _, id := range ids {
		item, err := getCaseTx(ctx, tx, id)
		if err != nil {
			return nil, nil, err
		}
		all = append(all, item)
	}
	warnings := domain.FindDuplicates(all)
	filtered := domain.FilterCases(all, options, asOf)
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return filtered, warnings, nil
}
