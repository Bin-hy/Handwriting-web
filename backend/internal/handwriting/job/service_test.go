package job

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
	licensesvc "handwriting/web/backend/internal/license/service"
)

type fakeStore struct {
	jobs                map[string]*domain.ExportJob
	byIdem              map[string]*domain.ExportJob
	grants              map[string]*domain.LocalExportGrant
	events              []string
	requeues            int
	createJobErr        error
	createLocalGrantErr error
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		jobs: map[string]*domain.ExportJob{}, byIdem: map[string]*domain.ExportJob{},
		grants: map[string]*domain.LocalExportGrant{},
	}
}

func (f *fakeStore) GetJobByIdempotency(_ context.Context, _, key string) (*domain.ExportJob, error) {
	if j, ok := f.byIdem[key]; ok {
		return j, nil
	}
	return nil, sql.ErrNoRows
}
func (f *fakeStore) CreateJob(_ context.Context, j *domain.ExportJob) error {
	if f.createJobErr != nil {
		return f.createJobErr
	}
	f.jobs[j.ID] = j
	f.byIdem[j.IdempotencyKey] = j
	return nil
}
func (f *fakeStore) GetJob(_ context.Context, id string) (*domain.ExportJob, error) {
	if j, ok := f.jobs[id]; ok {
		return j, nil
	}
	return nil, sql.ErrNoRows
}
func (f *fakeStore) MarkRendering(_ context.Context, id, workerID string, at time.Time) error {
	if j, ok := f.jobs[id]; ok {
		j.Status = domain.JobRendering
		j.WorkerID = &workerID
		j.StartedAt = &at
	}
	return nil
}
func (f *fakeStore) CompleteJob(_ context.Context, id, pdfKey string, size int64, workerID string, at time.Time) error {
	if j, ok := f.jobs[id]; ok {
		j.Status = domain.JobSucceeded
		j.PDFObjectKey = &pdfKey
		j.PDFSizeBytes = &size
		j.WorkerID = &workerID
		j.FinishedAt = &at
	}
	return nil
}
func (f *fakeStore) FailJob(_ context.Context, id, code, message string, at time.Time) error {
	if j, ok := f.jobs[id]; ok {
		j.Status = domain.JobFailed
		j.ErrorCode = &code
		j.ErrorMessage = &message
		j.FinishedAt = &at
	}
	return nil
}
func (f *fakeStore) RequeueJob(_ context.Context, id string, at time.Time) (int, error) {
	f.requeues++
	j, ok := f.jobs[id]
	if !ok {
		return 0, sql.ErrNoRows
	}
	j.Status = domain.JobQueued
	j.Attempts++
	j.QueuedAt = &at
	return j.Attempts, nil
}
func (f *fakeStore) AppendEvent(_ context.Context, _, status, _ string, _ time.Time) error {
	f.events = append(f.events, status)
	return nil
}

func (f *fakeStore) GetLocalGrantByID(_ context.Context, productID, id string) (*domain.LocalExportGrant, error) {
	if g, ok := f.grants[id]; ok && g.ProductID == productID {
		return g, nil
	}
	return nil, sql.ErrNoRows
}

func (f *fakeStore) GetLocalGrantByIdempotency(_ context.Context, productID, idempotencyKey string) (*domain.LocalExportGrant, error) {
	for _, g := range f.grants {
		if g.ProductID == productID && g.IdempotencyKey == idempotencyKey {
			return g, nil
		}
	}
	return nil, sql.ErrNoRows
}

func (f *fakeStore) CreateLocalGrant(_ context.Context, g *domain.LocalExportGrant) error {
	if f.createLocalGrantErr != nil {
		return f.createLocalGrantErr
	}
	f.grants[g.ID] = g
	return nil
}

func (f *fakeStore) UpdateLocalGrantStatus(_ context.Context, productID, id string, status domain.LocalGrantStatus, at time.Time) error {
	g, ok := f.grants[id]
	if !ok || g.ProductID != productID {
		return nil
	}
	switch g.Status {
	case domain.LocalGrantCommitted, domain.LocalGrantReleased, domain.LocalGrantExpired:
		return nil
	}
	g.Status = status
	g.UpdatedAt = at
	return nil
}

func (f *fakeStore) ListExpiredLocalGrants(_ context.Context, now time.Time, limit int) ([]*domain.LocalExportGrant, error) {
	var out []*domain.LocalExportGrant
	for _, g := range f.grants {
		if g.Status == domain.LocalGrantAuthorized && g.ExpiresAt.Before(now) {
			out = append(out, g)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

type fakeLicense struct {
	reservation *licensesvc.ReserveResult
	reserveErr  error
	commitErr   error
	releaseErr  error
	reserves    int
	commits     int
	releases    []string
}

func (f *fakeLicense) Reserve(context.Context, string, string, string, int, string, string) (*licensesvc.ReserveResult, error) {
	f.reserves++
	if f.reserveErr != nil {
		return nil, f.reserveErr
	}
	if f.reservation != nil {
		return f.reservation, nil
	}
	remaining := int64(1)
	return &licensesvc.ReserveResult{ReservationID: "res-1", KeyPrefix: "HW1234", RemainingUses: &remaining}, nil
}
func (f *fakeLicense) Commit(context.Context, string) error { f.commits++; return f.commitErr }
func (f *fakeLicense) Release(_ context.Context, id, reason string) error {
	f.releases = append(f.releases, id+":"+reason)
	return f.releaseErr
}
func (f *fakeLicense) Validate(context.Context, string, int) (*licensesvc.Entitlement, error) {
	return &licensesvc.Entitlement{Valid: true}, nil
}

type fakePublisher struct {
	messages []domain.RenderJobMessage
	err      error
}

func (f *fakePublisher) Publish(_ context.Context, msg domain.RenderJobMessage) error {
	if f.err != nil {
		return f.err
	}
	f.messages = append(f.messages, msg)
	return nil
}

type fakeObjects struct {
	deleted    []string
	presign    string
	presignErr error
}

func (f *fakeObjects) PresignGet(context.Context, string, time.Duration) (string, error) {
	return f.presign, f.presignErr
}
func (f *fakeObjects) PresignPut(context.Context, string, time.Duration) (string, error) {
	return "https://upload.example/pdf", f.presignErr
}
func (f *fakeObjects) Delete(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	return nil
}

type fakeAssets struct {
	assets []*domain.Asset
	err    error
}

func (f *fakeAssets) GetAssetsByIDs(_ context.Context, _ string, ids []string) ([]*domain.Asset, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return f.assets, f.err
}

func newJobFixture() (*Service, *fakeStore, *fakeLicense, *fakePublisher, *fakeObjects) {
	st := newFakeStore()
	lic := &fakeLicense{}
	pub := &fakePublisher{}
	obj := &fakeObjects{presign: "https://signed.example/pdf"}
	assets := &fakeAssets{assets: []*domain.Asset{{
		ID: "asset-1", ProductID: "prod-1", Kind: "font", ObjectKey: "assets/font.ttf", SHA256: []byte{1, 2, 3},
	}}}
	svc := New(st, assets, lic, pub, obj, "prod-1", 100, 24*time.Hour, "test-secret")
	svc.now = func() time.Time { return time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC) }
	return svc, st, lic, pub, obj
}

func TestCreateExport(t *testing.T) {
	svc, st, lic, pub, _ := newJobFixture()
	req := CreateExportRequest{
		Key: "HW-AAAA-BBBB-CCCC-DDDD", IdempotencyKey: "idem-1", Pages: 10,
		Params: json.RawMessage(`{"text":"hello"}`), AssetIDs: []string{"asset-1"},
	}
	j, err := svc.CreateExport(context.Background(), req)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if j.Status != domain.JobQueued || j.ReservationID != "res-1" || j.KeyPrefix != "HW1234" {
		t.Fatalf("unexpected job: %+v", j)
	}
	if len(st.jobs) != 1 || lic.reserves != 1 || len(pub.messages) != 1 {
		t.Fatalf("side effects wrong: jobs=%d reserves=%d messages=%d", len(st.jobs), lic.reserves, len(pub.messages))
	}
	msg := pub.messages[0]
	if msg.JobID != j.ID || msg.Pages != 10 || len(msg.Assets) != 1 || msg.PDFObjectKey == "" {
		t.Fatalf("unexpected message: %+v", msg)
	}
}

func TestCreateExportFormats(t *testing.T) {
	svc, st, _, pub, _ := newJobFixture()
	req := CreateExportRequest{
		Key: "k", IdempotencyKey: "idem-default", Pages: 1, Params: json.RawMessage(`{}`),
	}
	j, err := svc.CreateExport(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if j.Format != "pdf" || pub.messages[0].Format != "pdf" || pub.messages[0].ParamsFormat != "handwriting" {
		t.Fatalf("defaults wrong: job=%s msg=%+v", j.Format, pub.messages[0])
	}
	if got := pub.messages[0].PDFObjectKey; got[len(got)-4:] != ".pdf" {
		t.Fatalf("object key = %s", got)
	}

	req.IdempotencyKey = "idem-png"
	req.Format = "png_zip"
	req.ParamsFormat = "ui"
	j, err = svc.CreateExport(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if j.Format != "png_zip" || pub.messages[1].Format != "png_zip" || pub.messages[1].ParamsFormat != "ui" {
		t.Fatalf("png job wrong: job=%s msg=%+v", j.Format, pub.messages[1])
	}
	if got := pub.messages[1].PDFObjectKey; got[len(got)-4:] != ".zip" {
		t.Fatalf("object key = %s", got)
	}
	if len(st.jobs) != 2 {
		t.Fatalf("jobs = %d", len(st.jobs))
	}

	req.IdempotencyKey = "idem-bad-format"
	req.Format = "docx"
	if _, err := svc.CreateExport(context.Background(), req); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("error = %v, want ErrInvalidFormat", err)
	}
	req.Format = "pdf"
	req.ParamsFormat = "words"
	if _, err := svc.CreateExport(context.Background(), req); !errors.Is(err, ErrInvalidParamsFmt) {
		t.Fatalf("error = %v, want ErrInvalidParamsFmt", err)
	}
}

func TestCreateExportAssetBindings(t *testing.T) {
	svc, _, _, pub, _ := newJobFixture()
	_, err := svc.CreateExport(context.Background(), CreateExportRequest{
		Key: "k", IdempotencyKey: "idem-bind", Pages: 1, Params: json.RawMessage(`{}`),
		Assets: []AssetBinding{
			{AssetID: "asset-1", URI: "asset://font/body"},
			{AssetID: "asset-1", URI: "asset://font/title"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	assets := pub.messages[0].Assets
	if len(assets) != 2 || assets[0].URI != "asset://font/body" || assets[1].URI != "asset://font/title" {
		t.Fatalf("assets = %+v", assets)
	}

	_, err = svc.CreateExport(context.Background(), CreateExportRequest{
		Key: "k", IdempotencyKey: "idem-missing", Pages: 1, Params: json.RawMessage(`{}`),
		Assets: []AssetBinding{{AssetID: "asset-missing", URI: "asset://font/x"}},
	})
	if !errors.Is(err, ErrAssetsNotFound) {
		t.Fatalf("error = %v, want ErrAssetsNotFound", err)
	}
}

func TestCreateExportIdempotent(t *testing.T) {
	svc, st, lic, pub, _ := newJobFixture()
	existing := &domain.ExportJob{ID: "job-existing", IdempotencyKey: "idem-1", Status: domain.JobQueued}
	st.jobs[existing.ID] = existing
	st.byIdem[existing.IdempotencyKey] = existing

	j, err := svc.CreateExport(context.Background(), CreateExportRequest{
		Key: "k", IdempotencyKey: "idem-1", Pages: 1, Params: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if j.ID != existing.ID || lic.reserves != 0 || len(pub.messages) != 0 {
		t.Fatalf("idempotency not honored: %+v reserves=%d messages=%d", j, lic.reserves, len(pub.messages))
	}
}

func TestCreateExportEnqueueFailureReleases(t *testing.T) {
	svc, st, lic, pub, _ := newJobFixture()
	pub.err = errors.New("redis down")
	_, err := svc.CreateExport(context.Background(), CreateExportRequest{
		Key: "k", IdempotencyKey: "idem-1", Pages: 1, Params: json.RawMessage(`{}`),
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if len(lic.releases) != 1 {
		t.Fatalf("expected release, got %v", lic.releases)
	}
	for _, j := range st.jobs {
		if j.Status != domain.JobFailed {
			t.Fatalf("job status = %s, want failed", j.Status)
		}
	}
}

func makeJob(st *fakeStore, attempts int) *domain.ExportJob {
	j := &domain.ExportJob{
		ID: "job-1", ProductID: "prod-1", ReservationID: "res-1", IdempotencyKey: "idem-1",
		Status: domain.JobQueued, Pages: 1,
		InputJSON: []byte(`{"params":{"text":"x"},"seed":1,"assets":[]}`),
		Attempts:  attempts, CreatedAt: time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC),
	}
	st.jobs[j.ID] = j
	return j
}

func TestHandleResultSucceeded(t *testing.T) {
	svc, st, lic, _, _ := newJobFixture()
	j := makeJob(st, 0)
	err := svc.HandleResult(context.Background(), domain.RenderResult{
		JobID: j.ID, Status: "succeeded", PDFObjectKey: "pdf/1.pdf", PDFSizeBytes: 123,
	})
	if err != nil {
		t.Fatal(err)
	}
	if st.jobs[j.ID].Status != domain.JobSucceeded || lic.commits != 1 {
		t.Fatalf("status=%s commits=%d", st.jobs[j.ID].Status, lic.commits)
	}
}

func TestHandleResultLateSuccess(t *testing.T) {
	svc, st, lic, _, obj := newJobFixture()
	lic.commitErr = licensesvc.ErrReservationReleased
	j := makeJob(st, 0)
	err := svc.HandleResult(context.Background(), domain.RenderResult{
		JobID: j.ID, Status: "succeeded", PDFObjectKey: "pdf/1.pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	if st.jobs[j.ID].Status != domain.JobFailed || len(obj.deleted) != 1 {
		t.Fatalf("status=%s deleted=%v", st.jobs[j.ID].Status, obj.deleted)
	}
}

func TestHandleResultFailedRetriesThenReleases(t *testing.T) {
	svc, st, lic, pub, _ := newJobFixture()
	j := makeJob(st, 0)
	err := svc.HandleResult(context.Background(), domain.RenderResult{JobID: j.ID, Status: "failed", ErrorCode: "RENDER"})
	if err != nil {
		t.Fatal(err)
	}
	if st.jobs[j.ID].Attempts != 1 || len(pub.messages) != 1 || len(lic.releases) != 0 {
		t.Fatalf("retry state wrong: attempts=%d messages=%d releases=%d", st.jobs[j.ID].Attempts, len(pub.messages), len(lic.releases))
	}
	if pub.messages[0].Attempt != 1 {
		t.Fatalf("retry attempt = %d", pub.messages[0].Attempt)
	}

	j2 := makeJob(st, 3)
	j2.ID = "job-2"
	st.jobs[j2.ID] = j2
	err = svc.HandleResult(context.Background(), domain.RenderResult{JobID: j2.ID, Status: "failed", ErrorCode: "RENDER"})
	if err != nil {
		t.Fatal(err)
	}
	if st.jobs[j2.ID].Status != domain.JobFailed || len(lic.releases) != 1 {
		t.Fatalf("final failure wrong: status=%s releases=%d", st.jobs[j2.ID].Status, len(lic.releases))
	}
}

func TestDownloadURLNotReady(t *testing.T) {
	svc, st, _, _, _ := newJobFixture()
	j := makeJob(st, 0)
	if _, err := svc.DownloadURL(context.Background(), j.ID); !errors.Is(err, ErrNotReady) {
		t.Fatalf("error = %v, want not ready", err)
	}
}
