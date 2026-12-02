package service

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"handwriting/web/backend/internal/license/domain"
)

var (
	ErrInvalidKeyFormat    = errors.New("invalid key format")
	ErrInvalidPages        = errors.New("invalid page count")
	ErrKeyNotFound         = errors.New("key not found")
	ErrKeyRevoked          = errors.New("key revoked")
	ErrKeyExpired          = errors.New("key expired")
	ErrKeyExhausted        = errors.New("key exhausted")
	ErrKeyBusy             = errors.New("key busy")
	ErrPageLimit           = errors.New("page limit exceeded")
	ErrDailyExportLimit    = errors.New("daily export limit exceeded")
	ErrDailyPageLimit      = errors.New("daily page limit exceeded")
	ErrIdempotencyConflict = errors.New("idempotency conflict")
	ErrReservationNotFound = errors.New("reservation not found")
	ErrReservationReleased = errors.New("reservation already released")
)

type QuotaStore interface {
	FindKeyForUpdate(ctx context.Context, tx *sql.Tx, productID string, keyHash []byte) (*domain.LicenseKey, error)
	FindKeyByHash(ctx context.Context, productID string, keyHash []byte) (*domain.LicenseKey, error)
	GetKeyForUpdateByID(ctx context.Context, tx *sql.Tx, keyID string) (*domain.LicenseKey, error)

	FindReservationByIdempotency(ctx context.Context, tx *sql.Tx, productID, idempotencyKey string) (*domain.Reservation, error)
	GetReservationForUpdate(ctx context.Context, tx *sql.Tx, reservationID string) (*domain.Reservation, error)
	InsertReservation(ctx context.Context, tx *sql.Tx, r *domain.Reservation) error
	CommitReservation(ctx context.Context, tx *sql.Tx, reservationID string, at time.Time) error
	ReleaseReservation(ctx context.Context, tx *sql.Tx, reservationID string, at time.Time, reason string) error

	SaveKeyReservation(ctx context.Context, tx *sql.Tx, keyID string, reservationID *string, remaining *int64, status domain.KeyStatus) error
	ClearKeyReservation(ctx context.Context, tx *sql.Tx, keyID string) error
	RestoreKeyQuota(ctx context.Context, tx *sql.Tx, keyID string, remaining *int64, status domain.KeyStatus) error

	AddDailyUsage(ctx context.Context, tx *sql.Tx, keyID string, day time.Time, exportsDelta, pagesDelta int) (int, int, error)
	GetDailyUsage(ctx context.Context, keyID string, day time.Time) (int, int, error)

	InsertRedemption(ctx context.Context, tx *sql.Tx, r *domain.Redemption) error
	SetRedemptionStatusByJob(ctx context.Context, tx *sql.Tx, jobID string, status domain.RedemptionStatus, code *string) error
}

type Entitlement struct {
	Valid            bool             `json:"valid"`
	Reason           string           `json:"reason,omitempty"`
	Status           domain.KeyStatus `json:"status,omitempty"`
	RemainingUses    *int64           `json:"remaining_uses"`
	ExpiresAt        *time.Time       `json:"expires_at"`
	DailyExportsUsed int              `json:"daily_exports_used"`
	DailyPagesUsed   int              `json:"daily_pages_used"`
}
