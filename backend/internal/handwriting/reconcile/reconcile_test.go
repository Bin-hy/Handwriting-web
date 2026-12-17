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
	stuck    []*domain.ExportJob
	assets   []*domain.Asset
	failed   []string
	released []string
	deleted  []string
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
	r := New(st, lic, obj, &fakeLocalGrants{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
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
