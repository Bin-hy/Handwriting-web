package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"handwriting/web/backend/internal/license/domain"
)

func (s *Store) ListProducts(ctx context.Context) ([]*domain.Product, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, code, name, key_prefix, status, created_at, updated_at FROM products ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.Product
	for rows.Next() {
		var p domain.Product
		if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.KeyPrefix, &p.Status, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

func (s *Store) CreateProduct(ctx context.Context, p *domain.Product) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO products (id, code, name, key_prefix, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, p.ID, p.Code, p.Name, p.KeyPrefix, p.Status, p.CreatedAt, p.UpdatedAt)
	return err
}

func (s *Store) UpdateProduct(ctx context.Context, p *domain.Product) error {
	_, err := s.db.ExecContext(ctx, `UPDATE products SET name = ?, status = ? WHERE id = ?`, p.Name, p.Status, p.ID)
	return err
}

func (s *Store) ListSKUs(ctx context.Context, productID string) ([]*domain.SKU, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, code, name, price_cents, currency, status, metadata, created_at, updated_at
		FROM skus WHERE product_id = ? ORDER BY created_at`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.SKU
	for rows.Next() {
		var (
			sku  domain.SKU
			meta []byte
		)
		if err := rows.Scan(&sku.ID, &sku.ProductID, &sku.Code, &sku.Name, &sku.PriceCents, &sku.Currency, &sku.Status, &meta, &sku.CreatedAt, &sku.UpdatedAt); err != nil {
			return nil, err
		}
		sku.Metadata = meta
		out = append(out, &sku)
	}
	return out, rows.Err()
}

func (s *Store) CreateSKU(ctx context.Context, sku *domain.SKU) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO skus (id, product_id, code, name, price_cents, currency, status, metadata, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sku.ID, sku.ProductID, sku.Code, sku.Name, sku.PriceCents, sku.Currency, sku.Status, nullBytes(sku.Metadata), sku.CreatedAt, sku.UpdatedAt)
	return err
}

func (s *Store) UpdateSKU(ctx context.Context, sku *domain.SKU) error {
	_, err := s.db.ExecContext(ctx, `UPDATE skus SET name = ?, price_cents = ?, status = ? WHERE id = ?`,
		sku.Name, sku.PriceCents, sku.Status, sku.ID)
	return err
}

func (s *Store) ListKeyTemplates(ctx context.Context, productID string) ([]*domain.KeyTemplate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, name, quota_kind, validity_days, max_uses,
		daily_export_cap, daily_page_cap, max_pages_per_job, status, created_at, updated_at
		FROM key_templates WHERE product_id = ? ORDER BY created_at`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.KeyTemplate
	for rows.Next() {
		tpl, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, tpl)
	}
	return out, rows.Err()
}

func scanTemplate(row rowScanner) (*domain.KeyTemplate, error) {
	var (
		tpl          domain.KeyTemplate
		kind         string
		validityDays sql.NullInt64
		maxUses      sql.NullInt64
	)
	if err := row.Scan(&tpl.ID, &tpl.ProductID, &tpl.Name, &kind, &validityDays, &maxUses,
		&tpl.DailyExportCap, &tpl.DailyPageCap, &tpl.MaxPagesPerJob, &tpl.Status, &tpl.CreatedAt, &tpl.UpdatedAt); err != nil {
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

func (s *Store) CreateKeyTemplate(ctx context.Context, tpl *domain.KeyTemplate) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO key_templates
		(id, product_id, name, quota_kind, validity_days, max_uses, daily_export_cap, daily_page_cap, max_pages_per_job, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tpl.ID, tpl.ProductID, tpl.Name, string(tpl.QuotaKind), nullInt(tpl.ValidityDays), nullInt64(tpl.MaxUses),
		tpl.DailyExportCap, tpl.DailyPageCap, tpl.MaxPagesPerJob, tpl.Status, tpl.CreatedAt, tpl.UpdatedAt)
	return err
}

func (s *Store) UpdateKeyTemplate(ctx context.Context, tpl *domain.KeyTemplate) error {
	_, err := s.db.ExecContext(ctx, `UPDATE key_templates SET name = ?, quota_kind = ?, validity_days = ?, max_uses = ?,
		daily_export_cap = ?, daily_page_cap = ?, max_pages_per_job = ?, status = ? WHERE id = ?`,
		tpl.Name, string(tpl.QuotaKind), nullInt(tpl.ValidityDays), nullInt64(tpl.MaxUses),
		tpl.DailyExportCap, tpl.DailyPageCap, tpl.MaxPagesPerJob, tpl.Status, tpl.ID)
	return err
}

func (s *Store) ListKeyBatches(ctx context.Context, productID string, limit, offset int) ([]*domain.KeyBatch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, sku_id, template_id, quantity, note, status, created_by, created_at
		FROM key_batches WHERE product_id = ? ORDER BY created_at DESC LIMIT ? OFFSET ?`, productID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.KeyBatch
	for rows.Next() {
		var (
			b      domain.KeyBatch
			status string
		)
		if err := rows.Scan(&b.ID, &b.ProductID, &b.SKUID, &b.TemplateID, &b.Quantity, &b.Note, &status, &b.CreatedBy, &b.CreatedAt); err != nil {
			return nil, err
		}
		b.Status = domain.BatchStatus(status)
		out = append(out, &b)
	}
	return out, rows.Err()
}

type KeyFilter struct {
	ProductID  string
	Status     string
	BatchID    string
	SKUID      string
	TemplateID string
	Prefix     string
	Last4      string
	Sold       *bool
	Limit      int
	Offset     int
}

func (s *Store) ListKeys(ctx context.Context, f KeyFilter) ([]*domain.LicenseKey, int, error) {
	where := []string{"k.product_id = ?"}
	args := []any{f.ProductID}
	if f.Status != "" {
		where = append(where, "k.status = ?")
		args = append(args, f.Status)
	}
	if f.BatchID != "" {
		where = append(where, "k.batch_id = ?")
		args = append(args, f.BatchID)
	}
	if f.SKUID != "" {
		where = append(where, "k.sku_id = ?")
		args = append(args, f.SKUID)
	}
	if f.TemplateID != "" {
		where = append(where, "EXISTS (SELECT 1 FROM key_batches b WHERE b.id = k.batch_id AND b.template_id = ?)")
		args = append(args, f.TemplateID)
	}
	if f.Prefix != "" {
		where = append(where, "k.key_prefix LIKE ?")
		args = append(args, f.Prefix+"%")
	}
	if f.Last4 != "" {
		where = append(where, "k.key_last4 = ?")
		args = append(args, f.Last4)
	}
	if f.Sold != nil {
		if *f.Sold {
			where = append(where, "k.sold_at IS NOT NULL")
		} else {
			where = append(where, "k.sold_at IS NULL")
		}
	}
	cond := strings.Join(where, " AND ")

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM license_keys k WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	query := `SELECT ` + keyColumns + ` FROM license_keys k WHERE ` + cond +
		` ORDER BY k.created_at DESC, k.id DESC LIMIT ? OFFSET ?`
	rows, err := s.db.QueryContext(ctx, query, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*domain.LicenseKey
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, k)
	}
	return out, total, rows.Err()
}

func (s *Store) GetKeyByID(ctx context.Context, id string) (*domain.LicenseKey, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+keyColumns+` FROM license_keys WHERE id = ?`, id)
	return scanKey(row)
}

func (s *Store) RevokeKey(ctx context.Context, id, adminID, reason string, at time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE license_keys SET status = ?, revoked_at = ?, revoked_by = ?, revoke_reason = ? WHERE id = ?`,
		string(domain.KeyStatusRevoked), at, adminID, reason, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ExtendKey(ctx context.Context, id string, expiresAt *time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE license_keys SET expires_at = ?, status = CASE WHEN status = 'revoked' THEN status ELSE 'active' END WHERE id = ?`,
		nullTime(expiresAt), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) AddKeyUses(ctx context.Context, id string, delta int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE license_keys SET remaining_uses = COALESCE(remaining_uses, 0) + ?,
		status = CASE WHEN status = 'revoked' THEN status ELSE 'active' END WHERE id = ?`, delta, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func nullInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func (s *Store) ListServiceClients(ctx context.Context, productID string) ([]*domain.ServiceClient, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, name, client_id, status, last_used_at, created_at
		FROM service_clients WHERE product_id = ? ORDER BY created_at`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.ServiceClient
	for rows.Next() {
		var (
			c    domain.ServiceClient
			last sql.NullTime
		)
		if err := rows.Scan(&c.ID, &c.ProductID, &c.Name, &c.ClientID, &c.Status, &last, &c.CreatedAt); err != nil {
			return nil, err
		}
		if last.Valid {
			v := last.Time
			c.LastUsedAt = &v
		}
		out = append(out, &c)
	}
	return out, rows.Err()
}

func (s *Store) CreateServiceClient(ctx context.Context, c *domain.ServiceClient) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO service_clients (id, product_id, name, client_id, secret_hash, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, c.ID, c.ProductID, c.Name, c.ClientID, c.SecretHash, c.Status, c.CreatedAt)
	return err
}

func (s *Store) GetServiceClientByID(ctx context.Context, id string) (*domain.ServiceClient, error) {
	var (
		c    domain.ServiceClient
		last sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, product_id, name, client_id, secret_hash, status, last_used_at, created_at
		FROM service_clients WHERE id = ?`, id).
		Scan(&c.ID, &c.ProductID, &c.Name, &c.ClientID, &c.SecretHash, &c.Status, &last, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	if last.Valid {
		v := last.Time
		c.LastUsedAt = &v
	}
	return &c, nil
}

func (s *Store) SetServiceClientSecret(ctx context.Context, id string, hash []byte) error {
	_, err := s.db.ExecContext(ctx, `UPDATE service_clients SET secret_hash = ? WHERE id = ?`, hash, id)
	return err
}

func (s *Store) SetServiceClientStatus(ctx context.Context, id, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE service_clients SET status = ? WHERE id = ?`, status, id)
	return err
}

func (s *Store) GetSKUByCode(ctx context.Context, productID, code string) (*domain.SKU, error) {
	var (
		sku  domain.SKU
		meta []byte
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, product_id, code, name, price_cents, currency, status, metadata, created_at, updated_at
		FROM skus WHERE product_id = ? AND code = ?`, productID, code).
		Scan(&sku.ID, &sku.ProductID, &sku.Code, &sku.Name, &sku.PriceCents, &sku.Currency, &sku.Status, &meta, &sku.CreatedAt, &sku.UpdatedAt)
	if err != nil {
		return nil, err
	}
	sku.Metadata = meta
	return &sku, nil
}

const orderColumns = `id, product_id, order_no, sku_id, amount_cents, paid_at, status, key_id, buyer_note, import_id, created_at, updated_at`

func scanOrder(row rowScanner) (*domain.Order, error) {
	var (
		o        domain.Order
		skuID    sql.NullString
		paidAt   sql.NullTime
		keyID    sql.NullString
		importID sql.NullString
		status   string
	)
	if err := row.Scan(&o.ID, &o.ProductID, &o.OrderNo, &skuID, &o.AmountCents, &paidAt, &status,
		&keyID, &o.BuyerNote, &importID, &o.CreatedAt, &o.UpdatedAt); err != nil {
		return nil, err
	}
	o.Status = domain.OrderStatus(status)
	if skuID.Valid {
		v := skuID.String
		o.SKUID = &v
	}
	if paidAt.Valid {
		v := paidAt.Time
		o.PaidAt = &v
	}
	if keyID.Valid {
		v := keyID.String
		o.KeyID = &v
	}
	if importID.Valid {
		v := importID.String
		o.ImportID = &v
	}
	return &o, nil
}

func (s *Store) GetOrderByID(ctx context.Context, id string) (*domain.Order, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+orderColumns+` FROM orders WHERE id = ?`, id)
	return scanOrder(row)
}

func (s *Store) GetOrderByNo(ctx context.Context, productID, orderNo string) (*domain.Order, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+orderColumns+` FROM orders WHERE product_id = ? AND order_no = ?`, productID, orderNo)
	return scanOrder(row)
}

func (s *Store) UpsertOrder(ctx context.Context, o *domain.Order) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT IGNORE INTO orders
		(id, product_id, order_no, sku_id, amount_cents, paid_at, status, key_id, buyer_note, import_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.ID, o.ProductID, o.OrderNo, nullString(o.SKUID), o.AmountCents, nullTime(o.PaidAt), string(o.Status),
		nullString(o.KeyID), o.BuyerNote, nullString(o.ImportID), o.CreatedAt, o.UpdatedAt)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (s *Store) ListOrders(ctx context.Context, productID, status string, limit, offset int) ([]*domain.Order, error) {
	query := `SELECT ` + orderColumns + ` FROM orders WHERE product_id = ?`
	args := []any{productID}
	if status != "" {
		query += ` AND status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.Order
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) BindOrderKey(ctx context.Context, orderID, keyID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE orders SET key_id = ? WHERE id = ?`, keyID, orderID)
	return err
}

func (s *Store) MarkOrderStatus(ctx context.Context, orderID string, status domain.OrderStatus) error {
	_, err := s.db.ExecContext(ctx, `UPDATE orders SET status = ? WHERE id = ?`, string(status), orderID)
	return err
}

func (s *Store) ListAdmins(ctx context.Context) ([]*domain.AdminUser, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+adminColumns+` FROM admin_users ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.AdminUser
	for rows.Next() {
		a, err := scanAdmin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) SetAdminStatus(ctx context.Context, id, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE admin_users SET status = ? WHERE id = ?`, status, id)
	return err
}

func (s *Store) SetAdminPassword(ctx context.Context, id, hash string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE admin_users SET password_hash = ?, failed_attempts = 0, locked_until = NULL WHERE id = ?`, hash, id)
	return err
}

func (s *Store) CountActiveSuperAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_users WHERE role = ? AND status = 'active'`, string(domain.RoleSuperAdmin)).Scan(&n)
	return n, err
}

func (s *Store) LoadSettings(ctx context.Context, scope, productID string) (map[string][]byte, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT setting_key, setting_value FROM system_settings WHERE scope = ? AND product_id = ?`, scope, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var key string
		var value []byte
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, rows.Err()
}

func (s *Store) SaveSetting(ctx context.Context, scope, productID, key string, value []byte, adminID string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO system_settings (scope, product_id, setting_key, setting_value, updated_by)
		VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE setting_value = ?, updated_by = ?`, scope, productID, key, value, adminID, value, adminID)
	return err
}

func (s *Store) ListRedemptions(ctx context.Context, productID string, limit, offset int) ([]*domain.Redemption, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, key_id, reservation_id, job_id, ip, user_agent, pages, status, error_code, created_at, updated_at
		FROM redemptions WHERE product_id = ? ORDER BY created_at DESC LIMIT ? OFFSET ?`, productID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.Redemption
	for rows.Next() {
		var (
			r         domain.Redemption
			status    string
			errorCode sql.NullString
		)
		if err := rows.Scan(&r.ID, &r.ProductID, &r.KeyID, &r.ReservationID, &r.JobID, &r.IP, &r.UserAgent, &r.Pages, &status, &errorCode, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Status = domain.RedemptionStatus(status)
		if errorCode.Valid {
			v := errorCode.String
			r.ErrorCode = &v
		}
		out = append(out, &r)
	}
	return out, rows.Err()
}

func (s *Store) ListAudit(ctx context.Context, productID, targetID string, limit, offset int) ([]*domain.AuditLog, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, actor_type, actor_id, action, target_type, target_id, before_json, after_json, ip, created_at
		FROM audit_logs
		WHERE (product_id = ? OR ? = '') AND (target_id = ? OR ? = '')
		ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		productID, productID, targetID, targetID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.AuditLog
	for rows.Next() {
		var a domain.AuditLog
		var before, after []byte
		if err := rows.Scan(&a.ID, &a.ProductID, &a.ActorType, &a.ActorID, &a.Action, &a.TargetType, &a.TargetID, &before, &after, &a.IP, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.BeforeJSON = before
		a.AfterJSON = after
		out = append(out, &a)
	}
	return out, rows.Err()
}

func (s *Store) CountKeysByStatus(ctx context.Context, productID string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM license_keys WHERE product_id = ? GROUP BY status`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

func (s *Store) CountKeysByBatch(ctx context.Context, batchID string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM license_keys WHERE batch_id = ? GROUP BY status`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

func (s *Store) CountTodayRedemptions(ctx context.Context, productID string, day time.Time) (success, failed int, err error) {
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	end := start.AddDate(0, 0, 1)
	err = s.db.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(status = 'success'), 0), COALESCE(SUM(status = 'failed'), 0)
		FROM redemptions WHERE product_id = ? AND created_at >= ? AND created_at < ?`, productID, start, end).Scan(&success, &failed)
	if err != nil {
		return 0, 0, fmt.Errorf("count redemptions: %w", err)
	}
	return success, failed, nil
}
