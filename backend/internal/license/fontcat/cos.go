package fontcat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tencentyun/cos-go-sdk-v5"
)

var (
	ErrObjectNotFound   = errors.New("object not found")
	ErrObjectSize       = errors.New("object size mismatch")
	ErrObjectSHA256     = errors.New("object sha256 mismatch")
	ErrCOSNotConfigured = errors.New("cos is not configured")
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

type COSStore struct {
	client    *cos.Client
	bucket    string
	secretID  string
	secretKey string
	ttl       time.Duration
}

func NewCOSStore(region, bucket, secretID, secretKey string, ttl time.Duration) (*COSStore, error) {
	if strings.TrimSpace(region) == "" || strings.TrimSpace(bucket) == "" ||
		strings.TrimSpace(secretID) == "" || strings.TrimSpace(secretKey) == "" {
		return nil, ErrCOSNotConfigured
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	bucketURL, err := url.Parse(fmt.Sprintf("https://%s.cos.%s.myqcloud.com", bucket, region))
	if err != nil {
		return nil, fmt.Errorf("parse cos bucket url: %w", err)
	}
	client := cos.NewClient(&cos.BaseURL{BucketURL: bucketURL}, &http.Client{
		Transport: &cos.AuthorizationTransport{SecretID: secretID, SecretKey: secretKey},
	})
	return &COSStore{
		client:    client,
		bucket:    bucket,
		secretID:  secretID,
		secretKey: secretKey,
		ttl:       ttl,
	}, nil
}

func (s *COSStore) PresignPut(ctx context.Context, key, contentType string) (string, time.Time, error) {
	headers := http.Header{}
	if contentType != "" {
		headers.Set("Content-Type", contentType)
	}
	opt := &cos.PresignedURLOptions{Header: &headers}
	u, err := s.client.Object.GetPresignedURL(ctx, http.MethodPut, key, s.secretID, s.secretKey, s.ttl, opt)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("presign put %s: %w", key, err)
	}
	return u.String(), time.Now().Add(s.ttl), nil
}

func (s *COSStore) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = s.ttl
	}
	u, err := s.client.Object.GetPresignedURL(ctx, http.MethodGet, key, s.secretID, s.secretKey, ttl, nil)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("presign get %s: %w", key, err)
	}
	return u.String(), time.Now().Add(ttl), nil
}

func (s *COSStore) Head(ctx context.Context, key string) (int64, error) {
	resp, err := s.client.Object.Head(ctx, key, nil)
	if err != nil {
		if cos.IsNotFoundError(err) || (resp != nil && resp.StatusCode == http.StatusNotFound) {
			return 0, fmt.Errorf("%w: %s", ErrObjectNotFound, key)
		}
		return 0, fmt.Errorf("head %s: %w", key, err)
	}
	size, err := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	if err != nil || size < 0 {
		return 0, fmt.Errorf("head %s: invalid content length %q", key, resp.Header.Get("Content-Length"))
	}
	return size, nil
}

func (s *COSStore) HashAndVerify(ctx context.Context, key string, size int64, sha256Hex string) error {
	resp, err := s.client.Object.Get(ctx, key, nil)
	if err != nil {
		if cos.IsNotFoundError(err) || (resp != nil && resp.StatusCode == http.StatusNotFound) {
			return fmt.Errorf("%w: %s", ErrObjectNotFound, key)
		}
		return fmt.Errorf("get %s: %w", key, err)
	}
	defer resp.Body.Close()

	hasher := sha256.New()
	n, err := io.Copy(hasher, resp.Body)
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

func (s *COSStore) Copy(ctx context.Context, srcKey, dstKey string) error {
	_, _, err := s.client.Object.Copy(ctx, dstKey, s.bucket+"/"+srcKey, nil)
	if err != nil {
		if cos.IsNotFoundError(err) {
			return fmt.Errorf("%w: %s", ErrObjectNotFound, srcKey)
		}
		return fmt.Errorf("copy %s to %s: %w", srcKey, dstKey, err)
	}
	return nil
}

func (s *COSStore) Delete(ctx context.Context, key string) error {
	_, err := s.client.Object.Delete(ctx, key)
	if err != nil {
		if cos.IsNotFoundError(err) {
			return nil
		}
		return fmt.Errorf("delete %s: %w", key, err)
	}
	return nil
}

func (s *COSStore) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := s.client.Object.Put(ctx, key, r, &cos.ObjectPutOptions{
		ObjectPutHeaderOptions: &cos.ObjectPutHeaderOptions{
			ContentLength: size,
			ContentType:   contentType,
			CacheControl:  "public, max-age=31536000, immutable",
		},
	})
	if err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	return nil
}
