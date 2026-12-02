package admin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/pquerna/otp/totp"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/platform/crypto"
)

const SessionCookie = "hw_admin_session"

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrLocked             = errors.New("account locked")
	ErrInactive           = errors.New("account disabled")
	ErrInvalidTOTP        = errors.New("invalid totp code")
	ErrTOTPNotConfigured  = errors.New("totp not configured")
)

type AdminStore interface {
	GetAdminByUsername(ctx context.Context, username string) (*domain.AdminUser, error)
	GetAdminByID(ctx context.Context, id string) (*domain.AdminUser, error)
	CreateAdmin(ctx context.Context, a *domain.AdminUser) error
	UpdateAdminLogin(ctx context.Context, id string, at time.Time, failed int, lockedUntil *time.Time) error
	SetAdminTOTP(ctx context.Context, id string, secret []byte) error
	SetAdminPassword(ctx context.Context, id, hash string) error
}

type Auth struct {
	store        AdminStore
	sessions     *SessionStore
	cipher       *crypto.Cipher
	now          func() time.Time
	issuer       string
	secureCookie bool
	sameSite     http.SameSite
}

func NewAuth(store AdminStore, sessions *SessionStore, cipher *crypto.Cipher, secureCookie bool, sameSite http.SameSite) *Auth {
	return &Auth{
		store:        store,
		sessions:     sessions,
		cipher:       cipher,
		now:          func() time.Time { return time.Now().UTC() },
		issuer:       "Handwriting Simulator",
		secureCookie: secureCookie,
		sameSite:     sameSite,
	}
}

func (a *Auth) SecureCookie() bool      { return a.secureCookie }
func (a *Auth) SameSite() http.SameSite { return a.sameSite }

type LoginResult struct {
	SessionID    string
	CSRF         string
	Admin        *domain.AdminUser
	RequiresTOTP bool
}

func (a *Auth) Login(ctx context.Context, username, password, totpCode string) (*LoginResult, error) {
	admin, err := a.store.GetAdminByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("get admin: %w", err)
	}
	if admin.Status != "active" {
		return nil, ErrInactive
	}
	now := a.now()
	if admin.LockedUntil != nil && now.Before(*admin.LockedUntil) {
		return nil, ErrLocked
	}
	if !VerifyPassword(admin.PasswordHash, password) {
		a.recordFailure(ctx, admin, now)
		return nil, ErrInvalidCredentials
	}

	if len(admin.TOTPSecretCiphertext) > 0 {
		if totpCode == "" {
			return &LoginResult{RequiresTOTP: true, Admin: admin}, nil
		}
		secret, err := a.cipher.Decrypt(admin.TOTPSecretCiphertext, crypto.KeyAAD(admin.ID, "totp"))
		if err != nil {
			return nil, fmt.Errorf("decrypt totp secret: %w", err)
		}
		if !totp.Validate(totpCode, string(secret)) {
			a.recordFailure(ctx, admin, now)
			return nil, ErrInvalidTOTP
		}
	}

	if err := a.store.UpdateAdminLogin(ctx, admin.ID, now, 0, nil); err != nil {
		return nil, fmt.Errorf("update login: %w", err)
	}
	sid, sess, err := a.sessions.Create(ctx, admin.ID, string(admin.Role))
	if err != nil {
		return nil, err
	}
	return &LoginResult{SessionID: sid, CSRF: sess.CSRF, Admin: admin}, nil
}

func (a *Auth) recordFailure(ctx context.Context, admin *domain.AdminUser, now time.Time) {
	failed := admin.FailedAttempts + 1
	var locked *time.Time
	if failed >= 5 {
		v := now.Add(15 * time.Minute)
		locked = &v
	}
	_ = a.store.UpdateAdminLogin(ctx, admin.ID, now, failed, locked)
}

func (a *Auth) Me(ctx context.Context, sid string) (*domain.AdminUser, *Session, error) {
	sess, err := a.sessions.Get(ctx, sid)
	if err != nil {
		return nil, nil, err
	}
	admin, err := a.store.GetAdminByID(ctx, sess.AdminID)
	if err != nil {
		return nil, nil, err
	}
	if admin.Status != "active" {
		return nil, nil, ErrInactive
	}
	return admin, sess, nil
}

func (a *Auth) Logout(ctx context.Context, sid string) error {
	return a.sessions.Delete(ctx, sid)
}

func (a *Auth) Reauth(ctx context.Context, sid, password, totpCode string) (string, error) {
	admin, _, err := a.Me(ctx, sid)
	if err != nil {
		return "", err
	}
	if !VerifyPassword(admin.PasswordHash, password) {
		return "", ErrInvalidCredentials
	}
	if len(admin.TOTPSecretCiphertext) > 0 {
		secret, err := a.cipher.Decrypt(admin.TOTPSecretCiphertext, crypto.KeyAAD(admin.ID, "totp"))
		if err != nil {
			return "", fmt.Errorf("decrypt totp secret: %w", err)
		}
		if !totp.Validate(totpCode, string(secret)) {
			return "", ErrInvalidTOTP
		}
	}
	return a.sessions.SetReauth(ctx, admin.ID)
}

func (a *Auth) CheckReauth(ctx context.Context, adminID, token string) bool {
	return a.sessions.CheckReauth(ctx, adminID, token)
}

func (a *Auth) ChangePassword(ctx context.Context, admin *domain.AdminUser, newPassword string) error {
	hash, err := HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	if err := a.store.SetAdminPassword(ctx, admin.ID, hash); err != nil {
		return fmt.Errorf("set password: %w", err)
	}
	admin.PasswordHash = hash
	return nil
}

func (a *Auth) SetupTOTP(ctx context.Context, admin *domain.AdminUser) (string, error) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: a.issuer, AccountName: admin.Username})
	if err != nil {
		return "", fmt.Errorf("generate totp: %w", err)
	}
	if err := a.sessions.SetTOTPPending(ctx, admin.ID, key.Secret()); err != nil {
		return "", err
	}
	return key.URL(), nil
}

func (a *Auth) ConfirmTOTP(ctx context.Context, admin *domain.AdminUser, code string) error {
	secret, err := a.sessions.GetTOTPPending(ctx, admin.ID)
	if err != nil {
		return ErrTOTPNotConfigured
	}
	if !totp.Validate(code, secret) {
		return ErrInvalidTOTP
	}
	enc, err := a.cipher.Encrypt([]byte(secret), crypto.KeyAAD(admin.ID, "totp"))
	if err != nil {
		return fmt.Errorf("encrypt totp: %w", err)
	}
	if err := a.store.SetAdminTOTP(ctx, admin.ID, enc); err != nil {
		return err
	}
	_ = a.sessions.DeleteTOTPPending(ctx, admin.ID)
	return nil
}

func (a *Auth) DisableTOTP(ctx context.Context, admin *domain.AdminUser, code string) error {
	if len(admin.TOTPSecretCiphertext) == 0 {
		return ErrTOTPNotConfigured
	}
	secret, err := a.cipher.Decrypt(admin.TOTPSecretCiphertext, crypto.KeyAAD(admin.ID, "totp"))
	if err != nil {
		return fmt.Errorf("decrypt totp secret: %w", err)
	}
	if !totp.Validate(code, string(secret)) {
		return ErrInvalidTOTP
	}
	return a.store.SetAdminTOTP(ctx, admin.ID, nil)
}
