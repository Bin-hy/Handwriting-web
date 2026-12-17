package reconcile

import (
	"context"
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
}

type License interface {
	Release(ctx context.Context, reservationID, reason string) error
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
	objects       Objects
	localGrants   LocalGrants
	log           *slog.Logger
	stuckAfter    time.Duration
	jobInterval   time.Duration
	assetInterval time.Duration
	now           func() time.Time
}

func New(st Store, license License, objects Objects, localGrants LocalGrants, log *slog.Logger) *Runner {
	return &Runner{
		store: st, license: license, objects: objects, localGrants: localGrants, log: log,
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
	r.sweepAssets(ctx)
	r.sweepExpiredLocalGrants(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-jobTicker.C:
			r.sweepStuck(ctx)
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
