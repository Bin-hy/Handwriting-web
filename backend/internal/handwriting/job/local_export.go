package job

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"handwriting/web/backend/internal/handwriting/domain"
	licensesvc "handwriting/web/backend/internal/license/service"
	"handwriting/web/backend/internal/platform/id"
)

const defaultLocalGrantTTL = 30 * time.Minute

var (
	ErrGrantNotFound       = errors.New("local export grant not found")
	ErrGrantExpired        = errors.New("local export grant expired")
	ErrGrantTokenInvalid   = errors.New("local export grant token invalid")
	ErrGrantConflict       = errors.New("local export grant conflict")
	ErrInvalidLocalRequest = errors.New("invalid local export request")
)

type LocalGrantStore interface {
	GetLocalGrantByID(ctx context.Context, productID, id string) (*domain.LocalExportGrant, error)
	GetLocalGrantByIdempotency(ctx context.Context, productID, idempotencyKey string) (*domain.LocalExportGrant, error)
	CreateLocalGrant(ctx context.Context, g *domain.LocalExportGrant) error
	UpdateLocalGrantStatus(ctx context.Context, productID, id string, status domain.LocalGrantStatus, at time.Time) error
	ListExpiredLocalGrants(ctx context.Context, now time.Time, limit int) ([]*domain.LocalExportGrant, error)
}

type LocalAuthorizeRequest struct {
	Key            string `json:"key"`
	IdempotencyKey string `json:"idempotency_key"`
	Pages          int    `json:"pages"`
	Format         string `json:"format"`
	IP             string `json:"-"`
	UserAgent      string `json:"-"`
}

func hashKey(key string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(key)))
	return hex.EncodeToString(sum[:])
}

func signLocalGrantToken(secret, grantID string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("local-grant:" + grantID))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func hashLocalGrantToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func verifyLocalGrantToken(g *domain.LocalExportGrant, token string) bool {
	if token == "" {
		return false
	}
	expected := hashLocalGrantToken(token)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(g.TokenHash)) == 1
}

func (s *Service) AuthorizeLocalExport(ctx context.Context, req LocalAuthorizeRequest) (*domain.LocalExportGrant, string, error) {
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		return nil, "", fmt.Errorf("%w: idempotency_key is required", ErrInvalidLocalRequest)
	}
	if req.Pages <= 0 || req.Pages > s.maxPages {
		return nil, "", fmt.Errorf("%w: pages must be between 1 and %d", licensesvc.ErrInvalidPages, s.maxPages)
	}
	format := req.Format
	if format == "" {
		format = "pdf"
	}
	if format != "pdf" && format != "png_zip" {
		return nil, "", ErrInvalidFormat
	}
	if strings.TrimSpace(req.Key) == "" {
		return nil, "", licensesvc.ErrInvalidKeyFormat
	}

	existing, err := s.store.GetLocalGrantByIdempotency(ctx, s.productID, req.IdempotencyKey)
	if err == nil {
		if existing.KeyHash != hashKey(req.Key) || existing.Pages != req.Pages || existing.Format != format {
			return nil, "", licensesvc.ErrIdempotencyConflict
		}
		switch existing.Status {
		case domain.LocalGrantReleased, domain.LocalGrantExpired:
			return nil, "", ErrGrantConflict
		}
		if existing.Status == domain.LocalGrantAuthorized && !s.now().Before(existing.ExpiresAt) {
			return nil, "", ErrGrantExpired
		}
		return existing, signLocalGrantToken(s.tokenSecret, existing.ID), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, "", fmt.Errorf("find existing local grant: %w", err)
	}

	now := s.now()
	grantID := id.New()
	jobID := id.New()
	reservation, err := s.license.Reserve(ctx, req.Key, jobID, req.IdempotencyKey, req.Pages, req.IP, req.UserAgent)
	if err != nil {
		return nil, "", err
	}
	expiresAt := reservation.ReservationExpiresAt
	if expiresAt.IsZero() {
		expiresAt = now.Add(defaultLocalGrantTTL)
	}
	g := &domain.LocalExportGrant{
		ID:             grantID,
		ProductID:      s.productID,
		ReservationID:  reservation.ReservationID,
		JobID:          jobID,
		KeyPrefix:      reservation.KeyPrefix,
		KeyHash:        hashKey(req.Key),
		IdempotencyKey: req.IdempotencyKey,
		Pages:          req.Pages,
		Format:         format,
		TokenHash:      hashLocalGrantToken(signLocalGrantToken(s.tokenSecret, grantID)),
		Status:         domain.LocalGrantAuthorized,
		ExpiresAt:      expiresAt,
		CreatedAt:      now,
		UpdatedAt:      now,
		RemainingUses:  reservation.RemainingUses,
	}
	if err := s.store.CreateLocalGrant(ctx, g); err != nil {
		_ = s.license.Release(ctx, reservation.ReservationID, "create local grant failed")
		return nil, "", fmt.Errorf("create local grant: %w", err)
	}
	return g, signLocalGrantToken(s.tokenSecret, grantID), nil
}

func (s *Service) CompleteLocalExport(ctx context.Context, grantID, token string) error {
	g, err := s.store.GetLocalGrantByID(ctx, s.productID, grantID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGrantNotFound
	}
	if err != nil {
		return fmt.Errorf("get local grant: %w", err)
	}
	if !verifyLocalGrantToken(g, token) {
		return ErrGrantTokenInvalid
	}
	switch g.Status {
	case domain.LocalGrantCommitted:
		return nil
	case domain.LocalGrantReleased, domain.LocalGrantExpired, domain.LocalGrantFallback:
		return ErrGrantConflict
	case domain.LocalGrantAuthorized:
	default:
		return ErrGrantConflict
	}
	now := s.now()
	if !now.Before(g.ExpiresAt) {
		return ErrGrantExpired
	}
	if err := s.license.Commit(ctx, g.ReservationID); err != nil {
		if errors.Is(err, licensesvc.ErrReservationReleased) {
			_ = s.store.UpdateLocalGrantStatus(ctx, s.productID, g.ID, domain.LocalGrantReleased, now)
			return ErrGrantConflict
		}
		return fmt.Errorf("commit license: %w", err)
	}
	if err := s.store.UpdateLocalGrantStatus(ctx, s.productID, g.ID, domain.LocalGrantCommitted, now); err != nil {
		return fmt.Errorf("mark local grant committed: %w", err)
	}
	return nil
}

func (s *Service) ReleaseLocalExport(ctx context.Context, grantID, token, reason string) error {
	g, err := s.store.GetLocalGrantByID(ctx, s.productID, grantID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGrantNotFound
	}
	if err != nil {
		return fmt.Errorf("get local grant: %w", err)
	}
	if !verifyLocalGrantToken(g, token) {
		return ErrGrantTokenInvalid
	}
	switch g.Status {
	case domain.LocalGrantCommitted, domain.LocalGrantFallback:
		return ErrGrantConflict
	case domain.LocalGrantReleased, domain.LocalGrantExpired:
		return nil
	}
	if reason == "" {
		reason = "client released"
	}
	if err := s.license.Release(ctx, g.ReservationID, reason); err != nil {
		return fmt.Errorf("release license: %w", err)
	}
	now := s.now()
	if err := s.store.UpdateLocalGrantStatus(ctx, s.productID, g.ID, domain.LocalGrantReleased, now); err != nil {
		return fmt.Errorf("mark local grant released: %w", err)
	}
	return nil
}

func (s *Service) ReleaseExpiredLocalGrants(ctx context.Context) error {
	now := s.now()
	grants, err := s.store.ListExpiredLocalGrants(ctx, now, 100)
	if err != nil {
		return fmt.Errorf("list expired local grants: %w", err)
	}
	var errs []error
	for _, g := range grants {
		if err := s.license.Release(ctx, g.ReservationID, "local grant expired"); err != nil {
			errs = append(errs, fmt.Errorf("release expired grant %s: %w", g.ID, err))
			continue
		}
		if err := s.store.UpdateLocalGrantStatus(ctx, s.productID, g.ID, domain.LocalGrantExpired, now); err != nil {
			errs = append(errs, fmt.Errorf("mark expired grant %s: %w", g.ID, err))
		}
	}
	return errors.Join(errs...)
}
