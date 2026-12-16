package fontcat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"

	platforms3 "handwriting/web/backend/internal/platform/s3"
)

func TestNewS3StoreRejectsEmptyConfig(t *testing.T) {
	valid := platforms3.Options{Endpoint: "127.0.0.1:9000", Bucket: "fonts", AccessKey: "id", SecretKey: "key"}
	cases := map[string]platforms3.Options{
		"endpoint": {Bucket: "fonts", AccessKey: "id", SecretKey: "key"},
		"bucket":   {Endpoint: "127.0.0.1:9000", AccessKey: "id", SecretKey: "key"},
		"access":   {Endpoint: "127.0.0.1:9000", Bucket: "fonts", SecretKey: "key"},
		"secret":   {Endpoint: "127.0.0.1:9000", Bucket: "fonts", AccessKey: "id"},
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := NewS3Store(opts, 0)
			if !errors.Is(err, ErrStorageNotConfigured) {
				t.Fatalf("error = %v, want ErrStorageNotConfigured", err)
			}
		})
	}
	if _, err := NewS3Store(valid, 0); err != nil {
		t.Fatalf("new store: %v", err)
	}
}

func TestS3StorePresignPut(t *testing.T) {
	store, err := NewS3Store(platforms3.Options{
		Endpoint:       "fake.example.com",
		Region:         "auto",
		Bucket:         "fonts",
		AccessKey:      "id",
		SecretKey:      "key",
		UseSSL:         true,
		ForcePathStyle: true,
	}, 15*time.Minute)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	raw, expires, err := store.PresignPut(context.Background(), "pending/demo/Font.ttf", "font/ttf")
	if err != nil {
		t.Fatalf("presign: %v", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	if u.Host != "fake.example.com" {
		t.Fatalf("host = %q", u.Host)
	}
	if u.Path != "/fonts/pending/demo/Font.ttf" {
		t.Fatalf("path = %q", u.Path)
	}
	q := u.Query()
	if q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" {
		t.Fatalf("algorithm = %q", q.Get("X-Amz-Algorithm"))
	}
	if !strings.Contains(q.Get("X-Amz-SignedHeaders"), "content-type") {
		t.Fatalf("content-type not signed: %q", q.Get("X-Amz-SignedHeaders"))
	}
	if d := time.Until(expires); d < 14*time.Minute || d > 16*time.Minute {
		t.Fatalf("unexpected expiry: %v", d)
	}
}

func newFakeStore(t *testing.T) (*S3Store, string) {
	t.Helper()
	backend := s3mem.New()
	if err := backend.CreateBucket("fonts-test"); err != nil {
		t.Fatalf("create bucket: %v", err)
	}
	srv := httptest.NewServer(gofakes3.New(backend).Server())
	t.Cleanup(srv.Close)
	store, err := NewS3Store(platforms3.Options{
		Endpoint:       strings.TrimPrefix(srv.URL, "http://"),
		Region:         "us-east-1",
		Bucket:         "fonts-test",
		AccessKey:      "test",
		SecretKey:      "test",
		UseSSL:         false,
		ForcePathStyle: true,
	}, 15*time.Minute)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return store, srv.URL
}

func TestS3StoreOperationsOnFakeS3(t *testing.T) {
	store, srvURL := newFakeStore(t)
	ctx := context.Background()
	payload := []byte("font-binary")
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])

	if err := store.Put(ctx, "fonts/f1/preview.png", bytes.NewReader(payload), int64(len(payload)), "image/png"); err != nil {
		t.Fatalf("put: %v", err)
	}
	size, err := store.Head(ctx, "fonts/f1/preview.png")
	if err != nil {
		t.Fatalf("head: %v", err)
	}
	if size != int64(len(payload)) {
		t.Fatalf("size = %d, want %d", size, len(payload))
	}
	raw, _, err := store.PresignGet(ctx, "fonts/f1/preview.png", time.Minute)
	if err != nil {
		t.Fatalf("presign get: %v", err)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse presign url: %v", err)
	}
	parsed.Scheme = "http"
	parsed.Host = strings.TrimPrefix(srvURL, "http://")
	resp, err := http.Get(parsed.String())
	if err != nil {
		t.Fatalf("get object: %v", err)
	}
	gotBody, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read object: %v", err)
	}
	if resp.StatusCode != http.StatusOK || !bytes.Equal(gotBody, payload) {
		t.Fatalf("get status=%d body=%q", resp.StatusCode, gotBody)
	}
	if got := resp.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q", got)
	}

	if err := store.HashAndVerify(ctx, "fonts/f1/preview.png", int64(len(payload)), strings.ToUpper(sha)); err != nil {
		t.Fatalf("hash verify: %v", err)
	}
	if err := store.HashAndVerify(ctx, "fonts/f1/preview.png", int64(len(payload))+1, sha); !errors.Is(err, ErrObjectSize) {
		t.Fatalf("size mismatch error = %v, want ErrObjectSize", err)
	}
	if err := store.HashAndVerify(ctx, "fonts/f1/preview.png", int64(len(payload)), strings.Repeat("0", 64)); !errors.Is(err, ErrObjectSHA256) {
		t.Fatalf("sha mismatch error = %v, want ErrObjectSHA256", err)
	}
	if err := store.HashAndVerify(ctx, "fonts/f1/missing.png", 0, ""); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("missing verify error = %v, want ErrObjectNotFound", err)
	}

	if err := store.Copy(ctx, "fonts/f1/preview.png", "fonts/f1/font.ttf"); err != nil {
		t.Fatalf("copy: %v", err)
	}
	if size, err := store.Head(ctx, "fonts/f1/font.ttf"); err != nil || size != int64(len(payload)) {
		t.Fatalf("head copy: size=%d err=%v", size, err)
	}

	if _, err := store.Head(ctx, "fonts/f1/missing.ttf"); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("head missing error = %v, want ErrObjectNotFound", err)
	}
	if err := store.Copy(ctx, "fonts/f1/missing.ttf", "fonts/f1/x.ttf"); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("copy missing error = %v, want ErrObjectNotFound", err)
	}

	if err := store.Delete(ctx, "fonts/f1/preview.png"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Head(ctx, "fonts/f1/preview.png"); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("head deleted error = %v, want ErrObjectNotFound", err)
	}
	if err := store.Delete(ctx, "fonts/f1/missing.png"); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
}
