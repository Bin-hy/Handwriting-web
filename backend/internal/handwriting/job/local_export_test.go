package job

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
	licensesvc "handwriting/web/backend/internal/license/service"
)

func authorizeFixture(t *testing.T) (*Service, *fakeStore, *fakeLicense, *domain.LocalExportGrant, string) {
	t.Helper()
	svc, st, lic, _, _ := newJobFixture()
	g, token, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "HW-AAAA-BBBB-CCCC-DDDD", IdempotencyKey: "idem-local", Pages: 2, Format: "pdf",
	})
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	return svc, st, lic, g, token
}

func TestAuthorizeLocalExport(t *testing.T) {
	svc, st, lic, g, token := authorizeFixture(t)
	if lic.reserves != 1 {
		t.Fatalf("reserves = %d", lic.reserves)
	}
	if g.Status != domain.LocalGrantAuthorized || g.ReservationID != "res-1" || g.KeyPrefix != "HW1234" || g.JobID == "" {
		t.Fatalf("unexpected grant: %+v", g)
	}
	if g.KeyHash != hashKey("HW-AAAA-BBBB-CCCC-DDDD") {
		t.Fatalf("key hash mismatch")
	}
	if token != signLocalGrantToken("test-secret", g.ID) || g.TokenHash != hashLocalGrantToken(token) {
		t.Fatalf("token mismatch")
	}
	if g.RemainingUses == nil || *g.RemainingUses != 1 {
		t.Fatalf("remaining uses = %v", g.RemainingUses)
	}
	if g.ExpiresAt != svc.now().Add(defaultLocalGrantTTL) {
		t.Fatalf("expires at = %v", g.ExpiresAt)
	}
	if st.grants[g.ID] != g {
		t.Fatalf("grant not persisted")
	}
}

func TestAuthorizeLocalExportIdempotent(t *testing.T) {
	svc, st, lic, g, token := authorizeFixture(t)
	g2, token2, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "HW-AAAA-BBBB-CCCC-DDDD", IdempotencyKey: "idem-local", Pages: 2, Format: "pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	if g2.ID != g.ID || token2 != token || lic.reserves != 1 || len(st.grants) != 1 {
		t.Fatalf("not idempotent: id=%s/%s reserves=%d grants=%d", g2.ID, g.ID, lic.reserves, len(st.grants))
	}
}

func TestAuthorizeLocalExportValidation(t *testing.T) {
	svc, _, lic, _, _ := newJobFixture()
	cases := []struct {
		name string
		req  LocalAuthorizeRequest
		want error
	}{
		{"missing idem", LocalAuthorizeRequest{Key: "k", Pages: 1}, ErrInvalidLocalRequest},
		{"invalid pages", LocalAuthorizeRequest{Key: "k", IdempotencyKey: "i", Pages: 0}, licensesvc.ErrInvalidPages},
		{"invalid format", LocalAuthorizeRequest{Key: "k", IdempotencyKey: "i", Pages: 1, Format: "docx"}, ErrInvalidFormat},
		{"missing key", LocalAuthorizeRequest{IdempotencyKey: "i", Pages: 1}, licensesvc.ErrInvalidKeyFormat},
	}
	for _, tc := range cases {
		if _, _, err := svc.AuthorizeLocalExport(context.Background(), tc.req); !errors.Is(err, tc.want) {
			t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if lic.reserves != 0 {
		t.Fatalf("reserves = %d", lic.reserves)
	}

	lic.reserveErr = licensesvc.ErrKeyNotFound
	_, _, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "k", IdempotencyKey: "i2", Pages: 1,
	})
	if !errors.Is(err, licensesvc.ErrKeyNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestAuthorizeLocalExportIdempotencyConflict(t *testing.T) {
	svc, st, lic, g, _ := authorizeFixture(t)
	_, _, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "HW-AAAA-BBBB-CCCC-DDDD", IdempotencyKey: "idem-local", Pages: 3, Format: "pdf",
	})
	if !errors.Is(err, licensesvc.ErrIdempotencyConflict) {
		t.Fatalf("err = %v", err)
	}
	if lic.reserves != 1 {
		t.Fatalf("reserves = %d", lic.reserves)
	}

	g.Status = domain.LocalGrantReleased
	if _, _, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "HW-AAAA-BBBB-CCCC-DDDD", IdempotencyKey: "idem-local", Pages: 2, Format: "pdf",
	}); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("released retry err = %v", err)
	}

	g.Status = domain.LocalGrantAuthorized
	g.ExpiresAt = svc.now().Add(-time.Minute)
	if _, _, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "HW-AAAA-BBBB-CCCC-DDDD", IdempotencyKey: "idem-local", Pages: 2, Format: "pdf",
	}); !errors.Is(err, ErrGrantExpired) {
		t.Fatalf("expired retry err = %v", err)
	}
	_ = st
}

func TestAuthorizeLocalExportStoreFailureReleases(t *testing.T) {
	svc, st, lic, _, _ := newJobFixture()
	st.createLocalGrantErr = errors.New("db down")
	_, _, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "k", IdempotencyKey: "idem-x", Pages: 1,
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if lic.reserves != 1 || len(lic.releases) != 1 || !strings.HasPrefix(lic.releases[0], "res-1:") {
		t.Fatalf("reserves=%d releases=%v", lic.reserves, lic.releases)
	}
}

func TestCompleteLocalExport(t *testing.T) {
	svc, _, lic, g, token := authorizeFixture(t)
	if err := svc.CompleteLocalExport(context.Background(), g.ID, token); err != nil {
		t.Fatal(err)
	}
	if lic.commits != 1 || g.Status != domain.LocalGrantCommitted {
		t.Fatalf("commits=%d status=%s", lic.commits, g.Status)
	}
	if err := svc.CompleteLocalExport(context.Background(), g.ID, token); err != nil {
		t.Fatalf("idempotent complete: %v", err)
	}
	if lic.commits != 1 {
		t.Fatalf("commits = %d", lic.commits)
	}
	if err := svc.CompleteLocalExport(context.Background(), g.ID, "bad"); !errors.Is(err, ErrGrantTokenInvalid) {
		t.Fatalf("bad token err = %v", err)
	}
	if err := svc.CompleteLocalExport(context.Background(), "missing", token); !errors.Is(err, ErrGrantNotFound) {
		t.Fatalf("missing err = %v", err)
	}
}

func TestCompleteLocalExportStateGuards(t *testing.T) {
	svc, _, lic, g, token := authorizeFixture(t)
	g.ExpiresAt = svc.now().Add(-time.Minute)
	if err := svc.CompleteLocalExport(context.Background(), g.ID, token); !errors.Is(err, ErrGrantExpired) {
		t.Fatalf("expired err = %v", err)
	}
	if lic.commits != 0 {
		t.Fatalf("commits = %d", lic.commits)
	}

	g.ExpiresAt = svc.now().Add(time.Minute)
	g.Status = domain.LocalGrantReleased
	if err := svc.CompleteLocalExport(context.Background(), g.ID, token); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("released err = %v", err)
	}
	g.Status = domain.LocalGrantFallback
	if err := svc.CompleteLocalExport(context.Background(), g.ID, token); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("fallback err = %v", err)
	}
	g.Status = domain.LocalGrantExpired
	if err := svc.CompleteLocalExport(context.Background(), g.ID, token); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("expired status err = %v", err)
	}
	if lic.commits != 0 {
		t.Fatalf("commits = %d", lic.commits)
	}
}

func TestCompleteLocalExportReservationReleased(t *testing.T) {
	svc, _, lic, g, token := authorizeFixture(t)
	lic.commitErr = licensesvc.ErrReservationReleased
	if err := svc.CompleteLocalExport(context.Background(), g.ID, token); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("err = %v", err)
	}
	if g.Status != domain.LocalGrantReleased {
		t.Fatalf("status = %s", g.Status)
	}
}

func TestReleaseLocalExport(t *testing.T) {
	svc, _, lic, g, token := authorizeFixture(t)
	if err := svc.ReleaseLocalExport(context.Background(), g.ID, token, "test reason"); err != nil {
		t.Fatal(err)
	}
	if g.Status != domain.LocalGrantReleased || len(lic.releases) != 1 || lic.releases[0] != "res-1:test reason" {
		t.Fatalf("status=%s releases=%v", g.Status, lic.releases)
	}
	if err := svc.ReleaseLocalExport(context.Background(), g.ID, token, ""); err != nil {
		t.Fatalf("idempotent release: %v", err)
	}
	if len(lic.releases) != 1 {
		t.Fatalf("releases = %v", lic.releases)
	}
	if err := svc.ReleaseLocalExport(context.Background(), g.ID, "bad", ""); !errors.Is(err, ErrGrantTokenInvalid) {
		t.Fatalf("bad token err = %v", err)
	}
}

func TestReleaseLocalExportCommittedDoesNotRestore(t *testing.T) {
	svc, _, lic, g, token := authorizeFixture(t)
	if err := svc.CompleteLocalExport(context.Background(), g.ID, token); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReleaseLocalExport(context.Background(), g.ID, token, ""); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("err = %v", err)
	}
	if len(lic.releases) != 0 || g.Status != domain.LocalGrantCommitted {
		t.Fatalf("releases=%v status=%s", lic.releases, g.Status)
	}
}

func TestReleaseLocalExportFallbackDoesNotRestore(t *testing.T) {
	svc, _, lic, g, token := authorizeFixture(t)
	g.Status = domain.LocalGrantFallback
	if err := svc.ReleaseLocalExport(context.Background(), g.ID, token, ""); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("err = %v", err)
	}
	if len(lic.releases) != 0 {
		t.Fatalf("releases = %v", lic.releases)
	}
}

func TestReleaseExpiredLocalGrants(t *testing.T) {
	svc, st, lic, g, token := authorizeFixture(t)
	if svc.CompleteLocalExport(context.Background(), g.ID, token) != nil {
		t.Fatal("complete")
	}
	_ = st
	now := svc.now()
	st.grants = map[string]*domain.LocalExportGrant{
		"g-expired":   {ID: "g-expired", ProductID: "prod-1", ReservationID: "res-expired", Status: domain.LocalGrantAuthorized, ExpiresAt: now.Add(-time.Minute)},
		"g-active":    {ID: "g-active", ProductID: "prod-1", ReservationID: "res-active", Status: domain.LocalGrantAuthorized, ExpiresAt: now.Add(time.Minute)},
		"g-fallback":  {ID: "g-fallback", ProductID: "prod-1", ReservationID: "res-fallback", Status: domain.LocalGrantFallback, ExpiresAt: now.Add(-time.Minute)},
		"g-committed": {ID: "g-committed", ProductID: "prod-1", ReservationID: "res-committed", Status: domain.LocalGrantCommitted, ExpiresAt: now.Add(-time.Minute)},
	}
	if err := svc.ReleaseExpiredLocalGrants(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(lic.releases) != 1 || lic.releases[0] != "res-expired:local grant expired" {
		t.Fatalf("releases = %v", lic.releases)
	}
	if st.grants["g-expired"].Status != domain.LocalGrantExpired {
		t.Fatalf("expired status = %s", st.grants["g-expired"].Status)
	}
	if st.grants["g-active"].Status != domain.LocalGrantAuthorized ||
		st.grants["g-fallback"].Status != domain.LocalGrantFallback ||
		st.grants["g-committed"].Status != domain.LocalGrantCommitted {
		t.Fatalf("unexpected statuses: %+v", st.grants)
	}
}

func TestCreateExportWithGrantReusesReservation(t *testing.T) {
	svc, st, lic, pub, _ := newJobFixture()
	g, token, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "HW-AAAA-BBBB-CCCC-DDDD", IdempotencyKey: "idem-g", Pages: 2, Format: "png_zip",
	})
	if err != nil {
		t.Fatal(err)
	}
	reservesBefore := lic.reserves
	j, err := svc.CreateExport(context.Background(), CreateExportRequest{
		Key: "HW-AAAA-BBBB-CCCC-DDDD", IdempotencyKey: "idem-g", Pages: 2, Format: "png_zip",
		Params: json.RawMessage(`{"text":"x"}`), LocalGrantID: g.ID, LocalGrantToken: token,
	})
	if err != nil {
		t.Fatal(err)
	}
	if lic.reserves != reservesBefore {
		t.Fatalf("reserve called again: %d -> %d", reservesBefore, lic.reserves)
	}
	if j.ID != g.JobID || j.ReservationID != g.ReservationID || j.KeyPrefix != g.KeyPrefix || j.IdempotencyKey != "idem-g" {
		t.Fatalf("job did not reuse grant: %+v grant=%+v", j, g)
	}
	if g.Status != domain.LocalGrantFallback {
		t.Fatalf("grant status = %s", g.Status)
	}
	if len(pub.messages) != 1 || pub.messages[0].JobID != g.JobID || pub.messages[0].Format != "png_zip" {
		t.Fatalf("messages = %+v", pub.messages)
	}
	if len(lic.releases) != 0 || len(st.jobs) != 1 {
		t.Fatalf("releases=%v jobs=%d", lic.releases, len(st.jobs))
	}
}

func TestCreateExportWithGrantValidation(t *testing.T) {
	svc, st, lic, pub, _ := newJobFixture()
	g, token, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "HW-AAAA-BBBB-CCCC-DDDD", IdempotencyKey: "idem-g", Pages: 2, Format: "pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	base := CreateExportRequest{
		Key: "HW-AAAA-BBBB-CCCC-DDDD", IdempotencyKey: "idem-g", Pages: 2, Format: "pdf",
		Params: json.RawMessage(`{}`), LocalGrantID: g.ID, LocalGrantToken: token,
	}
	cases := []struct {
		name   string
		mutate func(r *CreateExportRequest)
		want   error
	}{
		{"bad token", func(r *CreateExportRequest) { r.LocalGrantToken = "bad" }, ErrGrantTokenInvalid},
		{"wrong key", func(r *CreateExportRequest) { r.Key = "another-key" }, ErrGrantConflict},
		{"wrong pages", func(r *CreateExportRequest) { r.Pages = 3 }, ErrGrantConflict},
		{"wrong format", func(r *CreateExportRequest) { r.Format = "png_zip" }, ErrGrantConflict},
		{"wrong idem", func(r *CreateExportRequest) { r.IdempotencyKey = "other-idem" }, ErrGrantConflict},
		{"missing grant", func(r *CreateExportRequest) { r.LocalGrantID = "missing" }, ErrGrantNotFound},
		{"missing token", func(r *CreateExportRequest) { r.LocalGrantToken = "" }, ErrGrantTokenInvalid},
		{"missing grant id", func(r *CreateExportRequest) { r.LocalGrantID = "" }, ErrGrantNotFound},
	}
	for _, tc := range cases {
		req := base
		tc.mutate(&req)
		if _, err := svc.CreateExport(context.Background(), req); !errors.Is(err, tc.want) {
			t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if lic.reserves != 1 || len(st.jobs) != 0 || len(pub.messages) != 0 {
		t.Fatalf("side effects: reserves=%d jobs=%d messages=%d", lic.reserves, len(st.jobs), len(pub.messages))
	}

	g.ExpiresAt = svc.now().Add(-time.Minute)
	if _, err := svc.CreateExport(context.Background(), base); !errors.Is(err, ErrGrantExpired) {
		t.Fatalf("expired err = %v", err)
	}
	g.ExpiresAt = svc.now().Add(time.Minute)
	g.Status = domain.LocalGrantReleased
	if _, err := svc.CreateExport(context.Background(), base); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("released err = %v", err)
	}
	g.Status = domain.LocalGrantCommitted
	if _, err := svc.CreateExport(context.Background(), base); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("committed err = %v", err)
	}
}

func TestCreateExportWithGrantFailureReleases(t *testing.T) {
	svc, st, lic, pub, _ := newJobFixture()
	g, token, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "k", IdempotencyKey: "idem-g", Pages: 1, Format: "pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	pub.err = errors.New("redis down")
	_, err = svc.CreateExport(context.Background(), CreateExportRequest{
		Key: "k", IdempotencyKey: "idem-g", Pages: 1, Format: "pdf",
		Params: json.RawMessage(`{}`), LocalGrantID: g.ID, LocalGrantToken: token,
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if lic.reserves != 1 || len(lic.releases) != 1 || lic.releases[0] != "res-1:enqueue failed" {
		t.Fatalf("reserves=%d releases=%v", lic.reserves, lic.releases)
	}
	if g.Status != domain.LocalGrantReleased {
		t.Fatalf("grant status = %s", g.Status)
	}
	if len(st.jobs) != 1 {
		t.Fatalf("jobs = %d", len(st.jobs))
	}
	for _, j := range st.jobs {
		if j.Status != domain.JobFailed {
			t.Fatalf("job status = %s", j.Status)
		}
	}
}

func TestCreateExportWithGrantCreateJobFailureReleasesGrant(t *testing.T) {
	svc, st, lic, _, _ := newJobFixture()
	g, token, err := svc.AuthorizeLocalExport(context.Background(), LocalAuthorizeRequest{
		Key: "k", IdempotencyKey: "idem-g", Pages: 1, Format: "pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	st.createJobErr = errors.New("db down")
	_, err = svc.CreateExport(context.Background(), CreateExportRequest{
		Key: "k", IdempotencyKey: "idem-g", Pages: 1, Format: "pdf",
		Params: json.RawMessage(`{}`), LocalGrantID: g.ID, LocalGrantToken: token,
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if len(lic.releases) != 1 || lic.releases[0] != "res-1:create job failed" {
		t.Fatalf("releases = %v", lic.releases)
	}
	if g.Status != domain.LocalGrantReleased {
		t.Fatalf("grant status = %s", g.Status)
	}
}
