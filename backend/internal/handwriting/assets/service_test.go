package assets

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"io"
	"strings"
	"testing"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
)

type fakeAssetStore struct {
	byHash map[string]*domain.Asset
	saved  []*domain.Asset
}

func (f *fakeAssetStore) FindAssetByHash(_ context.Context, _ string, sha []byte) (*domain.Asset, error) {
	if a, ok := f.byHash[string(sha)]; ok {
		return a, nil
	}
	return nil, sql.ErrNoRows
}
func (f *fakeAssetStore) CreateAsset(_ context.Context, a *domain.Asset) error {
	f.saved = append(f.saved, a)
	f.byHash[string(a.SHA256)] = a
	return nil
}

type fakeObjects struct {
	puts    []string
	deletes []string
}

func (f *fakeObjects) Put(_ context.Context, key string, _ io.Reader, _ int64, _ string) error {
	f.puts = append(f.puts, key)
	return nil
}
func (f *fakeObjects) PresignGet(context.Context, string, time.Duration) (string, error) {
	return "https://signed", nil
}
func (f *fakeObjects) Delete(_ context.Context, key string) error {
	f.deletes = append(f.deletes, key)
	return nil
}

const png1x1 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Y9ZQmcAAAAASUVORK5CYII="

func newAssetFixture(t *testing.T) (*Service, *fakeAssetStore, *fakeObjects) {
	t.Helper()
	st := &fakeAssetStore{byHash: map[string]*domain.Asset{}}
	obj := &fakeObjects{}
	svc := New(st, obj, "prod-1", 7*24*time.Hour)
	svc.now = func() time.Time { return time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC) }
	return svc, st, obj
}

func TestUploadBackgroundAndDedupe(t *testing.T) {
	svc, st, obj := newAssetFixture(t)
	data, err := base64.StdEncoding.DecodeString(png1x1)
	if err != nil {
		t.Fatal(err)
	}
	a, err := svc.Upload(context.Background(), "background", "paper.png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if a.ID == "" || a.Kind != "background" || len(obj.puts) != 1 || len(st.saved) != 1 {
		t.Fatalf("unexpected asset: %+v puts=%d saved=%d", a, len(obj.puts), len(st.saved))
	}
	a2, err := svc.Upload(context.Background(), "background", "paper2.png", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if a2.ID != a.ID || len(obj.puts) != 1 {
		t.Fatal("duplicate upload was not deduplicated")
	}
}

func TestUploadRejectsBadInput(t *testing.T) {
	svc, _, _ := newAssetFixture(t)
	if _, err := svc.Upload(context.Background(), "other", "x.png", strings.NewReader("x")); err == nil {
		t.Fatal("expected kind error")
	}
	if _, err := svc.Upload(context.Background(), "background", "x.exe", strings.NewReader("x")); err == nil {
		t.Fatal("expected extension error")
	}
	if _, err := svc.Upload(context.Background(), "background", "x.png", strings.NewReader("not an image")); err == nil {
		t.Fatal("expected image sniff error")
	}
}
