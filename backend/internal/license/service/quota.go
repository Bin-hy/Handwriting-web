package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/platform/crypto"
	"handwriting/web/backend/internal/platform/id"
)

const defaultReservationTTL = 30 * time.Minute

var cst = time.FixedZone("CST", 8*3600)

type QuotaService struct {
	db             *sql.DB
	store          QuotaStore
	hasher         *crypto.Hasher
	now            func() time.Time
	reservationTTL time.Duration
}

func NewQuotaService(db *sql.DB, store QuotaStore, hasher *crypto.Hasher) *QuotaService {
	return &QuotaService{
		db:             db,
		store:          store,
		hasher:         hasher,
		now:            func() time.Time { return time.Now().UTC() },
		reservationTTL: defaultReservationTTL,
	}
}

type ReserveRequest struct {
	ProductID      string
	ProductPrefix  string
	Key            string
	JobID          string
	IdempotencyKey string
	Pages          int
	ClientIP       string
	UserAgent      string
}

type ReserveResult struct {
	ReservationID        string
	KeyPrefix            string
	RemainingUses        *int64
	ExpiresAt            *time.Time
	ReservationExpiresAt time.Time
}

type quotaPlan struct {
	newRemaining *int64
	newStatus    domain.KeyStatus
}

func planReservation(key *domain.LicenseKey, pages int, now time.Time) (quotaPlan, error) {
	if key.Status == domain.KeyStatusRevoked {
		return quotaPlan{}, ErrKeyRevoked
	}
	if key.ExpiresAt != nil && !now.Before(*key.ExpiresAt) {
		return quotaPlan{}, ErrKeyExpired
	}
	if key.Status == domain.KeyStatusExhausted || (key.RemainingUses != nil && *key.RemainingUses <= 0) {
		return quotaPlan{}, ErrKeyExhausted
	}
	if pages <= 0 {
		return quotaPlan{}, ErrInvalidPages
	}
	if pages > key.MaxPagesPerJob {
		return quotaPlan{}, ErrPageLimit
	}
	if key.ActiveReservationID != nil && *key.ActiveReservationID != "" {
		return quotaPlan{}, ErrKeyBusy
	}

	plan := quotaPlan{newStatus: domain.KeyStatusActive}
	if key.RemainingUses != nil {
		v := *key.RemainingUses - 1
		plan.newRemaining = &v
		if v <= 0 {
			plan.newStatus = domain.KeyStatusExhausted
		}
	}
	return plan, nil
}

func (s *QuotaService) Reserve(ctx context.Context, req ReserveRequest) (*ReserveResult, error) {
	key, err := domain.Parse(req.Key, req.ProductPrefix)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidKeyFormat, err)
	}
	if req.JobID == "" || req.IdempotencyKey == "" {
		return nil, fmt.Errorf("job_id and idempotency_key are required")
	}

	hash := s.hasher.Hash(key.Normalized)
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin reserve tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	locked, err := s.store.FindKeyForUpdate(ctx, tx, req.ProductID, hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrKeyNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find key: %w", err)
	}

	existing, err := s.store.FindReservationByIdempotency(ctx, tx, req.ProductID, req.IdempotencyKey)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("find reservation: %w", err)
	}
	if err == nil {
		if existing.KeyID != locked.ID || existing.JobID != req.JobID {
			return nil, ErrIdempotencyConflict
		}
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("commit idempotent reserve: %w", err)
		}
		committed = true
		return &ReserveResult{
			ReservationID:        existing.ID,
			KeyPrefix:            locked.KeyPrefix,
			RemainingUses:        locked.RemainingUses,
			ExpiresAt:            locked.ExpiresAt,
			ReservationExpiresAt: existing.ExpiresAt,
		}, nil
	}

	plan, err := planReservation(locked, req.Pages, now)
	if err != nil {
		return nil, err
	}

	exports, pages, err := s.store.AddDailyUsage(ctx, tx, locked.ID, now.In(cst), 1, req.Pages)
	if err != nil {
		return nil, fmt.Errorf("add daily usage: %w", err)
	}
	if exports > locked.DailyExportCap {
		return nil, ErrDailyExportLimit
	}
	if pages > locked.DailyPageCap {
		return nil, ErrDailyPageLimit
	}

	reservationID := id.New()
	reservation := &domain.Reservation{
		ID:             reservationID,
		ProductID:      req.ProductID,
		KeyID:          locked.ID,
		JobID:          req.JobID,
		IdempotencyKey: req.IdempotencyKey,
		Pages:          req.Pages,
		Status:         domain.ReservationReserved,
		ExpiresAt:      now.Add(s.reservationTTL),
		CreatedAt:      now,
	}
	if err := s.store.InsertReservation(ctx, tx, reservation); err != nil {
		return nil, fmt.Errorf("insert reservation: %w", err)
	}
	if err := s.store.SaveKeyReservation(ctx, tx, locked.ID, &reservationID, plan.newRemaining, plan.newStatus); err != nil {
		return nil, fmt.Errorf("save key reservation: %w", err)
	}
	if err := s.store.InsertRedemption(ctx, tx, &domain.Redemption{
		ID:            id.New(),
		ProductID:     req.ProductID,
		KeyID:         locked.ID,
		ReservationID: reservationID,
		JobID:         req.JobID,
		IP:            req.ClientIP,
		UserAgent:     truncate(req.UserAgent, 512),
		Pages:         req.Pages,
		Status:        domain.RedemptionReserved,
		CreatedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		return nil, fmt.Errorf("insert redemption: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit reserve: %w", err)
	}
	committed = true

	return &ReserveResult{
		ReservationID:        reservationID,
		KeyPrefix:            locked.KeyPrefix,
		RemainingUses:        plan.newRemaining,
		ExpiresAt:            locked.ExpiresAt,
		ReservationExpiresAt: reservation.ExpiresAt,
	}, nil
}

func (s *QuotaService) Commit(ctx context.Context, productID, reservationID string) error {
	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin commit tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	r, err := s.store.GetReservationForUpdate(ctx, tx, reservationID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrReservationNotFound
	}
	if err != nil {
		return fmt.Errorf("find reservation: %w", err)
	}
	if r.ProductID != productID {
		return ErrReservationNotFound
	}
	switch r.Status {
	case domain.ReservationCommitted:
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit noop: %w", err)
		}
		committed = true
		return nil
	case domain.ReservationReleased:
		return ErrReservationReleased
	}

	if err := s.store.CommitReservation(ctx, tx, reservationID, now); err != nil {
		return fmt.Errorf("commit reservation: %w", err)
	}
	if err := s.store.ClearKeyReservation(ctx, tx, r.KeyID); err != nil {
		return fmt.Errorf("clear key reservation: %w", err)
	}
	if err := s.store.SetRedemptionStatusByJob(ctx, tx, r.JobID, domain.RedemptionSuccess, nil); err != nil {
		return fmt.Errorf("update redemption: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	committed = true
	return nil
}

func (s *QuotaService) Release(ctx context.Context, productID, reservationID, reason string) error {
	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin release tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	r, err := s.store.GetReservationForUpdate(ctx, tx, reservationID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrReservationNotFound
	}
	if err != nil {
		return fmt.Errorf("find reservation: %w", err)
	}
	if r.ProductID != productID {
		return ErrReservationNotFound
	}
	if r.Status == domain.ReservationCommitted || r.Status == domain.ReservationReleased {
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit noop: %w", err)
		}
		committed = true
		return nil
	}

	key, err := s.store.GetKeyForUpdateByID(ctx, tx, r.KeyID)
	if err != nil {
		return fmt.Errorf("find key: %w", err)
	}

	var remaining *int64
	if key.RemainingUses != nil {
		v := *key.RemainingUses + 1
		remaining = &v
	}
	status := domain.KeyStatusActive
	switch {
	case key.Status == domain.KeyStatusRevoked:
		status = domain.KeyStatusRevoked
	case key.ExpiresAt != nil && !now.Before(*key.ExpiresAt):
		status = domain.KeyStatusExpired
	}

	if _, _, err := s.store.AddDailyUsage(ctx, tx, key.ID, now.In(cst), -1, -r.Pages); err != nil {
		return fmt.Errorf("restore daily usage: %w", err)
	}
	if err := s.store.RestoreKeyQuota(ctx, tx, key.ID, remaining, status); err != nil {
		return fmt.Errorf("restore key quota: %w", err)
	}
	if err := s.store.ReleaseReservation(ctx, tx, reservationID, now, reason); err != nil {
		return fmt.Errorf("release reservation: %w", err)
	}
	code := "RELEASED"
	if err := s.store.SetRedemptionStatusByJob(ctx, tx, r.JobID, domain.RedemptionFailed, &code); err != nil {
		return fmt.Errorf("update redemption: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	committed = true
	return nil
}

func (s *QuotaService) Validate(ctx context.Context, productID, productPrefix, rawKey string, pages int) (*Entitlement, error) {
	key, err := domain.Parse(rawKey, productPrefix)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidKeyFormat, err)
	}
	hash := s.hasher.Hash(key.Normalized)
	record, err := s.store.FindKeyByHash(ctx, productID, hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrKeyNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find key: %w", err)
	}
	return entitlementFor(record, pages, s.now()), nil
}

func (s *QuotaService) GetEntitlement(ctx context.Context, productID, productPrefix, rawKey string) (*Entitlement, error) {
	key, err := domain.Parse(rawKey, productPrefix)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidKeyFormat, err)
	}
	hash := s.hasher.Hash(key.Normalized)
	record, err := s.store.FindKeyByHash(ctx, productID, hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrKeyNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find key: %w", err)
	}
	ent := entitlementFor(record, 0, s.now())
	exports, pages, err := s.store.GetDailyUsage(ctx, record.ID, s.now().In(cst))
	if err != nil {
		return nil, fmt.Errorf("daily usage: %w", err)
	}
	ent.DailyExportsUsed = exports
	ent.DailyPagesUsed = pages
	return ent, nil
}

func entitlementFor(key *domain.LicenseKey, pages int, now time.Time) *Entitlement {
	ent := &Entitlement{
		Valid:         true,
		Status:        key.Status,
		RemainingUses: key.RemainingUses,
		ExpiresAt:     key.ExpiresAt,
	}
	switch {
	case key.Status == domain.KeyStatusRevoked:
		ent.Valid, ent.Reason = false, "KEY_REVOKED"
	case key.ExpiresAt != nil && !now.Before(*key.ExpiresAt):
		ent.Valid, ent.Reason = false, "KEY_EXPIRED"
	case key.Status == domain.KeyStatusExhausted || (key.RemainingUses != nil && *key.RemainingUses <= 0):
		ent.Valid, ent.Reason = false, "KEY_EXHAUSTED"
	case pages > 0 && pages > key.MaxPagesPerJob:
		ent.Valid, ent.Reason = false, "PAGE_LIMIT"
	}
	return ent
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
