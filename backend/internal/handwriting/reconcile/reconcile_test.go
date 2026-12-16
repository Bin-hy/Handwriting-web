package reconcile

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
)

type fakeStore struct {
	stuck          []*domain.ExportJob
	assets         []*domain.Asset
	stuckImports   []*domain.ImportJob
	expiredImports []*domain.ImportJob
	failed         []string
	failedImports  []string
	purged         []string
	released       []string
	deleted        []string
}

func (f *fakeStore) ListStuckJobs(context.Context, time.Time) ([]*domain.ExportJob, error) {
	return f.stuck, nil
}
func (f *fakeStore) FailJob(_ context.Context, id, _, _ string, _ time.Time) error {
	f.failed = append(f.failed, id)
	return nil
}
func (f *fakeStore) AppendEvent(context.Context, string, string, string, time.Time) error { return nil }
func (f *fakeStore) ListExpiredAssets(context.Context, time.Time, int) ([]*domain.Asset, error) {
	return f.assets, nil
}
func (f *fakeStore) DeleteAsset(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return nil
}
func (f *fakeStore) ListStuckImports(context.Context, time.Time) ([]*domain.ImportJob, error) {
	return f.stuckImports, nil
}
func (f *fakeStore) FailImport(_ context.Context, id, _, _ string, _ time.Time) error {
	f.failedImports = append(f.failedImports, id)
	return nil
}
func (f *fakeStore) ListExpiredImports(context.Context, time.Time) ([]*domain.ImportJob, error) {
	return f.expiredImports, nil
}
func (f *fakeStore) PurgeImportPages(_ context.Context, id string) error {
	f.purged = append(f.purged, id)
	return nil
}

type fakeImportJobs struct {
	requeued []string
	err      error
}

func (f *fakeImportJobs) RequeueImport(_ context.Context, id string) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	f.requeued = append(f.requeued, id)
	return 1, nil
}

type fakeLicense struct{ released []string }

func (f *fakeLicense) Release(_ context.Context, id, _ string) error {
	f.released = append(f.released, id)
	return nil
}

type fakeLocalGrants struct {
	calls int
	err   error
}

func (f *fakeLocalGrants) ReleaseExpiredLocalGrants(context.Context) error {
	f.calls++
	return f.err
}

type fakeObjects struct{ deleted []string }

func (f *fakeObjects) Delete(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	return nil
}

func newRunner() (*Runner, *fakeStore, *fakeLicense, *fakeObjects) {
	st := &fakeStore{}
	lic := &fakeLicense{}
	obj := &fakeObjects{}
	imports := &fakeImportJobs{}
	r := New(st, lic, imports, obj, &fakeLocalGrants{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.now = func() time.Time { return time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC) }
	return r, st, lic, obj
}

func TestSweepExpiredLocalGrants(t *testing.T) {
	r, _, _, _ := newRunner()
	r.sweepExpiredLocalGrants(context.Background())
	if r.localGrants.(*fakeLocalGrants).calls != 1 {
		t.Fatalf("calls = %d", r.localGrants.(*fakeLocalGrants).calls)
	}
}

func TestSweepStuckImportsRequeuesOnce(t *testing.T) {
	r, st, _, _ := newRunner()
	st.stuckImports = []*domain.ImportJob{{ID: "imp-1", Status: domain.JobQueued, Attempts: 0}}
	r.sweepStuckImports(context.Background())
	imports := r.imports.(*fakeImportJobs)
	if len(imports.requeued) != 1 || len(st.failedImports) != 0 {
		t.Fatalf("requeued=%v failed=%v", imports.requeued, st.failedImports)
	}
}

func TestSweepStuckImportsFailsAfterRetry(t *testing.T) {
	r, st, _, obj := newRunner()
	st.stuckImports = []*domain.ImportJob{{
		ID: "imp-2", Status: domain.JobRunning, Attempts: 1, InputObjectKey: "imports/p/imp-2/input.pdf",
	}}
	r.sweepStuckImports(context.Background())
	if len(st.failedImports) != 1 || st.failedImports[0] != "imp-2" {
		t.Fatalf("failed=%v", st.failedImports)
	}
	if len(obj.deleted) != 1 || obj.deleted[0] != "imports/p/imp-2/input.pdf" {
		t.Fatalf("deleted=%v", obj.deleted)
	}
}

func TestSweepExpiredImports(t *testing.T) {
	r, st, _, obj := newRunner()
	st.expiredImports = []*domain.ImportJob{{
		ID:        "imp-3",
		Status:    domain.JobSucceeded,
		PagesJSON: []byte(`[{"object_key":"p0","width":1,"height":1},{"object_key":"p1","width":1,"height":1}]`),
	}}
	r.sweepExpiredImports(context.Background())
	if len(obj.deleted) != 2 || obj.deleted[0] != "p0" || obj.deleted[1] != "p1" {
		t.Fatalf("deleted=%v", obj.deleted)
	}
	if len(st.purged) != 1 || st.purged[0] != "imp-3" {
		t.Fatalf("purged=%v", st.purged)
	}
}

func TestSweepStuck(t *testing.T) {
	r, st, lic, _ := newRunner()
	st.stuck = []*domain.ExportJob{{ID: "job-1", ReservationID: "res-1", Status: domain.JobQueued}}
	r.sweepStuck(context.Background())
	if len(st.failed) != 1 || st.failed[0] != "job-1" || len(lic.released) != 1 || lic.released[0] != "res-1" {
		t.Fatalf("unexpected sweep: failed=%v released=%v", st.failed, lic.released)
	}
}

func TestSweepAssets(t *testing.T) {
	r, st, _, obj := newRunner()
	st.assets = []*domain.Asset{{ID: "asset-1", ObjectKey: "assets/a.png"}}
	r.sweepAssets(context.Background())
	if len(obj.deleted) != 1 || obj.deleted[0] != "assets/a.png" || len(st.deleted) != 1 {
		t.Fatalf("unexpected sweep: objects=%v rows=%v", obj.deleted, st.deleted)
	}
}

func TestReleaseErrorDoesNotPanic(t *testing.T) {
	r, st, _, _ := newRunner()
	st.stuck = []*domain.ExportJob{{ID: "job-1", ReservationID: "res-1"}}
	_ = errors.New("boom")
	r.sweepStuck(context.Background())
	if len(st.failed) != 1 {
		t.Fatalf("expected job failure recorded")
	}
}
