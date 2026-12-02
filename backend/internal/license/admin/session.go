package admin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

var ErrNoSession = errors.New("no session")

type Session struct {
	AdminID   string    `json:"admin_id"`
	Role      string    `json:"role"`
	CSRF      string    `json:"csrf"`
	CreatedAt time.Time `json:"created_at"`
}

type SessionStore struct {
	rdb *goredis.Client
	ttl time.Duration
}

func NewSessionStore(rdb *goredis.Client, ttl time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = 8 * time.Hour
	}
	return &SessionStore{rdb: rdb, ttl: ttl}
}

func randomToken(bytes int) (string, error) {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (s *SessionStore) Create(ctx context.Context, adminID, role string) (string, *Session, error) {
	sid, err := randomToken(24)
	if err != nil {
		return "", nil, err
	}
	csrf, err := randomToken(24)
	if err != nil {
		return "", nil, err
	}
	sess := &Session{AdminID: adminID, Role: role, CSRF: csrf, CreatedAt: time.Now().UTC()}
	raw, err := json.Marshal(sess)
	if err != nil {
		return "", nil, err
	}
	if err := s.rdb.Set(ctx, "sess:"+sid, raw, s.ttl).Err(); err != nil {
		return "", nil, fmt.Errorf("store session: %w", err)
	}
	return sid, sess, nil
}

func (s *SessionStore) Get(ctx context.Context, sid string) (*Session, error) {
	raw, err := s.rdb.Get(ctx, "sess:"+sid).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	var sess Session
	if err := json.Unmarshal(raw, &sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *SessionStore) Delete(ctx context.Context, sid string) error {
	return s.rdb.Del(ctx, "sess:"+sid).Err()
}

func (s *SessionStore) SetReauth(ctx context.Context, adminID string) (string, error) {
	token, err := randomToken(24)
	if err != nil {
		return "", err
	}
	if err := s.rdb.Set(ctx, "reauth:"+adminID, token, 5*time.Minute).Err(); err != nil {
		return "", err
	}
	return token, nil
}

func (s *SessionStore) CheckReauth(ctx context.Context, adminID, token string) bool {
	want, err := s.rdb.Get(ctx, "reauth:"+adminID).Result()
	if err != nil || token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(want), []byte(token)) == 1
}

func (s *SessionStore) SetTOTPPending(ctx context.Context, adminID, secret string) error {
	return s.rdb.Set(ctx, "totp:setup:"+adminID, secret, 10*time.Minute).Err()
}

func (s *SessionStore) GetTOTPPending(ctx context.Context, adminID string) (string, error) {
	return s.rdb.Get(ctx, "totp:setup:"+adminID).Result()
}

func (s *SessionStore) DeleteTOTPPending(ctx context.Context, adminID string) error {
	return s.rdb.Del(ctx, "totp:setup:"+adminID).Err()
}
