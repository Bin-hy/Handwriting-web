package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/handwriting/domain"
	"handwriting/web/backend/internal/handwriting/job"
	licensesvc "handwriting/web/backend/internal/license/service"
)

type apiGrantStore struct {
	job.Store
	grants map[string]*domain.LocalExportGrant
}

func (s *apiGrantStore) GetLocalGrantByID(_ context.Context, _, id string) (*domain.LocalExportGrant, error) {
	g, ok := s.grants[id]
	if !ok {
		return nil, sql.ErrNoRows
	}
	return g, nil
}

func (s *apiGrantStore) GetLocalGrantByIdempotency(_ context.Context, _, idem string) (*domain.LocalExportGrant, error) {
	for _, g := range s.grants {
		if g.IdempotencyKey == idem {
			return g, nil
		}
	}
	return nil, sql.ErrNoRows
}

func (s *apiGrantStore) CreateLocalGrant(_ context.Context, g *domain.LocalExportGrant) error {
	s.grants[g.ID] = g
	return nil
}

func (s *apiGrantStore) UpdateLocalGrantStatus(_ context.Context, _, id string, status domain.LocalGrantStatus, at time.Time) error {
	g, ok := s.grants[id]
	if !ok {
		return sql.ErrNoRows
	}
	switch g.Status {
	case domain.LocalGrantCommitted, domain.LocalGrantReleased, domain.LocalGrantExpired:
		return nil
	}
	g.Status = status
	g.UpdatedAt = at
	return nil
}

func (s *apiGrantStore) ListExpiredLocalGrants(_ context.Context, now time.Time, _ int) ([]*domain.LocalExportGrant, error) {
	return nil, nil
}

type apiLicense struct {
	reserves int
	releases []string
	commits  int
}

func (l *apiLicense) Reserve(_ context.Context, _, _, _ string, _ int, _, _ string) (*licensesvc.ReserveResult, error) {
	l.reserves++
	remaining := int64(1)
	return &licensesvc.ReserveResult{
		ReservationID: "res-api", KeyPrefix: "KEY", RemainingUses: &remaining,
		ReservationExpiresAt: time.Now().UTC().Add(30 * time.Minute),
	}, nil
}
func (l *apiLicense) Commit(context.Context, string) error {
	l.commits++
	return nil
}
func (l *apiLicense) Release(_ context.Context, id, reason string) error {
	l.releases = append(l.releases, id+":"+reason)
	return nil
}
func (l *apiLicense) Validate(context.Context, string, int) (*licensesvc.Entitlement, error) {
	return nil, nil
}

func newLocalExportRouter(t *testing.T) (http.Handler, *apiGrantStore, *apiLicense) {
	t.Helper()
	st := &apiGrantStore{grants: map[string]*domain.LocalExportGrant{}}
	lic := &apiLicense{}
	svc := job.New(st, nil, lic, nil, nil, "prod-1", 100, time.Hour, "test-secret")
	h := NewHandlers(nil, svc, nil, "", "", nil, 1<<20, 100)
	r := chi.NewRouter()
	r.Post("/local-exports/authorize", h.AuthorizeLocalExport)
	r.Post("/local-exports/{id}/complete", h.CompleteLocalExport)
	r.Post("/local-exports/{id}/release", h.ReleaseLocalExport)
	return r, st, lic
}

func doJSON(t *testing.T, h http.Handler, method, path, contentType, idem, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", w.Body.String(), err)
	}
	return body.Code
}

func TestLocalExportHandlersLifecycle(t *testing.T) {
	h, st, lic := newLocalExportRouter(t)

	w := doJSON(t, h, http.MethodPost, "/local-exports/authorize", "application/json", "hdr-idem",
		`{"key":"HW-1","idempotency_key":"body-idem","pages":2,"format":"pdf"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("authorize status=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		GrantID       string `json:"grant_id"`
		ReservationID string `json:"reservation_id"`
		Token         string `json:"token"`
		Pages         int    `json:"pages"`
		Format        string `json:"format"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.GrantID == "" || resp.Token == "" || resp.ReservationID != "res-api" || resp.Pages != 2 || resp.Format != "pdf" {
		t.Fatalf("unexpected authorize response: %+v", resp)
	}
	g := st.grants[resp.GrantID]
	if g == nil || g.IdempotencyKey != "hdr-idem" || lic.reserves != 1 {
		t.Fatalf("header idempotency not applied: %+v reserves=%d", g, lic.reserves)
	}

	w = doJSON(t, h, http.MethodPost, "/local-exports/"+resp.GrantID+"/complete", "application/json", "", `{"token":"bad"}`)
	if w.Code != http.StatusForbidden || errorCode(t, w) != "GRANT_TOKEN_INVALID" {
		t.Fatalf("bad token status=%d body=%s", w.Code, w.Body.String())
	}

	w = doJSON(t, h, http.MethodPost, "/local-exports/"+resp.GrantID+"/complete", "application/json", "", `{"token":"`+resp.Token+`"}`)
	if w.Code != http.StatusOK || lic.commits != 1 || g.Status != domain.LocalGrantCommitted {
		t.Fatalf("complete status=%d commits=%d grant=%+v", w.Code, lic.commits, g)
	}

	w = doJSON(t, h, http.MethodPost, "/local-exports/"+resp.GrantID+"/release", "text/plain", "", resp.Token)
	if w.Code != http.StatusConflict || errorCode(t, w) != "GRANT_CONFLICT" || len(lic.releases) != 0 {
		t.Fatalf("release committed status=%d body=%s releases=%v", w.Code, w.Body.String(), lic.releases)
	}
}

func TestLocalExportHandlersReleaseAndErrors(t *testing.T) {
	h, st, lic := newLocalExportRouter(t)

	w := doJSON(t, h, http.MethodPost, "/local-exports/authorize", "application/json", "",
		`{"key":"HW-1","idempotency_key":"idem-1","pages":1}`)
	if w.Code != http.StatusOK {
		t.Fatalf("authorize status=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		GrantID string `json:"grant_id"`
		Token   string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}

	w = doJSON(t, h, http.MethodPost, "/local-exports/"+resp.GrantID+"/release", "text/plain; charset=utf-8", "", resp.Token+"\n")
	if w.Code != http.StatusOK || len(lic.releases) != 1 || !strings.HasPrefix(lic.releases[0], "res-api:") {
		t.Fatalf("release text status=%d body=%s releases=%v", w.Code, w.Body.String(), lic.releases)
	}
	if st.grants[resp.GrantID].Status != domain.LocalGrantReleased {
		t.Fatalf("grant status = %s", st.grants[resp.GrantID].Status)
	}

	w = doJSON(t, h, http.MethodPost, "/local-exports/authorize", "application/json", "",
		`{"key":"HW-1","idempotency_key":"idem-2","pages":1}`)
	if w.Code != http.StatusOK {
		t.Fatalf("authorize2 status=%d body=%s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	w = doJSON(t, h, http.MethodPost, "/local-exports/"+resp.GrantID+"/release", "application/json", "",
		`{"token":"`+resp.Token+`","reason":"user canceled"}`)
	if w.Code != http.StatusOK || len(lic.releases) != 2 || !strings.HasSuffix(lic.releases[1], ":user canceled") {
		t.Fatalf("release json status=%d body=%s releases=%v", w.Code, w.Body.String(), lic.releases)
	}

	cases := []struct {
		name   string
		method string
		path   string
		body   string
		code   int
		err    string
	}{
		{"malformed authorize", http.MethodPost, "/local-exports/authorize", `{`, http.StatusBadRequest, "INVALID_BODY"},
		{"missing idem", http.MethodPost, "/local-exports/authorize", `{"key":"HW-1","pages":1}`, http.StatusBadRequest, "INVALID_BODY"},
		{"empty key", http.MethodPost, "/local-exports/authorize", `{"idempotency_key":"i","pages":1}`, http.StatusBadRequest, "INVALID_KEY"},
		{"bad format", http.MethodPost, "/local-exports/authorize", `{"key":"k","idempotency_key":"i","pages":1,"format":"x"}`, http.StatusBadRequest, "INVALID_FORMAT"},
		{"missing grant complete", http.MethodPost, "/local-exports/nope/complete", `{"token":"t"}`, http.StatusNotFound, "GRANT_NOT_FOUND"},
		{"malformed complete", http.MethodPost, "/local-exports/nope/complete", `{`, http.StatusBadRequest, "INVALID_BODY"},
		{"malformed release", http.MethodPost, "/local-exports/nope/release", `{`, http.StatusBadRequest, "INVALID_BODY"},
	}
	for _, tc := range cases {
		w := doJSON(t, h, tc.method, tc.path, "application/json", "", tc.body)
		if w.Code != tc.code || errorCode(t, w) != tc.err {
			t.Fatalf("%s: status=%d body=%s", tc.name, w.Code, w.Body.String())
		}
	}

	w = doJSON(t, h, http.MethodPost, "/local-exports/authorize", "application/json", "",
		`{"key":"HW-1","idempotency_key":"idem-exp","pages":1}`)
	if w.Code != http.StatusOK {
		t.Fatalf("authorize expired status=%d body=%s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	st.grants[resp.GrantID].ExpiresAt = time.Now().UTC().Add(-time.Minute)
	w = doJSON(t, h, http.MethodPost, "/local-exports/"+resp.GrantID+"/complete", "application/json", "", `{"token":"`+resp.Token+`"}`)
	if w.Code != http.StatusGone || errorCode(t, w) != "GRANT_EXPIRED" {
		t.Fatalf("expired complete status=%d body=%s", w.Code, w.Body.String())
	}
}
