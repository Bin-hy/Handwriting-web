package admin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/platform/id"
)

// EnsureBootstrap creates the initial super admin when no account with the
// configured username exists. It returns true when a new account was created.
func EnsureBootstrap(ctx context.Context, store AdminStore, username, password string) (bool, error) {
	if username == "" || password == "" {
		return false, nil
	}
	_, err := store.GetAdminByUsername(ctx, username)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("lookup bootstrap admin: %w", err)
	}
	hash, err := HashPassword(password)
	if err != nil {
		return false, fmt.Errorf("hash bootstrap password: %w", err)
	}
	now := time.Now().UTC()
	if err := store.CreateAdmin(ctx, &domain.AdminUser{
		ID: id.New(), Username: username, PasswordHash: hash,
		Role: domain.RoleSuperAdmin, Status: "active", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return false, fmt.Errorf("create bootstrap admin: %w", err)
	}
	return true, nil
}
