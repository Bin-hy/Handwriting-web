package assets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

const (
	fontManifestCacheKey  = "assets:fonts:manifest:v1"
	fontManifestLastGood  = "assets:fonts:manifest:v1:lastgood"
	fontManifestFetchTime = 3 * time.Second
)

var ErrFontManifestUnavailable = errors.New("font manifest unavailable")

type FontManifestClient interface {
	FontManifest(ctx context.Context) ([]byte, int64, error)
}

type cachedFontManifest struct {
	Fonts   json.RawMessage `json:"fonts"`
	Version int64           `json:"version"`
}

type FontProvider struct {
	client FontManifestClient
	rdb    *goredis.Client
	ttl    time.Duration
	log    *slog.Logger
}

func NewFontProvider(client FontManifestClient, rdb *goredis.Client, ttl time.Duration, log *slog.Logger) *FontProvider {
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	return &FontProvider{client: client, rdb: rdb, ttl: ttl, log: log}
}

func (p *FontProvider) Get(ctx context.Context) (json.RawMessage, int64, error) {
	if p == nil || p.client == nil || p.rdb == nil {
		return nil, 0, ErrFontManifestUnavailable
	}
	if data, err := p.rdb.Get(ctx, fontManifestCacheKey).Bytes(); err == nil {
		if fonts, version, ok := decodeFontManifest(data); ok {
			return fonts, version, nil
		}
		_ = p.rdb.Del(ctx, fontManifestCacheKey).Err()
	}

	refreshCtx, cancel := context.WithTimeout(ctx, fontManifestFetchTime)
	fonts, version, err := p.client.FontManifest(refreshCtx)
	cancel()
	if err == nil {
		if normalized, ok := normalizeFonts(fonts); ok {
			data, mErr := json.Marshal(cachedFontManifest{Fonts: normalized, Version: version})
			if mErr == nil {
				_ = p.rdb.Set(ctx, fontManifestCacheKey, data, p.ttl).Err()
				_ = p.rdb.Set(ctx, fontManifestLastGood, data, 0).Err()
				return normalized, version, nil
			}
			err = mErr
		} else {
			err = errors.New("empty or invalid font manifest")
		}
	}
	if p.log != nil {
		p.log.Warn("font manifest refresh failed, using last-good", "error", err)
	}

	if data, getErr := p.rdb.Get(ctx, fontManifestLastGood).Bytes(); getErr == nil {
		if fallback, version, ok := decodeFontManifest(data); ok {
			return fallback, version, nil
		}
	}
	return nil, 0, fmt.Errorf("%w: %v", ErrFontManifestUnavailable, err)
}

func decodeFontManifest(data []byte) (json.RawMessage, int64, bool) {
	var cached cachedFontManifest
	if err := json.Unmarshal(data, &cached); err != nil {
		return nil, 0, false
	}
	fonts, ok := normalizeFonts(cached.Fonts)
	return fonts, cached.Version, ok
}

func normalizeFonts(fonts []byte) (json.RawMessage, bool) {
	var arr []json.RawMessage
	if err := json.Unmarshal(fonts, &arr); err != nil || len(arr) == 0 {
		return nil, false
	}
	return json.RawMessage(fonts), true
}
