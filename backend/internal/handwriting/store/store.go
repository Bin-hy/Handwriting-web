package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
)

type Store struct {
	db *sql.DB
}

func New(db *sql.DB) *Store {
	return &Store{db: db}
}

const jobColumns = `id, product_id, reservation_id, key_prefix, idempotency_key, status, pages, format,
input_json, error_code, error_message, pdf_object_key, pdf_size_bytes, worker_id, attempts,
created_at, queued_at, started_at, finished_at, expires_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanJob(row rowScanner) (*domain.ExportJob, error) {
	var (
		j          domain.ExportJob
		status     string
		errCode    sql.NullString
		errMessage sql.NullString
		pdfKey     sql.NullString
		pdfSize    sql.NullInt64
		workerID   sql.NullString
		queuedAt   sql.NullTime
		startedAt  sql.NullTime
		finishedAt sql.NullTime
		expiresAt  sql.NullTime
	)
	if err := row.Scan(&j.ID, &j.ProductID, &j.ReservationID, &j.KeyPrefix, &j.IdempotencyKey,
		&status, &j.Pages, &j.Format, &j.InputJSON, &errCode, &errMessage, &pdfKey, &pdfSize, &workerID,
		&j.Attempts, &j.CreatedAt, &queuedAt, &startedAt, &finishedAt, &expiresAt); err != nil {
		return nil, err
	}
	j.Status = domain.JobStatus(status)
	if errCode.Valid {
		v := errCode.String
		j.ErrorCode = &v
	}
	if errMessage.Valid {
		v := errMessage.String
		j.ErrorMessage = &v
	}
	if pdfKey.Valid {
		v := pdfKey.String
		j.PDFObjectKey = &v
	}
	if pdfSize.Valid {
		v := pdfSize.Int64
		j.PDFSizeBytes = &v
	}
	if workerID.Valid {
		v := workerID.String
		j.WorkerID = &v
	}
	if queuedAt.Valid {
		v := queuedAt.Time
		j.QueuedAt = &v
	}
	if startedAt.Valid {
		v := startedAt.Time
		j.StartedAt = &v
	}
	if finishedAt.Valid {
		v := finishedAt.Time
		j.FinishedAt = &v
	}
	if expiresAt.Valid {
		v := expiresAt.Time
		j.ExpiresAt = &v
	}
	return &j, nil
}

func (s *Store) CreateJob(ctx context.Context, j *domain.ExportJob) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO export_jobs
		(id, product_id, reservation_id, key_prefix, idempotency_key, status, pages, format, input_json,
		created_at, queued_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.ProductID, j.ReservationID, j.KeyPrefix, j.IdempotencyKey, string(j.Status),
		j.Pages, j.Format, j.InputJSON, j.CreatedAt, j.QueuedAt, nullTime(j.ExpiresAt))
	return err
}

func (s *Store) GetJob(ctx context.Context, id string) (*domain.ExportJob, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM export_jobs WHERE id = ?`, id)
	return scanJob(row)
}

func (s *Store) GetJobByIdempotency(ctx context.Context, productID, idempotencyKey string) (*domain.ExportJob, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM export_jobs WHERE product_id = ? AND idempotency_key = ?`, productID, idempotencyKey)
	return scanJob(row)
}

func (s *Store) MarkRendering(ctx context.Context, id, workerID string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE export_jobs SET status = ?, worker_id = ?, started_at = ? WHERE id = ? AND status = ?`,
		string(domain.JobRendering), workerID, at, id, string(domain.JobQueued))
	return err
}

func (s *Store) CompleteJob(ctx context.Context, id, pdfKey string, size int64, workerID string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE export_jobs SET status = ?, pdf_object_key = ?, pdf_size_bytes = ?,
		worker_id = ?, finished_at = ?, error_code = NULL, error_message = NULL WHERE id = ?`,
		string(domain.JobSucceeded), pdfKey, size, workerID, at, id)
	return err
}

func (s *Store) FailJob(ctx context.Context, id, code, message string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE export_jobs SET status = ?, error_code = ?, error_message = ?, finished_at = ? WHERE id = ?`,
		string(domain.JobFailed), code, message, at, id)
	return err
}

func (s *Store) RequeueJob(ctx context.Context, id string, at time.Time) (int, error) {
	if _, err := s.db.ExecContext(ctx, `UPDATE export_jobs SET status = ?, attempts = attempts + 1,
		started_at = NULL, worker_id = NULL, error_code = NULL, error_message = NULL, queued_at = ? WHERE id = ?`,
		string(domain.JobQueued), at, id); err != nil {
		return 0, err
	}
	var attempts int
	err := s.db.QueryRowContext(ctx, `SELECT attempts FROM export_jobs WHERE id = ?`, id).Scan(&attempts)
	return attempts, err
}

func (s *Store) AppendEvent(ctx context.Context, jobID, status, message string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO job_events (job_id, status, message, created_at) VALUES (?, ?, ?, ?)`,
		jobID, status, message, at)
	return err
}

func (s *Store) ListStuckJobs(ctx context.Context, olderThan time.Time) ([]*domain.ExportJob, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+jobColumns+` FROM export_jobs
		WHERE status IN (?, ?) AND created_at < ?`, string(domain.JobQueued), string(domain.JobRendering), olderThan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.ExportJob
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) CreateAsset(ctx context.Context, a *domain.Asset) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO assets
		(id, product_id, kind, object_key, sha256, size_bytes, mime, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ProductID, a.Kind, a.ObjectKey, a.SHA256, a.SizeBytes, a.Mime, a.CreatedAt, a.ExpiresAt)
	return err
}

func (s *Store) GetAsset(ctx context.Context, id string) (*domain.Asset, error) {
	var a domain.Asset
	err := s.db.QueryRowContext(ctx, `SELECT id, product_id, kind, object_key, sha256, size_bytes, mime, created_at, expires_at
		FROM assets WHERE id = ?`, id).
		Scan(&a.ID, &a.ProductID, &a.Kind, &a.ObjectKey, &a.SHA256, &a.SizeBytes, &a.Mime, &a.CreatedAt, &a.ExpiresAt)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) FindAssetByHash(ctx context.Context, productID string, sha []byte) (*domain.Asset, error) {
	var a domain.Asset
	err := s.db.QueryRowContext(ctx, `SELECT id, product_id, kind, object_key, sha256, size_bytes, mime, created_at, expires_at
		FROM assets WHERE product_id = ? AND sha256 = ? LIMIT 1`, productID, sha).
		Scan(&a.ID, &a.ProductID, &a.Kind, &a.ObjectKey, &a.SHA256, &a.SizeBytes, &a.Mime, &a.CreatedAt, &a.ExpiresAt)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) GetAssetsByIDs(ctx context.Context, productID string, ids []string) ([]*domain.Asset, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	parts := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, productID)
	for i, id := range ids {
		parts[i] = "?"
		args = append(args, id)
	}
	query := `SELECT id, product_id, kind, object_key, sha256, size_bytes, mime, created_at, expires_at
		FROM assets WHERE product_id = ? AND id IN (` + strings.Join(parts, ",") + `)`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.Asset
	for rows.Next() {
		var a domain.Asset
		if err := rows.Scan(&a.ID, &a.ProductID, &a.Kind, &a.ObjectKey, &a.SHA256, &a.SizeBytes, &a.Mime, &a.CreatedAt, &a.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

func (s *Store) ListExpiredAssets(ctx context.Context, before time.Time, limit int) ([]*domain.Asset, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, kind, object_key, sha256, size_bytes, mime, created_at, expires_at
		FROM assets WHERE expires_at < ? LIMIT ?`, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.Asset
	for rows.Next() {
		var a domain.Asset
		if err := rows.Scan(&a.ID, &a.ProductID, &a.Kind, &a.ObjectKey, &a.SHA256, &a.SizeBytes, &a.Mime, &a.CreatedAt, &a.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

func (s *Store) DeleteAsset(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM assets WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete asset: %w", err)
	}
	return nil
}

func nullTime(v *time.Time) any {
	if v == nil {
		return nil
	}
	return *v
}
