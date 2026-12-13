package rpc

import (
	"context"
	"time"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/license/service"
)

type Quota interface {
	Validate(ctx context.Context, productID, productPrefix, rawKey string, pages int) (*service.Entitlement, error)
	GetEntitlement(ctx context.Context, productID, productPrefix, rawKey string) (*service.Entitlement, error)
	Reserve(ctx context.Context, req service.ReserveRequest) (*service.ReserveResult, error)
	Commit(ctx context.Context, productID, reservationID string) error
	Release(ctx context.Context, productID, reservationID, reason string) error
}

type ClientStore interface {
	GetServiceClient(ctx context.Context, clientID string) (*domain.ServiceClient, *domain.Product, error)
	TouchServiceClient(ctx context.Context, id string, at time.Time) error
}

type FontManifestStore interface {
	ListPublishedFonts(ctx context.Context) ([]*domain.FontAsset, error)
}
