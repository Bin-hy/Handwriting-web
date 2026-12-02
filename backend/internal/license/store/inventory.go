package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrInsufficientUnsold     = errors.New("insufficient unsold keys")
	ErrInsufficientManualSold = errors.New("insufficient manually sold keys")
)

type BatchInventory struct {
	Total      int
	Available  int
	Sold       int
	ManualSold int
	Exhausted  int
	Revoked    int
	Expired    int
}

func (s *Store) BatchInventory(ctx context.Context, batchID string) (*BatchInventory, error) {
	var inv BatchInventory
	err := s.db.QueryRowContext(ctx, `SELECT
		COUNT(*),
		COALESCE(SUM(sold_at IS NULL AND status = 'active'), 0),
		COALESCE(SUM(sold_at IS NOT NULL), 0),
		COALESCE(SUM(sold_at IS NOT NULL AND sold_source = 'manual'), 0),
		COALESCE(SUM(status = 'exhausted'), 0),
		COALESCE(SUM(status = 'revoked'), 0),
		COALESCE(SUM(status = 'expired'), 0)
		FROM license_keys WHERE batch_id = ?`, batchID).
		Scan(&inv.Total, &inv.Available, &inv.Sold, &inv.ManualSold, &inv.Exhausted, &inv.Revoked, &inv.Expired)
	if err != nil {
		return nil, err
	}
	return &inv, nil
}

func (s *Store) ProductAvailableKeys(ctx context.Context, productID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM license_keys
		WHERE product_id = ? AND sold_at IS NULL AND status = 'active'`, productID).Scan(&n)
	return n, err
}

func (s *Store) CountManualSold(ctx context.Context, batchID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM license_keys
		WHERE batch_id = ? AND sold_at IS NOT NULL AND sold_source = 'manual'`, batchID).Scan(&n)
	return n, err
}

func (s *Store) MarkKeysSold(ctx context.Context, batchID string, count int, at time.Time) (int, error) {
	if count <= 0 {
		return 0, fmt.Errorf("count must be positive")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	rows, err := tx.QueryContext(ctx, `SELECT id FROM license_keys
		WHERE batch_id = ? AND sold_at IS NULL AND status = 'active'
		ORDER BY created_at, id LIMIT ? FOR UPDATE`, batchID, count)
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0, count)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if len(ids) < count {
		return 0, ErrInsufficientUnsold
	}

	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, at)
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE license_keys SET sold_at = ?, sold_source = 'manual', sold_order_id = NULL
		WHERE id IN (`+strings.Join(placeholders, ",")+`)`, args...); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	committed = true
	return len(ids), nil
}

func (s *Store) UnmarkManualSold(ctx context.Context, batchID string, count int) (int, error) {
	if count <= 0 {
		return 0, fmt.Errorf("count must be positive")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	rows, err := tx.QueryContext(ctx, `SELECT k.id FROM license_keys k
		WHERE k.batch_id = ? AND k.sold_at IS NOT NULL AND k.sold_source = 'manual'
		AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.key_id = k.id)
		ORDER BY k.sold_at, k.id LIMIT ? FOR UPDATE`, batchID, count)
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0, count)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if len(ids) < count {
		return 0, ErrInsufficientManualSold
	}

	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE license_keys SET sold_at = NULL, sold_source = '', sold_order_id = NULL
		WHERE id IN (`+strings.Join(placeholders, ",")+`)`, args...); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	committed = true
	return len(ids), nil
}

func (s *Store) BindOrderKeyAndMarkSold(ctx context.Context, orderID, keyID string, at time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if _, err := tx.ExecContext(ctx, `UPDATE orders SET key_id = ? WHERE id = ?`, keyID, orderID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE license_keys
		SET sold_at = COALESCE(sold_at, ?), sold_source = 'order', sold_order_id = ?
		WHERE id = ?`, at, orderID, keyID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}
