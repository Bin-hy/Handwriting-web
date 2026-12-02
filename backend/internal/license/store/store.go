package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"handwriting/web/backend/internal/license/domain"
)

type Store struct {
	db *sql.DB
}

func New(db *sql.DB) *Store {
	return &Store{db: db}
}

const keyColumns = `id, product_id, batch_id, sku_id, key_hash, key_ciphertext, key_enc_version,
key_prefix, key_last4, status, expires_at, remaining_uses, daily_export_cap, daily_page_cap,
max_pages_per_job, active_reservation_id, revoked_at, revoked_by, revoke_reason,
sold_at, sold_source, sold_order_id, created_at, updated_at`

const reservationColumns = `id, product_id, key_id, job_id, idempotency_key, pages, status,
expires_at, created_at, committed_at, released_at, release_reason`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanKey(row rowScanner) (*domain.LicenseKey, error) {
	var (
		k         domain.LicenseKey
		status    string
		expires   sql.NullTime
		remaining sql.NullInt64
		active    sql.NullString
		revokedAt sql.NullTime
		revokedBy sql.NullString
		reason    sql.NullString
		soldAt    sql.NullTime
		soldSrc   sql.NullString
		soldOrder sql.NullString
	)
	if err := row.Scan(
		&k.ID, &k.ProductID, &k.BatchID, &k.SKUID, &k.KeyHash, &k.KeyCiphertext, &k.KeyEncVersion,
		&k.KeyPrefix, &k.KeyLast4, &status, &expires, &remaining, &k.DailyExportCap, &k.DailyPageCap,
		&k.MaxPagesPerJob, &active, &revokedAt, &revokedBy, &reason,
		&soldAt, &soldSrc, &soldOrder, &k.CreatedAt, &k.UpdatedAt,
	); err != nil {
		return nil, err
	}
	k.Status = domain.KeyStatus(status)
	if expires.Valid {
		v := expires.Time
		k.ExpiresAt = &v
	}
	if remaining.Valid {
		v := remaining.Int64
		k.RemainingUses = &v
	}
	if active.Valid {
		v := active.String
		k.ActiveReservationID = &v
	}
	if revokedAt.Valid {
		v := revokedAt.Time
		k.RevokedAt = &v
	}
	if revokedBy.Valid {
		v := revokedBy.String
		k.RevokedBy = &v
	}
	if reason.Valid {
		v := reason.String
		k.RevokeReason = &v
	}
	if soldAt.Valid {
		v := soldAt.Time
		k.SoldAt = &v
	}
	if soldSrc.Valid {
		k.SoldSource = soldSrc.String
	}
	if soldOrder.Valid {
		v := soldOrder.String
		k.SoldOrderID = &v
	}
	return &k, nil
}

func scanReservation(row rowScanner) (*domain.Reservation, error) {
	var (
		r         domain.Reservation
		status    string
		committed sql.NullTime
		released  sql.NullTime
		reason    sql.NullString
	)
	if err := row.Scan(
		&r.ID, &r.ProductID, &r.KeyID, &r.JobID, &r.IdempotencyKey, &r.Pages, &status,
		&r.ExpiresAt, &r.CreatedAt, &committed, &released, &reason,
	); err != nil {
		return nil, err
	}
	r.Status = domain.ReservationStatus(status)
	if committed.Valid {
		v := committed.Time
		r.CommittedAt = &v
	}
	if released.Valid {
		v := released.Time
		r.ReleasedAt = &v
	}
	if reason.Valid {
		v := reason.String
		r.ReleaseReason = &v
	}
	return &r, nil
}

func (s *Store) FindKeyForUpdate(ctx context.Context, tx *sql.Tx, productID string, keyHash []byte) (*domain.LicenseKey, error) {
	row := tx.QueryRowContext(ctx, `SELECT `+keyColumns+` FROM license_keys WHERE product_id = ? AND key_hash = ? FOR UPDATE`, productID, keyHash)
	return scanKey(row)
}

func (s *Store) FindKeyByHash(ctx context.Context, productID string, keyHash []byte) (*domain.LicenseKey, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+keyColumns+` FROM license_keys WHERE product_id = ? AND key_hash = ?`, productID, keyHash)
	return scanKey(row)
}

func (s *Store) GetKeyForUpdateByID(ctx context.Context, tx *sql.Tx, keyID string) (*domain.LicenseKey, error) {
	row := tx.QueryRowContext(ctx, `SELECT `+keyColumns+` FROM license_keys WHERE id = ? FOR UPDATE`, keyID)
	return scanKey(row)
}

func (s *Store) FindReservationByIdempotency(ctx context.Context, tx *sql.Tx, productID, idempotencyKey string) (*domain.Reservation, error) {
	row := tx.QueryRowContext(ctx, `SELECT `+reservationColumns+` FROM export_reservations WHERE product_id = ? AND idempotency_key = ? FOR UPDATE`, productID, idempotencyKey)
	return scanReservation(row)
}

func (s *Store) GetReservationForUpdate(ctx context.Context, tx *sql.Tx, reservationID string) (*domain.Reservation, error) {
	row := tx.QueryRowContext(ctx, `SELECT `+reservationColumns+` FROM export_reservations WHERE id = ? FOR UPDATE`, reservationID)
	return scanReservation(row)
}

func (s *Store) InsertReservation(ctx context.Context, tx *sql.Tx, r *domain.Reservation) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO export_reservations
		(id, product_id, key_id, job_id, idempotency_key, pages, status, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ProductID, r.KeyID, r.JobID, r.IdempotencyKey, r.Pages, string(r.Status), r.ExpiresAt, r.CreatedAt)
	return err
}

func (s *Store) CommitReservation(ctx context.Context, tx *sql.Tx, reservationID string, at time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE export_reservations SET status = ?, committed_at = ? WHERE id = ?`,
		string(domain.ReservationCommitted), at, reservationID)
	return err
}

func (s *Store) ReleaseReservation(ctx context.Context, tx *sql.Tx, reservationID string, at time.Time, reason string) error {
	_, err := tx.ExecContext(ctx, `UPDATE export_reservations SET status = ?, released_at = ?, release_reason = ? WHERE id = ?`,
		string(domain.ReservationReleased), at, reason, reservationID)
	return err
}

func (s *Store) SaveKeyReservation(ctx context.Context, tx *sql.Tx, keyID string, reservationID *string, remaining *int64, status domain.KeyStatus) error {
	_, err := tx.ExecContext(ctx, `UPDATE license_keys SET active_reservation_id = ?, remaining_uses = ?, status = ? WHERE id = ?`,
		nullString(reservationID), nullInt64(remaining), string(status), keyID)
	return err
}

func (s *Store) ClearKeyReservation(ctx context.Context, tx *sql.Tx, keyID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE license_keys SET active_reservation_id = NULL WHERE id = ?`, keyID)
	return err
}

func (s *Store) RestoreKeyQuota(ctx context.Context, tx *sql.Tx, keyID string, remaining *int64, status domain.KeyStatus) error {
	_, err := tx.ExecContext(ctx, `UPDATE license_keys SET active_reservation_id = NULL, remaining_uses = ?, status = ? WHERE id = ?`,
		nullInt64(remaining), string(status), keyID)
	return err
}

func (s *Store) AddDailyUsage(ctx context.Context, tx *sql.Tx, keyID string, day time.Time, exportsDelta, pagesDelta int) (int, int, error) {
	dayText := day.Format("2006-01-02")
	_, err := tx.ExecContext(ctx, `INSERT INTO license_daily_usage (key_id, usage_date, exports, pages)
		VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE exports = GREATEST(0, exports + ?),
		pages = GREATEST(0, pages + ?)`,
		keyID, dayText, exportsDelta, pagesDelta, exportsDelta, pagesDelta)
	if err != nil {
		return 0, 0, err
	}
	var exports, pages int
	err = tx.QueryRowContext(ctx, `SELECT exports, pages FROM license_daily_usage WHERE key_id = ? AND usage_date = ?`, keyID, dayText).Scan(&exports, &pages)
	return exports, pages, err
}

func (s *Store) GetDailyUsage(ctx context.Context, keyID string, day time.Time) (int, int, error) {
	var exports, pages int
	err := s.db.QueryRowContext(ctx, `SELECT exports, pages FROM license_daily_usage WHERE key_id = ? AND usage_date = ?`,
		keyID, day.Format("2006-01-02")).Scan(&exports, &pages)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return exports, pages, err
}

func (s *Store) InsertRedemption(ctx context.Context, tx *sql.Tx, r *domain.Redemption) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO redemptions
		(id, product_id, key_id, reservation_id, job_id, ip, user_agent, pages, status, error_code, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ProductID, r.KeyID, r.ReservationID, r.JobID, r.IP, r.UserAgent, r.Pages,
		string(r.Status), nullString(r.ErrorCode), r.CreatedAt, r.UpdatedAt)
	return err
}

func (s *Store) SetRedemptionStatusByJob(ctx context.Context, tx *sql.Tx, jobID string, status domain.RedemptionStatus, code *string) error {
	_, err := tx.ExecContext(ctx, `UPDATE redemptions SET status = ?, error_code = ?, updated_at = ? WHERE job_id = ?`,
		string(status), nullString(code), time.Now().UTC(), jobID)
	return err
}

func (s *Store) GetProduct(ctx context.Context, id string) (*domain.Product, error) {
	var p domain.Product
	err := s.db.QueryRowContext(ctx, `SELECT id, code, name, key_prefix, status, created_at, updated_at FROM products WHERE id = ?`, id).
		Scan(&p.ID, &p.Code, &p.Name, &p.KeyPrefix, &p.Status, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) GetServiceClient(ctx context.Context, clientID string) (*domain.ServiceClient, *domain.Product, error) {
	var (
		c      domain.ServiceClient
		p      domain.Product
		cstate string
		pstate string
		last   sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `SELECT c.id, c.product_id, c.name, c.client_id, c.secret_hash, c.status, c.last_used_at, c.created_at,
		p.id, p.code, p.name, p.key_prefix, p.status
		FROM service_clients c JOIN products p ON p.id = c.product_id
		WHERE c.client_id = ?`, clientID).
		Scan(&c.ID, &c.ProductID, &c.Name, &c.ClientID, &c.SecretHash, &cstate, &last, &c.CreatedAt,
			&p.ID, &p.Code, &p.Name, &p.KeyPrefix, &pstate)
	if err != nil {
		return nil, nil, err
	}
	c.Status = cstate
	p.Status = pstate
	if last.Valid {
		v := last.Time
		c.LastUsedAt = &v
	}
	return &c, &p, nil
}

func (s *Store) TouchServiceClient(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE service_clients SET last_used_at = ? WHERE id = ?`, at, id)
	return err
}

func (s *Store) GetSKU(ctx context.Context, id string) (*domain.SKU, error) {
	var (
		sku  domain.SKU
		meta []byte
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, product_id, code, name, price_cents, currency, status, metadata, created_at, updated_at FROM skus WHERE id = ?`, id).
		Scan(&sku.ID, &sku.ProductID, &sku.Code, &sku.Name, &sku.PriceCents, &sku.Currency, &sku.Status, &meta, &sku.CreatedAt, &sku.UpdatedAt)
	if err != nil {
		return nil, err
	}
	sku.Metadata = meta
	return &sku, nil
}

func (s *Store) GetKeyTemplate(ctx context.Context, id string) (*domain.KeyTemplate, error) {
	var (
		tpl          domain.KeyTemplate
		kind         string
		validityDays sql.NullInt64
		maxUses      sql.NullInt64
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, product_id, name, quota_kind, validity_days, max_uses,
		daily_export_cap, daily_page_cap, max_pages_per_job, status, created_at, updated_at
		FROM key_templates WHERE id = ?`, id).
		Scan(&tpl.ID, &tpl.ProductID, &tpl.Name, &kind, &validityDays, &maxUses,
			&tpl.DailyExportCap, &tpl.DailyPageCap, &tpl.MaxPagesPerJob, &tpl.Status, &tpl.CreatedAt, &tpl.UpdatedAt)
	if err != nil {
		return nil, err
	}
	tpl.QuotaKind = domain.QuotaKind(kind)
	if validityDays.Valid {
		v := int(validityDays.Int64)
		tpl.ValidityDays = &v
	}
	if maxUses.Valid {
		v := maxUses.Int64
		tpl.MaxUses = &v
	}
	return &tpl, nil
}

func (s *Store) GetBatch(ctx context.Context, id string) (*domain.KeyBatch, error) {
	var (
		b      domain.KeyBatch
		status string
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, product_id, sku_id, template_id, quantity, note, status, created_by, created_at
		FROM key_batches WHERE id = ?`, id).
		Scan(&b.ID, &b.ProductID, &b.SKUID, &b.TemplateID, &b.Quantity, &b.Note, &status, &b.CreatedBy, &b.CreatedAt)
	if err != nil {
		return nil, err
	}
	b.Status = domain.BatchStatus(status)
	return &b, nil
}

func (s *Store) CreateBatch(ctx context.Context, batch *domain.KeyBatch, keys []*domain.LicenseKey) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin create batch: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if _, err := tx.ExecContext(ctx, `INSERT INTO key_batches
		(id, product_id, sku_id, template_id, quantity, note, status, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		batch.ID, batch.ProductID, batch.SKUID, batch.TemplateID, batch.Quantity, batch.Note,
		string(batch.Status), batch.CreatedBy, batch.CreatedAt); err != nil {
		return fmt.Errorf("insert batch: %w", err)
	}

	const fields = 17
	chunk := 300
	for start := 0; start < len(keys); start += chunk {
		end := start + chunk
		if end > len(keys) {
			end = len(keys)
		}
		part := keys[start:end]
		placeholders := make([]string, 0, len(part))
		args := make([]any, 0, len(part)*fields)
		for _, k := range part {
			placeholders = append(placeholders, "(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")
			args = append(args, k.ID, k.ProductID, k.BatchID, k.SKUID, k.KeyHash, k.KeyCiphertext,
				k.KeyEncVersion, k.KeyPrefix, k.KeyLast4, string(k.Status), nullTime(k.ExpiresAt),
				nullInt64(k.RemainingUses), k.DailyExportCap, k.DailyPageCap, k.MaxPagesPerJob,
				k.CreatedAt, k.UpdatedAt)
		}
		query := `INSERT INTO license_keys
			(id, product_id, batch_id, sku_id, key_hash, key_ciphertext, key_enc_version,
			key_prefix, key_last4, status, expires_at, remaining_uses, daily_export_cap, daily_page_cap,
			max_pages_per_job, created_at, updated_at) VALUES ` + strings.Join(placeholders, ",")
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("insert keys: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit create batch: %w", err)
	}
	committed = true
	return nil
}

func (s *Store) ListKeysByBatch(ctx context.Context, batchID string) ([]*domain.LicenseKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+keyColumns+` FROM license_keys WHERE batch_id = ? ORDER BY created_at, id`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []*domain.LicenseKey
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

func (s *Store) UpdateBatchStatus(ctx context.Context, batchID string, status domain.BatchStatus) error {
	_, err := s.db.ExecContext(ctx, `UPDATE key_batches SET status = ? WHERE id = ?`, string(status), batchID)
	return err
}

func (s *Store) InsertCardPoolExport(ctx context.Context, e *domain.CardPoolExport) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO card_pool_exports (id, batch_id, count, exported_by, ip, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, e.ID, e.BatchID, e.Count, e.ExportedBy, e.IP, e.CreatedAt)
	return err
}

func (s *Store) RecordAudit(ctx context.Context, a *domain.AuditLog) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit_logs
		(id, product_id, actor_type, actor_id, action, target_type, target_id, before_json, after_json, ip, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ProductID, a.ActorType, a.ActorID, a.Action, a.TargetType, a.TargetID,
		nullBytes(a.BeforeJSON), nullBytes(a.AfterJSON), a.IP, a.CreatedAt)
	return err
}

func nullTime(v *time.Time) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullString(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullBytes(v []byte) any {
	if len(v) == 0 {
		return nil
	}
	return v
}

const adminColumns = `id, username, password_hash, totp_secret_ciphertext, role, status,
failed_attempts, locked_until, last_login_at, created_at, updated_at`

func scanAdmin(row rowScanner) (*domain.AdminUser, error) {
	var (
		a        domain.AdminUser
		role     string
		status   string
		secret   []byte
		locked   sql.NullTime
		lastSeen sql.NullTime
	)
	if err := row.Scan(&a.ID, &a.Username, &a.PasswordHash, &secret, &role, &status,
		&a.FailedAttempts, &locked, &lastSeen, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	a.Role = domain.AdminRole(role)
	a.Status = status
	a.TOTPSecretCiphertext = secret
	if locked.Valid {
		v := locked.Time
		a.LockedUntil = &v
	}
	if lastSeen.Valid {
		v := lastSeen.Time
		a.LastLoginAt = &v
	}
	return &a, nil
}

func (s *Store) GetAdminByUsername(ctx context.Context, username string) (*domain.AdminUser, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+adminColumns+` FROM admin_users WHERE username = ?`, username)
	return scanAdmin(row)
}

func (s *Store) GetAdminByID(ctx context.Context, id string) (*domain.AdminUser, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+adminColumns+` FROM admin_users WHERE id = ?`, id)
	return scanAdmin(row)
}

func (s *Store) CreateAdmin(ctx context.Context, a *domain.AdminUser) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO admin_users
		(id, username, password_hash, totp_secret_ciphertext, role, status, failed_attempts, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Username, a.PasswordHash, nullBytes(a.TOTPSecretCiphertext), string(a.Role), a.Status,
		a.FailedAttempts, a.CreatedAt, a.UpdatedAt)
	return err
}

func (s *Store) UpdateAdminLogin(ctx context.Context, id string, at time.Time, failed int, lockedUntil *time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE admin_users SET failed_attempts = ?, locked_until = ?, last_login_at = ? WHERE id = ?`,
		failed, nullTime(lockedUntil), at, id)
	return err
}

func (s *Store) SetAdminTOTP(ctx context.Context, id string, secret []byte) error {
	_, err := s.db.ExecContext(ctx, `UPDATE admin_users SET totp_secret_ciphertext = ? WHERE id = ?`, nullBytes(secret), id)
	return err
}
