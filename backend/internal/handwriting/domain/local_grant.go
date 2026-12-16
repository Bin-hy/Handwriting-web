package domain

import "time"

type LocalGrantStatus string

const (
	LocalGrantAuthorized LocalGrantStatus = "authorized"
	LocalGrantCommitted  LocalGrantStatus = "committed"
	LocalGrantReleased   LocalGrantStatus = "released"
	LocalGrantFallback   LocalGrantStatus = "fallback"
	LocalGrantExpired    LocalGrantStatus = "expired"
)

type LocalExportGrant struct {
	ID             string
	ProductID      string
	ReservationID  string
	JobID          string
	KeyPrefix      string
	KeyHash        string
	IdempotencyKey string
	Pages          int
	Format         string
	TokenHash      string
	Status         LocalGrantStatus
	ExpiresAt      time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	RemainingUses  *int64
}
