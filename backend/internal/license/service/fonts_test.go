package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/license/store"
)

type fakeFontRepo struct {
	fonts   map[string]*domain.FontAsset
	created int
}

func newFakeFontRepo(fonts ...*domain.FontAsset) *fakeFontRepo {
	m := make(map[string]*domain.FontAsset)
	for _, f := range fonts {
		m[f.ID] = f
	}
	return &fakeFontRepo{fonts: m}
}

func (r *fakeFontRepo) ListFonts(ctx context.Context, filter store.FontFilter) ([]*domain.FontAsset, error) {
	var out []*domain.FontAsset
	for _, f := range r.fonts {
		out = append(out, f)
	}
	return out, nil
}

func (r *fakeFontRepo) GetFont(ctx context.Context, id string) (*domain.FontAsset, error) {
	f, ok := r.fonts[id]
	if !ok {
		return nil, sql.ErrNoRows
	}
	cp := *f
	return &cp, nil
}

func (r *fakeFontRepo) CreateFont(ctx context.Context, f *domain.FontAsset) error {
	cp := *f
	r.fonts[f.ID] = &cp
	r.created++
	return nil
}

func (r *fakeFontRepo) UpdateFontMeta(ctx context.Context, f *domain.FontAsset) error {
	cp := *f
	r.fonts[f.ID] = &cp
	return nil
}

func (r *fakeFontRepo) SetFontFile(ctx context.Context, id, key, name, sha string, size int64) error {
	f := r.fonts[id]
	f.FileKey, f.FileName, f.FileSHA256, f.FileSize = key, name, sha, size
	return nil
}

func (r *fakeFontRepo) SetFontPreview(ctx context.Context, id, key, sha string) error {
	f := r.fonts[id]
	f.PreviewKey, f.PreviewSHA256 = key, sha
	return nil
}

func (r *fakeFontRepo) PublishFont(ctx context.Context, id string, at time.Time) error {
	f := r.fonts[id]
	f.Status = domain.FontStatusPublished
	f.PublishedAt = &at
	return nil
}

func (r *fakeFontRepo) UnpublishFont(ctx context.Context, id string) error {
	r.fonts[id].Status = domain.FontStatusOffline
	return nil
}

func (r *fakeFontRepo) DeleteFont(ctx context.Context, id string) error {
	delete(r.fonts, id)
	return nil
}

func (r *fakeFontRepo) ListPublishedFonts(ctx context.Context) ([]*domain.FontAsset, error) {
	return nil, nil
}

type fakeObjects struct {
	exists  map[string]bool
	deleted []string
	copied  [][2]string
	put     []string
	badSHA  bool
}

func (o *fakeObjects) PresignPut(ctx context.Context, key, contentType string) (string, time.Time, error) {
	return "https://cos.example.com/" + key, time.Now().Add(15 * time.Minute), nil
}

func (o *fakeObjects) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	return "https://cos.example.com/" + key, time.Now().Add(ttl), nil
}

func (o *fakeObjects) Head(ctx context.Context, key string) (int64, error) {
	return 1, nil
}

func (o *fakeObjects) HashAndVerify(ctx context.Context, key string, size int64, sha string) error {
	if o.badSHA {
		return errors.New("sha mismatch")
	}
	return nil
}

func (o *fakeObjects) Copy(ctx context.Context, src, dst string) error {
	o.copied = append(o.copied, [2]string{src, dst})
	return nil
}

func (o *fakeObjects) Delete(ctx context.Context, key string) error {
	o.deleted = append(o.deleted, key)
	return nil
}

func (o *fakeObjects) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	o.put = append(o.put, key)
	return nil
}

type fakeLocker struct {
	busy bool
	keys []string
}

func (l *fakeLocker) Acquire(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if l.busy {
		return false, nil
	}
	l.keys = append(l.keys, key)
	return true, nil
}

func (l *fakeLocker) Release(ctx context.Context, key string) error {
	return nil
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func validFont(id string, status domain.FontStatus) *domain.FontAsset {
	return &domain.FontAsset{
		ID: id, Name: "测试字体", Family: "Test", Tags: []string{"钢笔"},
		LicenseName: "授权", Source: domain.FontSourceManaged, Status: status,
	}
}

func TestCreateDraftNormalizes(t *testing.T) {
	repo := newFakeFontRepo()
	svc := NewFontService(repo, &fakeObjects{}, &fakeLocker{})
	svc.newID = func() string { return "font-test" }
	f, err := svc.CreateDraft(context.Background(), FontMetaInput{
		Name: " 新字体 ", Family: "New", Tags: []string{" 楷书 ", "楷书", ""}, LicenseName: " 商业授权 ",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if f.ID != "font-test" || f.Status != domain.FontStatusDraft || f.Source != domain.FontSourceManaged {
		t.Fatalf("unexpected draft: %+v", f)
	}
	if len(f.Tags) != 1 || f.Tags[0] != "楷书" {
		t.Fatalf("tags = %v", f.Tags)
	}
	if f.Name != "新字体" || f.LicenseName != "商业授权" {
		t.Fatalf("not trimmed: %+v", f)
	}
}

func TestPublishRequiresPreview(t *testing.T) {
	f := validFont("font-a", domain.FontStatusDraft)
	f.FileKey, f.FileName, f.FileSHA256, f.FileSize = "pending/font-a/x/a.ttf", "a.ttf", hashOf("a"), 1
	svc := NewFontService(newFakeFontRepo(f), &fakeObjects{}, &fakeLocker{})
	if _, err := svc.Publish(context.Background(), "font-a"); !errors.Is(err, ErrFontNotPublishable) {
		t.Fatalf("err = %v, want not publishable", err)
	}
}

func TestUnpublishReferencedBlocked(t *testing.T) {
	f := validFont("zhongqi-wujiarui", domain.FontStatusPublished)
	svc := NewFontService(newFakeFontRepo(f), &fakeObjects{}, &fakeLocker{})
	_, err := svc.Unpublish(context.Background(), "zhongqi-wujiarui")
	var refErr *FontReferencedError
	if !errors.As(err, &refErr) || len(refErr.Presets) == 0 {
		t.Fatalf("err = %v, want referenced error", err)
	}
}

func TestDeleteRejectsPublished(t *testing.T) {
	f := validFont("font-a", domain.FontStatusPublished)
	svc := NewFontService(newFakeFontRepo(f), &fakeObjects{}, &fakeLocker{})
	if err := svc.Delete(context.Background(), "font-a"); !errors.Is(err, ErrFontNotDeletable) {
		t.Fatalf("err = %v", err)
	}
}

func TestDeleteDraftCleansObjects(t *testing.T) {
	f := validFont("font-a", domain.FontStatusDraft)
	f.FileKey, f.PreviewKey = "pending/font-a/x/a.ttf", "pending/font-a/x/preview.png"
	repo := newFakeFontRepo(f)
	objects := &fakeObjects{}
	svc := NewFontService(repo, objects, &fakeLocker{})
	if err := svc.Delete(context.Background(), "font-a"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(objects.deleted) != 2 || len(repo.fonts) != 0 {
		t.Fatalf("deleted=%v fonts=%d", objects.deleted, len(repo.fonts))
	}
}

func TestUploadLockBusy(t *testing.T) {
	f := validFont("font-a", domain.FontStatusDraft)
	svc := NewFontService(newFakeFontRepo(f), &fakeObjects{}, &fakeLocker{busy: true})
	_, err := svc.RequestUpload(context.Background(), "font-a", "font", "a.ttf", 10, hashOf("x"))
	if !errors.Is(err, ErrFontUploadBusy) {
		t.Fatalf("err = %v", err)
	}
}

func TestPublishCopiesAndIsIdempotent(t *testing.T) {
	f := validFont("font-a", domain.FontStatusDraft)
	f.FileKey, f.FileName, f.FileSHA256, f.FileSize = "pending/font-a/abc/a.ttf", "a.ttf", hashOf("a"), 10
	f.PreviewKey, f.PreviewSHA256 = "pending/font-a/abc/preview.png", hashOf("p")
	repo := newFakeFontRepo(f)
	objects := &fakeObjects{}
	svc := NewFontService(repo, objects, &fakeLocker{})

	got, err := svc.Publish(context.Background(), "font-a")
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if got.Status != domain.FontStatusPublished || got.FileKey != "fonts/font-a/a.ttf" || got.PreviewKey != "fonts/font-a/preview.png" {
		t.Fatalf("unexpected published: %+v", got)
	}
	if len(objects.copied) != 2 {
		t.Fatalf("copied = %v", objects.copied)
	}
	if _, err := svc.Publish(context.Background(), "font-a"); err != nil {
		t.Fatalf("republish: %v", err)
	}
	if len(objects.copied) != 2 {
		t.Fatalf("republish copied again: %v", objects.copied)
	}
}

func TestCompleteUploadReleasesLockOnFailure(t *testing.T) {
	f := validFont("font-a", domain.FontStatusDraft)
	objects := &fakeObjects{badSHA: true}
	locker := &fakeLocker{}
	svc := NewFontService(newFakeFontRepo(f), objects, locker)
	_, err := svc.CompleteUpload(context.Background(), "font-a", "font", "pending/font-a/abc/a.ttf", hashOf("a"), 10)
	if err == nil || !strings.Contains(err.Error(), "sha mismatch") {
		t.Fatalf("err = %v", err)
	}
}
