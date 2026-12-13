package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/license/fontcat"
	"handwriting/web/backend/internal/license/store"
)

const (
	MaxFontBytes    = 50 << 20
	MaxPreviewBytes = 1 << 20
	uploadLockTTL   = 20 * time.Minute
)

var (
	ErrFontNotFound        = errors.New("font not found")
	ErrFontInvalid         = errors.New("invalid font metadata")
	ErrFontBuiltin         = errors.New("builtin font is read-only")
	ErrFontNotPublishable  = errors.New("font is not publishable")
	ErrFontNotDeletable    = errors.New("font is not deletable")
	ErrFontUploadBusy      = errors.New("another upload is in progress")
	ErrFontUploadKey       = errors.New("invalid upload key")
	ErrFontPublishedLocked = errors.New("published font file is immutable")
)

type FontReferencedError struct {
	Presets []string
}

func (e *FontReferencedError) Error() string {
	if len(e.Presets) == 0 {
		return "font is referenced by presets"
	}
	return "font is referenced by presets: " + strings.Join(e.Presets, ", ")
}

type FontRepository interface {
	ListFonts(ctx context.Context, filter store.FontFilter) ([]*domain.FontAsset, error)
	GetFont(ctx context.Context, id string) (*domain.FontAsset, error)
	CreateFont(ctx context.Context, f *domain.FontAsset) error
	UpdateFontMeta(ctx context.Context, f *domain.FontAsset) error
	SetFontFile(ctx context.Context, id, key, name, sha256 string, size int64) error
	SetFontPreview(ctx context.Context, id, key, sha256 string) error
	PublishFont(ctx context.Context, id string, at time.Time) error
	UnpublishFont(ctx context.Context, id string) error
	DeleteFont(ctx context.Context, id string) error
	ListPublishedFonts(ctx context.Context) ([]*domain.FontAsset, error)
}

type UploadLocker interface {
	Acquire(ctx context.Context, key string, ttl time.Duration) (bool, error)
	Release(ctx context.Context, key string) error
}

type RedisUploadLocker struct {
	rdb *goredis.Client
}

func NewRedisUploadLocker(rdb *goredis.Client) *RedisUploadLocker {
	return &RedisUploadLocker{rdb: rdb}
}

func (l *RedisUploadLocker) Acquire(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return l.rdb.SetNX(ctx, key, "1", ttl).Result()
}

func (l *RedisUploadLocker) Release(ctx context.Context, key string) error {
	return l.rdb.Del(ctx, key).Err()
}

type FontMetaInput struct {
	Name        string
	Family      string
	Tags        []string
	LicenseName string
	LicenseURL  string
	LicenseSPDX string
}

type UploadTicket struct {
	Key       string
	URL       string
	ExpiresAt time.Time
}

type FontService struct {
	repo    FontRepository
	objects fontcat.FontStore
	locker  UploadLocker
	now     func() time.Time
	newID   func() string
}

func NewFontService(repo FontRepository, objects fontcat.FontStore, locker UploadLocker) *FontService {
	return &FontService{
		repo:    repo,
		objects: objects,
		locker:  locker,
		now:     func() time.Time { return time.Now().UTC() },
		newID:   newFontID,
	}
}

func (s *FontService) List(ctx context.Context, filter store.FontFilter) ([]*domain.FontAsset, error) {
	return s.repo.ListFonts(ctx, filter)
}

func (s *FontService) Get(ctx context.Context, id string) (*domain.FontAsset, error) {
	f, err := s.repo.GetFont(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrFontNotFound
	}
	return f, err
}

func (s *FontService) CreateDraft(ctx context.Context, in FontMetaInput) (*domain.FontAsset, error) {
	meta, err := normalizeMeta(in)
	if err != nil {
		return nil, err
	}
	now := s.now()
	f := &domain.FontAsset{
		ID:          s.newID(),
		Name:        meta.Name,
		Family:      meta.Family,
		Tags:        meta.Tags,
		LicenseName: meta.LicenseName,
		LicenseURL:  meta.LicenseURL,
		LicenseSPDX: meta.LicenseSPDX,
		Source:      domain.FontSourceManaged,
		Status:      domain.FontStatusDraft,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateFont(ctx, f); err != nil {
		return nil, fmt.Errorf("create font: %w", err)
	}
	return f, nil
}

func (s *FontService) UpdateMeta(ctx context.Context, id string, in FontMetaInput) (*domain.FontAsset, error) {
	f, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	meta, err := normalizeMeta(in)
	if err != nil {
		return nil, err
	}
	f.Name = meta.Name
	f.Family = meta.Family
	f.Tags = meta.Tags
	f.LicenseName = meta.LicenseName
	f.LicenseURL = meta.LicenseURL
	f.LicenseSPDX = meta.LicenseSPDX
	f.UpdatedAt = s.now()
	if err := s.repo.UpdateFontMeta(ctx, f); err != nil {
		return nil, fmt.Errorf("update font: %w", err)
	}
	return f, nil
}

func (s *FontService) RequestUpload(ctx context.Context, id, kind, filename string, size int64, sha256Hex string) (*UploadTicket, error) {
	f, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if f.IsBuiltin() {
		return nil, ErrFontBuiltin
	}
	if f.Status == domain.FontStatusPublished {
		return nil, ErrFontPublishedLocked
	}
	if err := validateSHA256(sha256Hex); err != nil {
		return nil, err
	}

	kind = strings.ToLower(strings.TrimSpace(kind))
	var contentType, key string
	switch kind {
	case "font":
		if size <= 0 || size > MaxFontBytes {
			return nil, fmt.Errorf("%w: font size must be within 1..%d bytes", ErrFontInvalid, MaxFontBytes)
		}
		ext, ct, err := fontFileType(filename)
		if err != nil {
			return nil, err
		}
		contentType = ct
		key = uploadKey(id, sha256Hex, sanitizeFileName(filename, ext))
	case "preview":
		if size <= 0 || size > MaxPreviewBytes {
			return nil, fmt.Errorf("%w: preview size must be within 1..%d bytes", ErrFontInvalid, MaxPreviewBytes)
		}
		if strings.ToLower(path.Ext(filename)) != ".png" {
			return nil, fmt.Errorf("%w: preview must be .png", ErrFontInvalid)
		}
		contentType = "image/png"
		key = uploadKey(id, sha256Hex, "preview.png")
	default:
		return nil, fmt.Errorf("%w: kind must be font or preview", ErrFontInvalid)
	}

	lockKey := "font:upload:" + id
	ok, err := s.locker.Acquire(ctx, lockKey, uploadLockTTL)
	if err != nil {
		return nil, fmt.Errorf("acquire upload lock: %w", err)
	}
	if !ok {
		return nil, ErrFontUploadBusy
	}
	url, expires, err := s.objects.PresignPut(ctx, key, contentType)
	if err != nil {
		_ = s.locker.Release(ctx, lockKey)
		return nil, err
	}
	return &UploadTicket{Key: key, URL: url, ExpiresAt: expires}, nil
}

func (s *FontService) CompleteUpload(ctx context.Context, id, kind, key, sha256Hex string, size int64) (*domain.FontAsset, error) {
	f, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if f.IsBuiltin() {
		return nil, ErrFontBuiltin
	}
	if f.Status == domain.FontStatusPublished {
		return nil, ErrFontPublishedLocked
	}
	defer func() { _ = s.locker.Release(ctx, "font:upload:"+id) }()

	kind = strings.ToLower(strings.TrimSpace(kind))
	if err := validateSHA256(sha256Hex); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(key, "pending/"+id+"/") || strings.Contains(key, "..") || path.Clean(key) != key {
		return nil, ErrFontUploadKey
	}
	switch kind {
	case "font":
		if size <= 0 || size > MaxFontBytes {
			return nil, fmt.Errorf("%w: font size must be within 1..%d bytes", ErrFontInvalid, MaxFontBytes)
		}
		name := path.Base(key)
		if _, _, err := fontFileType(name); err != nil {
			return nil, err
		}
		if err := s.objects.HashAndVerify(ctx, key, size, sha256Hex); err != nil {
			return nil, err
		}
		if err := s.repo.SetFontFile(ctx, id, key, name, strings.ToLower(sha256Hex), size); err != nil {
			return nil, fmt.Errorf("save font file: %w", err)
		}
	case "preview":
		if size <= 0 || size > MaxPreviewBytes {
			return nil, fmt.Errorf("%w: preview size must be within 1..%d bytes", ErrFontInvalid, MaxPreviewBytes)
		}
		if path.Base(key) != "preview.png" {
			return nil, ErrFontUploadKey
		}
		if err := s.objects.HashAndVerify(ctx, key, size, sha256Hex); err != nil {
			return nil, err
		}
		if err := s.repo.SetFontPreview(ctx, id, key, strings.ToLower(sha256Hex)); err != nil {
			return nil, fmt.Errorf("save preview: %w", err)
		}
	default:
		return nil, fmt.Errorf("%w: kind must be font or preview", ErrFontInvalid)
	}
	return s.Get(ctx, id)
}

func (s *FontService) Publish(ctx context.Context, id string) (*domain.FontAsset, error) {
	f, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if f.Status == domain.FontStatusPublished {
		return f, nil
	}
	if err := validatePublishable(f); err != nil {
		return nil, err
	}
	if !f.IsBuiltin() {
		finalFile := "fonts/" + id + "/" + f.FileName
		finalPreview := "fonts/" + id + "/preview.png"
		if f.FileKey != finalFile {
			if err := s.objects.Copy(ctx, f.FileKey, finalFile); err != nil {
				return nil, err
			}
		}
		if f.PreviewKey != finalPreview {
			if err := s.objects.Copy(ctx, f.PreviewKey, finalPreview); err != nil {
				return nil, err
			}
		}
		if err := s.repo.SetFontFile(ctx, id, finalFile, f.FileName, f.FileSHA256, f.FileSize); err != nil {
			return nil, fmt.Errorf("save final file: %w", err)
		}
		if err := s.repo.SetFontPreview(ctx, id, finalPreview, f.PreviewSHA256); err != nil {
			return nil, fmt.Errorf("save final preview: %w", err)
		}
	}
	if err := s.repo.PublishFont(ctx, id, s.now()); err != nil {
		return nil, fmt.Errorf("publish font: %w", err)
	}
	return s.Get(ctx, id)
}

func (s *FontService) Unpublish(ctx context.Context, id string) (*domain.FontAsset, error) {
	f, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if f.Status == domain.FontStatusOffline {
		return f, nil
	}
	if !f.CanUnpublish() {
		return nil, fmt.Errorf("%w: only published fonts can be taken offline", ErrFontNotPublishable)
	}
	if refs := fontcat.ReferencedPresets(id); len(refs) > 0 {
		return nil, &FontReferencedError{Presets: refs}
	}
	if err := s.repo.UnpublishFont(ctx, id); err != nil {
		return nil, fmt.Errorf("unpublish font: %w", err)
	}
	return s.Get(ctx, id)
}

func (s *FontService) Delete(ctx context.Context, id string) error {
	f, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if !f.CanDelete() {
		return ErrFontNotDeletable
	}
	for _, key := range []string{f.FileKey, f.PreviewKey} {
		if key == "" {
			continue
		}
		if err := s.objects.Delete(ctx, key); err != nil {
			return err
		}
	}
	if err := s.repo.DeleteFont(ctx, id); err != nil {
		return fmt.Errorf("delete font: %w", err)
	}
	return nil
}

func normalizeMeta(in FontMetaInput) (FontMetaInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Family = strings.TrimSpace(in.Family)
	in.LicenseName = strings.TrimSpace(in.LicenseName)
	in.LicenseURL = strings.TrimSpace(in.LicenseURL)
	in.LicenseSPDX = strings.TrimSpace(in.LicenseSPDX)
	if in.Name == "" || len(in.Name) > 128 {
		return FontMetaInput{}, fmt.Errorf("%w: name is required (max 128)", ErrFontInvalid)
	}
	if in.Family == "" || len(in.Family) > 128 {
		return FontMetaInput{}, fmt.Errorf("%w: family is required (max 128)", ErrFontInvalid)
	}
	if in.LicenseName == "" || len(in.LicenseName) > 255 {
		return FontMetaInput{}, fmt.Errorf("%w: license name is required (max 255)", ErrFontInvalid)
	}
	if len(in.LicenseURL) > 512 || len(in.LicenseSPDX) > 64 {
		return FontMetaInput{}, fmt.Errorf("%w: license url or spdx is too long", ErrFontInvalid)
	}
	seen := make(map[string]struct{}, len(in.Tags))
	tags := make([]string, 0, len(in.Tags))
	for _, tag := range in.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if len(tag) > 32 {
			return FontMetaInput{}, fmt.Errorf("%w: tag %q is too long", ErrFontInvalid, tag)
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		tags = append(tags, tag)
	}
	if len(tags) == 0 {
		return FontMetaInput{}, fmt.Errorf("%w: at least one tag is required", ErrFontInvalid)
	}
	in.Tags = tags
	return in, nil
}

func validatePublishable(f *domain.FontAsset) error {
	if strings.TrimSpace(f.Name) == "" || strings.TrimSpace(f.Family) == "" ||
		strings.TrimSpace(f.LicenseName) == "" || len(f.Tags) == 0 {
		return fmt.Errorf("%w: metadata is incomplete", ErrFontNotPublishable)
	}
	if f.FileName == "" || f.FileSHA256 == "" || f.FileSize <= 0 {
		return fmt.Errorf("%w: font file is missing", ErrFontNotPublishable)
	}
	if !f.IsBuiltin() {
		if f.FileKey == "" {
			return fmt.Errorf("%w: font file is missing", ErrFontNotPublishable)
		}
		if !f.PreviewReady() {
			return fmt.Errorf("%w: preview is missing", ErrFontNotPublishable)
		}
	}
	return nil
}

func validateSHA256(v string) error {
	v = strings.TrimSpace(v)
	if len(v) != 64 {
		return fmt.Errorf("%w: sha256 must be 64 hex characters", ErrFontInvalid)
	}
	if _, err := hex.DecodeString(v); err != nil {
		return fmt.Errorf("%w: sha256 must be hex", ErrFontInvalid)
	}
	return nil
}

func fontFileType(name string) (ext, contentType string, err error) {
	ext = strings.ToLower(path.Ext(name))
	switch ext {
	case ".ttf":
		return ext, "font/ttf", nil
	case ".otf":
		return ext, "font/otf", nil
	default:
		return "", "", fmt.Errorf("%w: only .ttf and .otf are supported", ErrFontInvalid)
	}
}

func uploadKey(id, sha256Hex, filename string) string {
	return "pending/" + id + "/" + strings.ToLower(sha256Hex[:8]) + "/" + filename
}

func sanitizeFileName(name, ext string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSuffix(name, path.Ext(name))
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
		if b.Len() >= 80 {
			break
		}
	}
	base := strings.Trim(b.String(), "-_")
	if base == "" {
		base = "font"
	}
	return base + ext
}

func newFontID() string {
	const alphabet = "abcdefghijkmnpqrstuvwxyz23456789"
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	for i, b := range buf {
		buf[i] = alphabet[int(b)%len(alphabet)]
	}
	return "font-" + string(buf)
}
