package admin

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/pquerna/otp/totp"
	goredis "github.com/redis/go-redis/v9"

	"handwriting/web/backend/internal/license/domain"
	keycrypto "handwriting/web/backend/internal/platform/crypto"
)

type fakeAdminStore struct {
	byName map[string]*domain.AdminUser
	byID   map[string]*domain.AdminUser
}

func (f *fakeAdminStore) GetAdminByUsername(_ context.Context, username string) (*domain.AdminUser, error) {
	if a, ok := f.byName[username]; ok {
		return a, nil
	}
	return nil, errNoRows
}
func (f *fakeAdminStore) GetAdminByID(_ context.Context, id string) (*domain.AdminUser, error) {
	if a, ok := f.byID[id]; ok {
		return a, nil
	}
	return nil, errNoRows
}
func (f *fakeAdminStore) CreateAdmin(_ context.Context, a *domain.AdminUser) error {
	f.byName[a.Username] = a
	f.byID[a.ID] = a
	return nil
}
func (f *fakeAdminStore) UpdateAdminLogin(_ context.Context, id string, _ time.Time, failed int, locked *time.Time) error {
	if a, ok := f.byID[id]; ok {
		a.FailedAttempts = failed
		a.LockedUntil = locked
	}
	return nil
}
func (f *fakeAdminStore) SetAdminTOTP(_ context.Context, id string, secret []byte) error {
	if a, ok := f.byID[id]; ok {
		a.TOTPSecretCiphertext = secret
	}
	return nil
}
func (f *fakeAdminStore) SetAdminPassword(_ context.Context, id, hash string) error {
	if a, ok := f.byID[id]; ok {
		a.PasswordHash = hash
	}
	return nil
}

var errNoRows = errors.New("no rows")

type authFixture struct {
	auth   *Auth
	store  *fakeAdminStore
	cipher *keycrypto.Cipher
	admin  *domain.AdminUser
}

func newAuthFixture(t *testing.T) *authFixture {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cipher, err := keycrypto.NewCipher(make([]byte, 32), 1)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	admin := &domain.AdminUser{
		ID: "admin-1", Username: "root", PasswordHash: hash,
		Role: domain.RoleSuperAdmin, Status: "active",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	st := &fakeAdminStore{byName: map[string]*domain.AdminUser{"root": admin}, byID: map[string]*domain.AdminUser{admin.ID: admin}}
	sessions := NewSessionStore(rdb, time.Hour)
	return &authFixture{auth: NewAuth(st, sessions, cipher, false, http.SameSiteLaxMode), store: st, cipher: cipher, admin: admin}
}

func TestLoginAndSession(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	res, err := f.auth.Login(ctx, "root", "correct horse battery staple", "")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if res.RequiresTOTP || res.SessionID == "" || res.CSRF == "" {
		t.Fatalf("unexpected result: %+v", res)
	}
	admin, sess, err := f.auth.Me(ctx, res.SessionID)
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if admin.ID != "admin-1" || sess.CSRF != res.CSRF {
		t.Fatalf("unexpected session: %+v %+v", admin, sess)
	}
	if err := f.auth.Logout(ctx, res.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.auth.Me(ctx, res.SessionID); !errors.Is(err, ErrNoSession) {
		t.Fatalf("expected no session, got %v", err)
	}
}

func TestChangePassword(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	const newPassword = "a different horse battery"
	if err := f.auth.ChangePassword(ctx, f.admin, newPassword); err != nil {
		t.Fatalf("change password: %v", err)
	}
	if !VerifyPassword(f.admin.PasswordHash, newPassword) {
		t.Fatal("stored hash does not match new password")
	}
	if _, err := f.auth.Login(ctx, "root", "correct horse battery staple", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password still accepted: %v", err)
	}
	if _, err := f.auth.Login(ctx, "root", newPassword, ""); err != nil {
		t.Fatalf("login with new password: %v", err)
	}
}

func TestLoginFailuresLockAccount(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		if _, err := f.auth.Login(ctx, "root", "wrong", ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d error = %v", i, err)
		}
	}
	if f.admin.FailedAttempts != 5 || f.admin.LockedUntil == nil {
		t.Fatalf("account not locked: %+v", f.admin)
	}
	if _, err := f.auth.Login(ctx, "root", "correct horse battery staple", ""); !errors.Is(err, ErrLocked) {
		t.Fatalf("expected locked, got %v", err)
	}
}

func TestLoginTOTP(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	key, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "root"})
	if err != nil {
		t.Fatal(err)
	}
	enc, err := f.cipher.Encrypt([]byte(key.Secret()), keycrypto.KeyAAD(f.admin.ID, "totp"))
	if err != nil {
		t.Fatal(err)
	}
	f.admin.TOTPSecretCiphertext = enc

	res, err := f.auth.Login(ctx, "root", "correct horse battery staple", "")
	if err != nil {
		t.Fatalf("password step: %v", err)
	}
	if !res.RequiresTOTP {
		t.Fatal("expected TOTP step")
	}

	code, err := totp.GenerateCode(key.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	res, err = f.auth.Login(ctx, "root", "correct horse battery staple", code)
	if err != nil {
		t.Fatalf("totp login: %v", err)
	}
	if res.SessionID == "" {
		t.Fatal("expected session")
	}

	token, err := f.auth.Reauth(ctx, res.SessionID, "correct horse battery staple", code)
	if err != nil {
		t.Fatalf("reauth: %v", err)
	}
	if !f.auth.CheckReauth(ctx, f.admin.ID, token) {
		t.Fatal("reauth token not accepted")
	}
}

func TestSetupAndConfirmTOTP(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	if _, err := f.auth.SetupTOTP(ctx, f.admin); err != nil {
		t.Fatalf("setup: %v", err)
	}
	secret, err := f.auth.sessions.GetTOTPPending(ctx, f.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.auth.ConfirmTOTP(ctx, f.admin, code); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if len(f.admin.TOTPSecretCiphertext) == 0 {
		t.Fatal("totp secret not stored")
	}
	dec, err := f.cipher.Decrypt(f.admin.TOTPSecretCiphertext, keycrypto.KeyAAD(f.admin.ID, "totp"))
	if err != nil || string(dec) != secret {
		t.Fatalf("decrypted secret mismatch: %v", err)
	}
}

func TestDisableTOTP(t *testing.T) {
	f := newAuthFixture(t)
	ctx := context.Background()

	if err := f.auth.DisableTOTP(ctx, f.admin, "000000"); !errors.Is(err, ErrTOTPNotConfigured) {
		t.Fatalf("expected not configured, got %v", err)
	}

	key, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "root"})
	if err != nil {
		t.Fatal(err)
	}
	enc, err := f.cipher.Encrypt([]byte(key.Secret()), keycrypto.KeyAAD(f.admin.ID, "totp"))
	if err != nil {
		t.Fatal(err)
	}
	f.admin.TOTPSecretCiphertext = enc

	if err := f.auth.DisableTOTP(ctx, f.admin, "000000"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("expected invalid totp, got %v", err)
	}
	code, err := totp.GenerateCode(key.Secret(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.auth.DisableTOTP(ctx, f.admin, code); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if len(f.admin.TOTPSecretCiphertext) != 0 {
		t.Fatal("totp secret not cleared")
	}
}
