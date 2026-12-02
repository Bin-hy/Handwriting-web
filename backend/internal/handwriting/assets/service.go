package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
	"handwriting/web/backend/internal/platform/id"
)

const MaxUploadBytes = 30 << 20

type ObjectStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
	Delete(ctx context.Context, key string) error
}

type AssetStore interface {
	FindAssetByHash(ctx context.Context, productID string, sha []byte) (*domain.Asset, error)
	CreateAsset(ctx context.Context, a *domain.Asset) error
}

type Service struct {
	store     AssetStore
	objects   ObjectStore
	productID string
	ttl       time.Duration
	now       func() time.Time
}

func New(st AssetStore, objects ObjectStore, productID string, ttl time.Duration) *Service {
	return &Service{store: st, objects: objects, productID: productID, ttl: ttl, now: func() time.Time { return time.Now().UTC() }}
}

func (s *Service) Upload(ctx context.Context, kind, filename string, r io.Reader) (*domain.Asset, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "font" && kind != "background" {
		return nil, fmt.Errorf("kind must be font or background")
	}
	filename = sanitizeFilename(filename)
	ext := strings.ToLower(path.Ext(filename))
	if !allowedExt(kind, ext) {
		return nil, fmt.Errorf("unsupported file extension %q", ext)
	}

	data, err := io.ReadAll(io.LimitReader(r, MaxUploadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read upload: %w", err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("empty file")
	}
	if len(data) > MaxUploadBytes {
		return nil, fmt.Errorf("file exceeds %d bytes", MaxUploadBytes)
	}
	mimeType := http.DetectContentType(data)
	if kind == "background" && !strings.HasPrefix(mimeType, "image/") {
		return nil, fmt.Errorf("background must be an image")
	}

	sum := sha256.Sum256(data)
	if existing, err := s.store.FindAssetByHash(ctx, s.productID, sum[:]); err == nil && existing.ExpiresAt.After(s.now()) {
		return existing, nil
	}

	assetID := id.New()
	objectKey := fmt.Sprintf("assets/%s/%s/%s", s.productID, assetID, filename)
	if err := s.objects.Put(ctx, objectKey, bytes.NewReader(data), int64(len(data)), mimeType); err != nil {
		return nil, fmt.Errorf("store asset: %w", err)
	}
	now := s.now()
	asset := &domain.Asset{
		ID: assetID, ProductID: s.productID, Kind: kind, ObjectKey: objectKey,
		SHA256: sum[:], SizeBytes: int64(len(data)), Mime: mimeType,
		CreatedAt: now, ExpiresAt: now.Add(s.ttl),
	}
	if err := s.store.CreateAsset(ctx, asset); err != nil {
		_ = s.objects.Delete(ctx, objectKey)
		return nil, fmt.Errorf("record asset: %w", err)
	}
	return asset, nil
}

func sanitizeFilename(name string) string {
	name = path.Base(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, " ", "_")
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" || out == "." {
		return "upload.bin"
	}
	return out
}

func allowedExt(kind, ext string) bool {
	if kind == "font" {
		return ext == ".ttf" || ext == ".otf"
	}
	return ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp"
}
