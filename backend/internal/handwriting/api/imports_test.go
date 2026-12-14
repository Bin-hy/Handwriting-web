package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/handwriting/domain"
	"handwriting/web/backend/internal/handwriting/importjob"
)

type fakeImportService struct {
	job        *domain.ImportJob
	err        error
	pages      []importjob.PageURL
	createCall int
}

func (f *fakeImportService) CreateImport(_ context.Context, req importjob.CreateImportRequest) (*domain.ImportJob, error) {
	f.createCall++
	if f.err != nil {
		return nil, f.err
	}
	return f.job, nil
}
func (f *fakeImportService) GetImport(context.Context, string) (*domain.ImportJob, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.job, nil
}
func (f *fakeImportService) PageURLs(context.Context, *domain.ImportJob) ([]importjob.PageURL, error) {
	return f.pages, nil
}

func newImportRequest(t *testing.T, idempotency string, fileBody []byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if fileBody != nil {
		fw, err := mw.CreateFormFile("file", "doc.pdf")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(fileBody); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.WriteField("extract_regions", "true"); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/imports", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if idempotency != "" {
		req.Header.Set("Idempotency-Key", idempotency)
	}
	return req
}

func importHandlers(svc ImportService) *Handlers {
	return NewHandlers(nil, nil, svc, "", "", nil, 30<<20, 100)
}

func TestCreateImportRequiresIdempotency(t *testing.T) {
	svc := &fakeImportService{job: &domain.ImportJob{ID: "imp-1", Status: domain.JobQueued}}
	rec := httptest.NewRecorder()
	importHandlers(svc).CreateImport(rec, newImportRequest(t, "", []byte("%PDF-1.7")))
	if rec.Code != http.StatusBadRequest || svc.createCall != 0 {
		t.Fatalf("code=%d calls=%d", rec.Code, svc.createCall)
	}
}

func TestCreateImportSuccess(t *testing.T) {
	svc := &fakeImportService{job: &domain.ImportJob{ID: "imp-1", Status: domain.JobQueued}}
	rec := httptest.NewRecorder()
	importHandlers(svc).CreateImport(rec, newImportRequest(t, "idem-1", []byte("%PDF-1.7")))
	if rec.Code != http.StatusAccepted || svc.createCall != 1 {
		t.Fatalf("code=%d calls=%d body=%s", rec.Code, svc.createCall, rec.Body.String())
	}
	var resp importResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.ID != "imp-1" || resp.Status != "queued" {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestCreateImportErrorMapping(t *testing.T) {
	cases := []struct {
		err  error
		code int
	}{
		{importjob.ErrUnsupportedType, http.StatusUnsupportedMediaType},
		{importjob.ErrFileTooLarge, http.StatusRequestEntityTooLarge},
		{importjob.ErrInvalidFile, http.StatusBadRequest},
	}
	for _, tc := range cases {
		svc := &fakeImportService{err: tc.err}
		rec := httptest.NewRecorder()
		importHandlers(svc).CreateImport(rec, newImportRequest(t, "idem-1", []byte("%PDF-1.7")))
		if rec.Code != tc.code {
			t.Fatalf("%v: code=%d want %d", tc.err, rec.Code, tc.code)
		}
	}
}

func TestGetImport(t *testing.T) {
	svc := &fakeImportService{
		job: &domain.ImportJob{
			ID: "imp-1", Status: domain.JobSucceeded, OMMLCount: 2,
			RegionsJSON: []byte(`[{"role":2}]`),
		},
		pages: []importjob.PageURL{{URL: "https://signed/0.png", Width: 1654, Height: 2339}},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/imports/imp-1", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "imp-1")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	importHandlers(svc).GetImport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp importResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Pages) != 1 || resp.Pages[0].Width != 1654 || resp.OMMLCount != 2 || len(resp.Regions) == 0 {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestGetImportNotFound(t *testing.T) {
	svc := &fakeImportService{err: sql.ErrNoRows}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/imports/missing", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "missing")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	importHandlers(svc).GetImport(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("code=%d", rec.Code)
	}
}
