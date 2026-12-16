package s3

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
)

func TestOpenRejectsMissingOptions(t *testing.T) {
	valid := Options{Endpoint: "127.0.0.1:9000", Bucket: "bucket", AccessKey: "access", SecretKey: "secret"}
	cases := []struct {
		name string
		opts Options
		want string
	}{
		{"endpoint", Options{Bucket: "bucket", AccessKey: "access", SecretKey: "secret"}, "endpoint"},
		{"bucket", Options{Endpoint: "127.0.0.1:9000", AccessKey: "access", SecretKey: "secret"}, "bucket"},
		{"access key", Options{Endpoint: "127.0.0.1:9000", Bucket: "bucket", SecretKey: "secret"}, "access key"},
		{"secret key", Options{Endpoint: "127.0.0.1:9000", Bucket: "bucket", AccessKey: "access"}, "secret key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Open(tc.opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error mentioning %q, got %v", tc.want, err)
			}
		})
	}
	if _, err := Open(valid); err != nil {
		t.Fatalf("open valid options: %v", err)
	}
}

func TestOpenValid(t *testing.T) {
	c, err := Open(Options{Endpoint: "127.0.0.1:9000", Bucket: "bucket", AccessKey: "access", SecretKey: "secret"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if c == nil || c.bucket != "bucket" {
		t.Fatalf("unexpected client: %+v", c)
	}
}

func TestPresignPutWithContentType(t *testing.T) {
	c, err := Open(Options{
		Endpoint:       "fake.example.com",
		Region:         "auto",
		Bucket:         "fonts",
		AccessKey:      "id",
		SecretKey:      "key",
		UseSSL:         true,
		ForcePathStyle: true,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	raw, err := c.PresignPutWithContentType(context.Background(), "pending/demo/Font.ttf", "font/ttf", 900*time.Second)
	if err != nil {
		t.Fatalf("presign put: %v", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	if u.Scheme != "https" {
		t.Fatalf("scheme = %q", u.Scheme)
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
	if q.Get("X-Amz-Expires") != "900" {
		t.Fatalf("expires = %q", q.Get("X-Amz-Expires"))
	}
	if !strings.Contains(q.Get("X-Amz-SignedHeaders"), "content-type") {
		t.Fatalf("signed headers = %q", q.Get("X-Amz-SignedHeaders"))
	}
	if !strings.Contains(q.Get("X-Amz-Credential"), "/auto/s3/aws4_request") {
		t.Fatalf("credential = %q", q.Get("X-Amz-Credential"))
	}
	if q.Get("X-Amz-Signature") == "" {
		t.Fatal("missing X-Amz-Signature")
	}
}

func TestPresignPutAndGet(t *testing.T) {
	c, err := Open(Options{Endpoint: "fake.example.com", Region: "us-east-1", Bucket: "bucket", AccessKey: "id", SecretKey: "key", UseSSL: true})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for name, fn := range map[string]func() (string, error){
		"put": func() (string, error) { return c.PresignPut(context.Background(), "assets/a.png", time.Minute) },
		"get": func() (string, error) { return c.PresignGet(context.Background(), "assets/a.png", time.Minute) },
	} {
		raw, err := fn()
		if err != nil {
			t.Fatalf("presign %s: %v", name, err)
		}
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %s url: %v", name, err)
		}
		if u.Query().Get("X-Amz-Signature") == "" {
			t.Fatalf("%s url missing signature: %q", name, raw)
		}
	}
}

func newFakeS3(t *testing.T, bucket string) *Client {
	t.Helper()
	backend := s3mem.New()
	if err := backend.CreateBucket(bucket); err != nil {
		t.Fatalf("create bucket: %v", err)
	}
	faker := gofakes3.New(backend)
	srv := httptest.NewServer(faker.Server())
	t.Cleanup(srv.Close)
	endpoint := strings.TrimPrefix(srv.URL, "http://")
	c, err := Open(Options{
		Endpoint:       endpoint,
		Region:         "us-east-1",
		Bucket:         bucket,
		AccessKey:      "test",
		SecretKey:      "test",
		UseSSL:         false,
		ForcePathStyle: true,
	})
	if err != nil {
		t.Fatalf("open fake s3: %v", err)
	}
	return c
}

func TestClientObjectOperationsOnFakeS3(t *testing.T) {
	c := newFakeS3(t, "test-bucket")
	ctx := context.Background()
	payload := []byte("hello s3")

	if err := c.PutWithCacheControl(ctx, "pending/a.bin", bytes.NewReader(payload), int64(len(payload)), "application/octet-stream", "public, max-age=31536000, immutable"); err != nil {
		t.Fatalf("put: %v", err)
	}
	size, err := c.Head(ctx, "pending/a.bin")
	if err != nil {
		t.Fatalf("head: %v", err)
	}
	if size != int64(len(payload)) {
		t.Fatalf("size = %d, want %d", size, len(payload))
	}
	rc, err := c.Get(ctx, "pending/a.bin")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("content = %q, want %q", got, payload)
	}
	if err := c.Copy(ctx, "pending/a.bin", "fonts/a.bin"); err != nil {
		t.Fatalf("copy: %v", err)
	}
	if size, err := c.Head(ctx, "fonts/a.bin"); err != nil || size != int64(len(payload)) {
		t.Fatalf("head copy: size=%d err=%v", size, err)
	}
	if err := c.Delete(ctx, "pending/a.bin"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := c.Head(ctx, "pending/a.bin"); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("head deleted error = %v, want ErrObjectNotFound", err)
	}
	if err := c.Delete(ctx, "missing.bin"); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
	if err := c.Copy(ctx, "missing.bin", "fonts/x.bin"); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("copy missing error = %v, want ErrObjectNotFound", err)
	}
	if _, err := c.Head(ctx, "missing.bin"); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("head missing error = %v, want ErrObjectNotFound", err)
	}
	if _, err := c.Get(ctx, "missing.bin"); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("get missing error = %v, want ErrObjectNotFound", err)
	}
}
