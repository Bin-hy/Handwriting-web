package store

import (
	"context"
	"database/sql"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
)

const importColumns = `id, product_id, idempotency_key, status, stage, input_object_key, input_kind,
extract_regions, pages_count, pages_json, regions_json, omml_count, error_code, error_message,
worker_id, attempts, created_at, queued_at, started_at, finished_at, expires_at`

func scanImport(row rowScanner) (*domain.ImportJob, error) {
	var (
		j          domain.ImportJob
		status     string
		stage      sql.NullString
		pagesCount sql.NullInt64
		pagesJSON  []byte
		regions    []byte
		errCode    sql.NullString
		errMessage sql.NullString
		workerID   sql.NullString
		queuedAt   sql.NullTime
		startedAt  sql.NullTime
		finishedAt sql.NullTime
		expiresAt  sql.NullTime
	)
	if err := row.Scan(&j.ID, &j.ProductID, &j.IdempotencyKey, &status, &stage, &j.InputObjectKey, &j.InputKind,
		&j.ExtractRegions, &pagesCount, &pagesJSON, &regions, &j.OMMLCount, &errCode, &errMessage,
		&workerID, &j.Attempts, &j.CreatedAt, &queuedAt, &startedAt, &finishedAt, &expiresAt); err != nil {
		return nil, err
	}
	j.Status = domain.JobStatus(status)
	if stage.Valid {
		j.Stage = stage.String
	}
	if pagesCount.Valid {
		j.PagesCount = int(pagesCount.Int64)
	}
	j.PagesJSON = pagesJSON
	j.RegionsJSON = regions
	if errCode.Valid {
		v := errCode.String
		j.ErrorCode = &v
	}
	if errMessage.Valid {
		v := errMessage.String
		j.ErrorMessage = &v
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

func (s *Store) CreateImportJob(ctx context.Context, j *domain.ImportJob) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO import_jobs
		(id, product_id, idempotency_key, status, stage, input_object_key, input_kind, extract_regions,
		attempts, created_at, queued_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.ProductID, j.IdempotencyKey, string(j.Status), nullString(j.Stage), j.InputObjectKey, j.InputKind,
		j.ExtractRegions, j.Attempts, j.CreatedAt, nullTime(j.QueuedAt))
	return err
}

func (s *Store) GetImportJob(ctx context.Context, id string) (*domain.ImportJob, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+importColumns+` FROM import_jobs WHERE id = ?`, id)
	return scanImport(row)
}

func (s *Store) GetImportByIdempotency(ctx context.Context, productID, idempotencyKey string) (*domain.ImportJob, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+importColumns+` FROM import_jobs
		WHERE product_id = ? AND idempotency_key = ?`, productID, idempotencyKey)
	return scanImport(row)
}

func (s *Store) MarkImportRunning(ctx context.Context, id, workerID string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE import_jobs SET status = ?, worker_id = ?, started_at = ?
		WHERE id = ? AND status = ?`,
		string(domain.JobRunning), workerID, at, id, string(domain.JobQueued))
	return err
}

func (s *Store) SetImportStage(ctx context.Context, id, stage string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE import_jobs SET stage = ?,
		status = IF(status = ?, ?, status), started_at = IFNULL(started_at, ?)
		WHERE id = ? AND status IN (?, ?)`,
		stage, string(domain.JobQueued), string(domain.JobRunning), at, id,
		string(domain.JobQueued), string(domain.JobRunning))
	return err
}

func (s *Store) CompleteImport(ctx context.Context, id string, pages, regions []byte, omml int,
	workerID string, at, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE import_jobs SET status = ?, pages_json = ?,
		pages_count = JSON_LENGTH(?), regions_json = ?, omml_count = ?, worker_id = ?, finished_at = ?,
		expires_at = ?, error_code = NULL, error_message = NULL, stage = NULL WHERE id = ?`,
		string(domain.JobSucceeded), pages, pages, nullBytes(regions), omml, workerID, at, expiresAt, id)
	return err
}

func (s *Store) FailImport(ctx context.Context, id, code, message string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE import_jobs SET status = ?, error_code = ?, error_message = ?,
		finished_at = ?, stage = NULL WHERE id = ?`,
		string(domain.JobFailed), code, message, at, id)
	return err
}

func (s *Store) RequeueImport(ctx context.Context, id string, at time.Time) (int, error) {
	if _, err := s.db.ExecContext(ctx, `UPDATE import_jobs SET status = ?, attempts = attempts + 1,
		stage = NULL, started_at = NULL, worker_id = NULL, error_code = NULL, error_message = NULL,
		queued_at = ? WHERE id = ?`,
		string(domain.JobQueued), at, id); err != nil {
		return 0, err
	}
	var attempts int
	err := s.db.QueryRowContext(ctx, `SELECT attempts FROM import_jobs WHERE id = ?`, id).Scan(&attempts)
	return attempts, err
}

func (s *Store) ListStuckImports(ctx context.Context, olderThan time.Time) ([]*domain.ImportJob, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+importColumns+` FROM import_jobs
		WHERE status IN (?, ?) AND created_at < ?`,
		string(domain.JobQueued), string(domain.JobRendering), olderThan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.ImportJob
	for rows.Next() {
		j, err := scanImport(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) ListExpiredImports(ctx context.Context, now time.Time) ([]*domain.ImportJob, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+importColumns+` FROM import_jobs
		WHERE status = ? AND expires_at IS NOT NULL AND expires_at < ? AND pages_json IS NOT NULL
		ORDER BY expires_at LIMIT 100`, string(domain.JobSucceeded), now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.ImportJob
	for rows.Next() {
		j, err := scanImport(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) PurgeImportPages(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE import_jobs SET pages_json = NULL, regions_json = NULL,
		pages_count = 0, expires_at = NULL WHERE id = ?`, id)
	return err
}

func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func nullBytes(v []byte) any {
	if len(v) == 0 {
		return nil
	}
	return v
}
