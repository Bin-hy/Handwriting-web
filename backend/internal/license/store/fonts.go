package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"handwriting/web/backend/internal/license/domain"
)

const fontColumns = `id, name, family, tags, license_name, license_url, license_spdx,
source, status, file_key, file_name, file_sha256, file_size, preview_key, preview_sha256,
sort_order, published_at, created_at, updated_at`

type FontFilter struct {
	Query  string
	Status domain.FontStatus
}

func scanFont(row rowScanner) (*domain.FontAsset, error) {
	var (
		f         domain.FontAsset
		tags      []byte
		source    string
		status    string
		fileKey   sql.NullString
		fileName  sql.NullString
		fileSHA   sql.NullString
		preview   sql.NullString
		previewSH sql.NullString
		published sql.NullTime
	)
	if err := row.Scan(
		&f.ID, &f.Name, &f.Family, &tags, &f.LicenseName, &f.LicenseURL, &f.LicenseSPDX,
		&source, &status, &fileKey, &fileName, &fileSHA, &f.FileSize, &preview, &previewSH,
		&f.SortOrder, &published, &f.CreatedAt, &f.UpdatedAt,
	); err != nil {
		return nil, err
	}
	f.Source = domain.FontSource(source)
	f.Status = domain.FontStatus(status)
	if len(tags) > 0 {
		if err := json.Unmarshal(tags, &f.Tags); err != nil {
			return nil, fmt.Errorf("decode font tags %s: %w", f.ID, err)
		}
	}
	f.FileKey = fileKey.String
	f.FileName = fileName.String
	f.FileSHA256 = fileSHA.String
	f.PreviewKey = preview.String
	f.PreviewSHA256 = previewSH.String
	if published.Valid {
		v := published.Time
		f.PublishedAt = &v
	}
	return &f, nil
}

func (s *Store) ListFonts(ctx context.Context, filter FontFilter) ([]*domain.FontAsset, error) {
	var where []string
	var args []any
	if q := strings.TrimSpace(filter.Query); q != "" {
		like := "%" + q + "%"
		where = append(where, "(id LIKE ? OR name LIKE ? OR tags LIKE ?)")
		args = append(args, like, like, like)
	}
	if filter.Status != "" {
		where = append(where, "status = ?")
		args = append(args, string(filter.Status))
	}
	query := `SELECT ` + fontColumns + ` FROM font_assets`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY sort_order, created_at, id"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.FontAsset
	for rows.Next() {
		f, err := scanFont(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) GetFont(ctx context.Context, id string) (*domain.FontAsset, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+fontColumns+` FROM font_assets WHERE id = ?`, id)
	return scanFont(row)
}

func (s *Store) CreateFont(ctx context.Context, f *domain.FontAsset) error {
	tags, err := json.Marshal(f.Tags)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO font_assets
		(id, name, family, tags, license_name, license_url, license_spdx, source, status,
		 file_key, file_name, file_sha256, file_size, preview_key, preview_sha256,
		 sort_order, published_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.Name, f.Family, tags, f.LicenseName, f.LicenseURL, f.LicenseSPDX,
		string(f.Source), string(f.Status), nullText(f.FileKey), nullText(f.FileName),
		nullText(f.FileSHA256), f.FileSize, nullText(f.PreviewKey), nullText(f.PreviewSHA256),
		f.SortOrder, nullTime(f.PublishedAt), f.CreatedAt, f.UpdatedAt)
	return err
}

func (s *Store) UpdateFontMeta(ctx context.Context, f *domain.FontAsset) error {
	tags, err := json.Marshal(f.Tags)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE font_assets
		SET name = ?, family = ?, tags = ?, license_name = ?, license_url = ?, license_spdx = ?
		WHERE id = ?`,
		f.Name, f.Family, tags, f.LicenseName, f.LicenseURL, f.LicenseSPDX, f.ID)
	return err
}

func (s *Store) SetFontFile(ctx context.Context, id, key, name, sha256 string, size int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE font_assets
		SET file_key = ?, file_name = ?, file_sha256 = ?, file_size = ? WHERE id = ?`,
		key, name, sha256, size, id)
	return err
}

func (s *Store) SetFontPreview(ctx context.Context, id, key, sha256 string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE font_assets SET preview_key = ?, preview_sha256 = ? WHERE id = ?`,
		key, sha256, id)
	return err
}

func (s *Store) PublishFont(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE font_assets
		SET status = ?, published_at = ?, sort_order = (SELECT next_order FROM (
			SELECT COALESCE(MAX(sort_order), 0) + 10 AS next_order FROM font_assets
		) AS t)
		WHERE id = ? AND status <> ?`,
		string(domain.FontStatusPublished), at, id, string(domain.FontStatusPublished))
	return err
}

func (s *Store) UnpublishFont(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE font_assets SET status = ? WHERE id = ? AND status = ?`,
		string(domain.FontStatusOffline), id, string(domain.FontStatusPublished))
	return err
}

func (s *Store) DeleteFont(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM font_assets WHERE id = ? AND status = ? AND source = ?`,
		id, string(domain.FontStatusDraft), string(domain.FontSourceManaged))
	return err
}

func (s *Store) ListPublishedFonts(ctx context.Context) ([]*domain.FontAsset, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+fontColumns+` FROM font_assets
		WHERE status = ? ORDER BY sort_order, created_at, id`, string(domain.FontStatusPublished))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.FontAsset
	for rows.Next() {
		f, err := scanFont(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) MaxFontSortOrder(ctx context.Context) (int, error) {
	var max sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(sort_order) FROM font_assets`).Scan(&max); err != nil {
		return 0, err
	}
	if !max.Valid {
		return 0, nil
	}
	return int(max.Int64), nil
}

func nullText(v string) any {
	if v == "" {
		return nil
	}
	return v
}
