package reconcile

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
)

type Store interface {
	ListStuckJobs(ctx context.Context, olderThan time.Time) ([]*domain.ExportJob, error)
	FailJob(ctx context.Context, id, code, message string, at time.Time) error
	AppendEvent(ctx context.Context, jobID, status, message string, at time.Time) error
	ListExpiredAssets(ctx context.Context, before time.Time, limit int) ([]*domain.Asset, error)
	DeleteAsset(ctx context.Context, id string) error
	ListStuckImports(ctx context.Context, olderThan time.Time) ([]*domain.ImportJob, error)
	FailImport(ctx context.Context, id, code, message string, at time.Time) error
	ListExpiredImports(ctx context.Context, now time.Time) ([]*domain.ImportJob, error)
	PurgeImportPages(ctx context.Context, id string) error
}

type License interface {
	Release(ctx context.Context, reservationID, reason string) error
}

type ImportJobs interface {
	RequeueImport(ctx context.Context, id string) (int, error)
}

type Objects interface {
	Delete(ctx context.Context, key string) error
}

type LocalGrants interface {
	ReleaseExpiredLocalGrants(ctx context.Context) error
}

type Runner struct {
	store         Store
	license       License
	imports       ImportJobs
	objects       Objects
	localGrants   LocalGrants
	log           *slog.Logger
	stuckAfter    time.Duration
	jobInterval   time.Duration
	assetInterval time.Duration
	now           func() time.Time
}

func New(st Store, license License, imports ImportJobs, objects Objects, localGrants LocalGrants, log *slog.Logger) *Runner {
	return &Runner{
		store: st, license: license, imports: imports, objects: objects, localGrants: localGrants, log: log,
		stuckAfter: 45 * time.Minute, jobInterval: 5 * time.Minute, assetInterval: time.Hour,
		now: func() time.Time { return time.Now().UTC() },
	}
}

func (r *Runner) Run(ctx context.Context) {
	jobTicker := time.NewTicker(r.jobInterval)
	assetTicker := time.NewTicker(r.assetInterval)
	defer jobTicker.Stop()
	defer assetTicker.Stop()

	r.sweepStuck(ctx)
	r.sweepStuckImports(ctx)
	r.sweepAssets(ctx)
	r.sweepExpiredImports(ctx)
	r.sweepExpiredLocalGrants(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-jobTicker.C:
			r.sweepStuck(ctx)
			r.sweepStuckImports(ctx)
			r.sweepExpiredImports(ctx)
			r.sweepExpiredLocalGrants(ctx)
		case <-assetTicker.C:
			r.sweepAssets(ctx)
		}
	}
}

func (r *Runner) sweepExpiredLocalGrants(ctx context.Context) {
	if r.localGrants == nil {
		return
	}
	if err := r.localGrants.ReleaseExpiredLocalGrants(ctx); err != nil {
		r.log.Error("reconcile expired local grants", "error", err)
	}
}

func (r *Runner) sweepStuck(ctx context.Context) {
	cutoff := r.now().Add(-r.stuckAfter)
	jobs, err := r.store.ListStuckJobs(ctx, cutoff)
	if err != nil {
		r.log.Error("reconcile stuck jobs", "error", err)
		return
	}
	for _, j := range jobs {
		now := r.now()
		if err := r.store.FailJob(ctx, j.ID, "STUCK", "job timed out", now); err != nil {
			r.log.Error("fail stuck job", "job_id", j.ID, "error", err)
			continue
		}
		if err := r.license.Release(ctx, j.ReservationID, "job timed out"); err != nil {
			r.log.Error("release stuck job reservation", "job_id", j.ID, "error", err)
		}
		_ = r.store.AppendEvent(ctx, j.ID, string(domain.JobFailed), "job timed out", now)
		r.log.Warn("stuck job marked failed", "job_id", j.ID)
	}
}

func (r *Runner) sweepStuckImports(ctx context.Context) {
	cutoff := r.now().Add(-r.stuckAfter)
	jobs, err := r.store.ListStuckImports(ctx, cutoff)
	if err != nil {
		r.log.Error("reconcile stuck imports", "error", err)
		return
	}
	for _, j := range jobs {
		if j.Attempts == 0 {
			if _, err := r.imports.RequeueImport(ctx, j.ID); err == nil {
				r.log.Warn("stuck import requeued", "job_id", j.ID)
				continue
			}
		}
		now := r.now()
		if err := r.store.FailImport(ctx, j.ID, "STUCK", "import timed out", now); err != nil {
			r.log.Error("fail stuck import", "job_id", j.ID, "error", err)
			continue
		}
		_ = r.objects.Delete(ctx, j.InputObjectKey)
		r.log.Warn("stuck import marked failed", "job_id", j.ID)
	}
}

func (r *Runner) sweepExpiredImports(ctx context.Context) {
	jobs, err := r.store.ListExpiredImports(ctx, r.now())
	if err != nil {
		r.log.Error("reconcile expired imports", "error", err)
		return
	}
	for _, j := range jobs {
		var pages []domain.ImportPage
		if len(j.PagesJSON) > 0 {
			if err := json.Unmarshal(j.PagesJSON, &pages); err != nil {
				r.log.Error("parse expired import pages", "job_id", j.ID, "error", err)
				continue
			}
		}
		ok := true
		for _, page := range pages {
			if err := r.objects.Delete(ctx, page.ObjectKey); err != nil {
				r.log.Error("delete expired import page", "job_id", j.ID, "key", page.ObjectKey, "error", err)
				ok = false
			}
		}
		if !ok {
			continue
		}
		if err := r.store.PurgeImportPages(ctx, j.ID); err != nil {
			r.log.Error("purge expired import", "job_id", j.ID, "error", err)
		}
	}
}

func (r *Runner) sweepAssets(ctx context.Context) {
	assets, err := r.store.ListExpiredAssets(ctx, r.now(), 200)
	if err != nil {
		r.log.Error("reconcile assets", "error", err)
		return
	}
	for _, a := range assets {
		if err := r.objects.Delete(ctx, a.ObjectKey); err != nil {
			r.log.Error("delete expired asset object", "asset_id", a.ID, "error", err)
			continue
		}
		if err := r.store.DeleteAsset(ctx, a.ID); err != nil {
			r.log.Error("delete expired asset row", "asset_id", a.ID, "error", err)
		}
	}
}
