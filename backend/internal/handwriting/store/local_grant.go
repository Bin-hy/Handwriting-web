package store

import (
	"context"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
)

const localGrantColumns = `id, product_id, reservation_id, job_id, key_prefix, key_hash,
idempotency_key, pages, format, token_hash, status, expires_at, created_at, updated_at`

func scanLocalGrant(row rowScanner) (*domain.LocalExportGrant, error) {
	var (
		g      domain.LocalExportGrant
		status string
	)
	if err := row.Scan(&g.ID, &g.ProductID, &g.ReservationID, &g.JobID, &g.KeyPrefix, &g.KeyHash,
		&g.IdempotencyKey, &g.Pages, &g.Format, &g.TokenHash, &status, &g.ExpiresAt, &g.CreatedAt, &g.UpdatedAt); err != nil {
		return nil, err
	}
	g.Status = domain.LocalGrantStatus(status)
	return &g, nil
}

func (s *Store) CreateLocalGrant(ctx context.Context, g *domain.LocalExportGrant) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO local_export_grants
		(id, product_id, reservation_id, job_id, key_prefix, key_hash, idempotency_key, pages, format,
		token_hash, status, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, g.ProductID, g.ReservationID, g.JobID, g.KeyPrefix, g.KeyHash, g.IdempotencyKey,
		g.Pages, g.Format, g.TokenHash, string(g.Status), g.ExpiresAt, g.CreatedAt, g.UpdatedAt)
	return err
}

func (s *Store) GetLocalGrantByID(ctx context.Context, productID, id string) (*domain.LocalExportGrant, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+localGrantColumns+` FROM local_export_grants
		WHERE product_id = ? AND id = ?`, productID, id)
	return scanLocalGrant(row)
}

func (s *Store) GetLocalGrantByIdempotency(ctx context.Context, productID, idempotencyKey string) (*domain.LocalExportGrant, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+localGrantColumns+` FROM local_export_grants
		WHERE product_id = ? AND idempotency_key = ?`, productID, idempotencyKey)
	return scanLocalGrant(row)
}

func (s *Store) UpdateLocalGrantStatus(ctx context.Context, productID, id string, status domain.LocalGrantStatus, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE local_export_grants SET status = ?, updated_at = ?
		WHERE product_id = ? AND id = ? AND status NOT IN (?, ?, ?)`,
		string(status), at, productID, id,
		string(domain.LocalGrantCommitted), string(domain.LocalGrantReleased), string(domain.LocalGrantExpired))
	return err
}

func (s *Store) ListExpiredLocalGrants(ctx context.Context, now time.Time, limit int) ([]*domain.LocalExportGrant, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+localGrantColumns+` FROM local_export_grants
		WHERE status = ? AND expires_at < ? ORDER BY expires_at LIMIT ?`,
		string(domain.LocalGrantAuthorized), now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.LocalExportGrant
	for rows.Next() {
		g, err := scanLocalGrant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
