package fontcat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	platforms3 "handwriting/web/backend/internal/platform/s3"
)

var (
	ErrObjectNotFound       = errors.New("object not found")
	ErrObjectSize           = errors.New("object size mismatch")
	ErrObjectSHA256         = errors.New("object sha256 mismatch")
	ErrStorageNotConfigured = errors.New("storage is not configured")
)

type FontStore interface {
	PresignPut(ctx context.Context, key, contentType string) (string, time.Time, error)
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
	Head(ctx context.Context, key string) (int64, error)
	HashAndVerify(ctx context.Context, key string, size int64, sha256Hex string) error
	Copy(ctx context.Context, srcKey, dstKey string) error
	Delete(ctx context.Context, key string) error
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
}

type S3Store struct {
	client *platforms3.Client
	ttl    time.Duration
}

func NewS3Store(opts platforms3.Options, ttl time.Duration) (*S3Store, error) {
	if strings.TrimSpace(opts.Endpoint) == "" || strings.TrimSpace(opts.Bucket) == "" ||
		strings.TrimSpace(opts.AccessKey) == "" || strings.TrimSpace(opts.SecretKey) == "" {
		return nil, ErrStorageNotConfigured
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	client, err := platforms3.Open(opts)
	if err != nil {
		return nil, fmt.Errorf("open storage: %w", err)
	}
	return &S3Store{client: client, ttl: ttl}, nil
}

func (s *S3Store) PresignPut(ctx context.Context, key, contentType string) (string, time.Time, error) {
	u, err := s.client.PresignPutWithContentType(ctx, key, contentType, s.ttl)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("presign put %s: %w", key, err)
	}
	return u, time.Now().Add(s.ttl), nil
}

func (s *S3Store) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = s.ttl
	}
	u, err := s.client.PresignGet(ctx, key, ttl)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("presign get %s: %w", key, err)
	}
	return u, time.Now().Add(ttl), nil
}

func (s *S3Store) Head(ctx context.Context, key string) (int64, error) {
	size, err := s.client.Head(ctx, key)
	if err != nil {
		if errors.Is(err, platforms3.ErrObjectNotFound) {
			return 0, fmt.Errorf("%w: %s", ErrObjectNotFound, key)
		}
		return 0, fmt.Errorf("head %s: %w", key, err)
	}
	return size, nil
}

func (s *S3Store) HashAndVerify(ctx context.Context, key string, size int64, sha256Hex string) error {
	rc, err := s.client.Get(ctx, key)
	if err != nil {
		if errors.Is(err, platforms3.ErrObjectNotFound) {
			return fmt.Errorf("%w: %s", ErrObjectNotFound, key)
		}
		return fmt.Errorf("get %s: %w", key, err)
	}
	defer rc.Close()

	hasher := sha256.New()
	n, err := io.Copy(hasher, rc)
	if err != nil {
		return fmt.Errorf("read %s: %w", key, err)
	}
	if size > 0 && n != size {
		return fmt.Errorf("%w: want %d, got %d", ErrObjectSize, size, n)
	}
	got := hex.EncodeToString(hasher.Sum(nil))
	want := strings.ToLower(strings.TrimSpace(sha256Hex))
	if want != "" && got != want {
		return fmt.Errorf("%w: want %s, got %s", ErrObjectSHA256, want, got)
	}
	return nil
}

func (s *S3Store) Copy(ctx context.Context, srcKey, dstKey string) error {
	if err := s.client.Copy(ctx, srcKey, dstKey); err != nil {
		if errors.Is(err, platforms3.ErrObjectNotFound) {
			return fmt.Errorf("%w: %s", ErrObjectNotFound, srcKey)
		}
		return fmt.Errorf("copy %s to %s: %w", srcKey, dstKey, err)
	}
	return nil
}

func (s *S3Store) Delete(ctx context.Context, key string) error {
	if err := s.client.Delete(ctx, key); err != nil {
		if errors.Is(err, platforms3.ErrObjectNotFound) {
			return nil
		}
		return fmt.Errorf("delete %s: %w", key, err)
	}
	return nil
}

func (s *S3Store) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	if err := s.client.PutWithCacheControl(ctx, key, r, size, contentType, "public, max-age=31536000, immutable"); err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	return nil
}
