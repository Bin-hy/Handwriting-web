package api

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
	"handwriting/web/backend/internal/handwriting/job"
	licensesvc "handwriting/web/backend/internal/license/service"
)

type fakeExportStore struct {
	created *domain.ExportJob
}

func (f *fakeExportStore) GetJobByIdempotency(context.Context, string, string) (*domain.ExportJob, error) {
	return nil, sql.ErrNoRows
}

func (f *fakeExportStore) CreateJob(_ context.Context, j *domain.ExportJob) error {
	f.created = j
	return nil
}

func (f *fakeExportStore) GetJob(context.Context, string) (*domain.ExportJob, error) {
	return nil, sql.ErrNoRows
}

func (f *fakeExportStore) MarkRendering(context.Context, string, string, time.Time) error {
	return nil
}

func (f *fakeExportStore) CompleteJob(context.Context, string, string, int64, string, time.Time) error {
	return nil
}

func (f *fakeExportStore) FailJob(context.Context, string, string, string, time.Time) error {
	return nil
}

func (f *fakeExportStore) RequeueJob(context.Context, string, time.Time) (int, error) {
	return 0, nil
}

func (f *fakeExportStore) AppendEvent(context.Context, string, string, string, time.Time) error {
	return nil
}

func (f *fakeExportStore) GetLocalGrantByID(context.Context, string, string) (*domain.LocalExportGrant, error) {
	return nil, sql.ErrNoRows
}

func (f *fakeExportStore) GetLocalGrantByIdempotency(context.Context, string, string) (*domain.LocalExportGrant, error) {
	return nil, sql.ErrNoRows
}

func (f *fakeExportStore) CreateLocalGrant(context.Context, *domain.LocalExportGrant) error {
	return nil
}

func (f *fakeExportStore) UpdateLocalGrantStatus(context.Context, string, string, domain.LocalGrantStatus, time.Time) error {
	return nil
}

func (f *fakeExportStore) ListExpiredLocalGrants(context.Context, time.Time, int) ([]*domain.LocalExportGrant, error) {
	return nil, nil
}

type fakeExportAssets struct{}

func (fakeExportAssets) GetAssetsByIDs(context.Context, string, []string) ([]*domain.Asset, error) {
	return nil, nil
}

type fakeExportLicense struct {
	idempotencyKey string
}

func (f *fakeExportLicense) Reserve(_ context.Context, _, _, idempotencyKey string, _ int, _, _ string) (*licensesvc.ReserveResult, error) {
	f.idempotencyKey = idempotencyKey
	return &licensesvc.ReserveResult{ReservationID: "res-1", KeyPrefix: "HW"}, nil
}

func (f *fakeExportLicense) Commit(context.Context, string) error { return nil }

func (f *fakeExportLicense) Release(context.Context, string, string) error { return nil }

func (f *fakeExportLicense) Validate(context.Context, string, int) (*licensesvc.Entitlement, error) {
	return nil, nil
}

type fakeExportPublisher struct{}

func (fakeExportPublisher) Publish(context.Context, domain.RenderJobMessage) error { return nil }

type fakeExportObjects struct{}

func (fakeExportObjects) PresignGet(context.Context, string, time.Duration) (string, error) {
	return "https://example.com/get", nil
}

func (fakeExportObjects) PresignPut(context.Context, string, time.Duration) (string, error) {
	return "https://example.com/put", nil
}

func (fakeExportObjects) Delete(context.Context, string) error { return nil }

func TestCreateExportReadsIdempotencyHeader(t *testing.T) {
	store := &fakeExportStore{}
	lic := &fakeExportLicense{}
	svc := job.New(store, fakeExportAssets{}, lic, fakeExportPublisher{}, fakeExportObjects{}, "product", 100, time.Hour, "test-secret")
	h := &Handlers{jobs: svc}

	body := `{"key":"HW-TEST-KEY","format":"pdf","params_format":"ui","pages":1,"seed":1,"params":{},"assets":[]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/exports", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "idem-header-1")
	rec := httptest.NewRecorder()

	h.CreateExport(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if lic.idempotencyKey != "idem-header-1" {
		t.Fatalf("reserve idempotency key = %q", lic.idempotencyKey)
	}
	if store.created == nil || store.created.IdempotencyKey != "idem-header-1" {
		t.Fatalf("created job = %+v", store.created)
	}
}
