package assets

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

type fakeManifestClient struct {
	data    []byte
	version int64
	err     error
	calls   int
}

func (f *fakeManifestClient) FontManifest(ctx context.Context) ([]byte, int64, error) {
	f.calls++
	return f.data, f.version, f.err
}

func newTestProvider(t *testing.T, client *fakeManifestClient) (*FontProvider, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return NewFontProvider(client, rdb, 60*time.Second, nil), mr
}

func TestFontProviderCachesManifest(t *testing.T) {
	client := &fakeManifestClient{data: []byte(`[{"id":"a"}]`), version: 7}
	provider, mr := newTestProvider(t, client)

	fonts, version, err := provider.Get(context.Background())
	if err != nil || string(fonts) != `[{"id":"a"}]` || version != 7 {
		t.Fatalf("get = %s %d %v", fonts, version, err)
	}
	if !mr.Exists(fontManifestCacheKey) || !mr.Exists(fontManifestLastGood) {
		t.Fatal("cache keys missing")
	}
	if ttl := mr.TTL(fontManifestCacheKey); ttl <= 0 || ttl > 60*time.Second {
		t.Fatalf("refresh ttl = %v", ttl)
	}
	if ttl := mr.TTL(fontManifestLastGood); ttl != 0 {
		t.Fatalf("lastgood should not expire, ttl = %v", ttl)
	}
	if _, _, err := provider.Get(context.Background()); err != nil {
		t.Fatalf("cached get: %v", err)
	}
	if client.calls != 1 {
		t.Fatalf("calls = %d", client.calls)
	}
}

func TestFontProviderFallsBackToLastGood(t *testing.T) {
	client := &fakeManifestClient{data: []byte(`[{"id":"a"}]`), version: 7}
	provider, mr := newTestProvider(t, client)
	if _, _, err := provider.Get(context.Background()); err != nil {
		t.Fatalf("seed: %v", err)
	}

	mr.FastForward(61 * time.Second)
	client.err = errors.New("grpc down")
	fonts, version, err := provider.Get(context.Background())
	if err != nil || version != 7 || string(fonts) != `[{"id":"a"}]` {
		t.Fatalf("fallback = %s %d %v", fonts, version, err)
	}
}

func TestFontProviderRejectsEmptyManifest(t *testing.T) {
	client := &fakeManifestClient{data: []byte(`[]`), version: 1}
	provider, _ := newTestProvider(t, client)
	if _, _, err := provider.Get(context.Background()); !errors.Is(err, ErrFontManifestUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestFontProviderCorruptCacheRefetches(t *testing.T) {
	client := &fakeManifestClient{data: []byte(`[{"id":"a"}]`), version: 2}
	provider, mr := newTestProvider(t, client)
	mr.Set(fontManifestCacheKey, "not-json")
	fonts, _, err := provider.Get(context.Background())
	if err != nil || string(fonts) != `[{"id":"a"}]` || client.calls != 1 {
		t.Fatalf("fonts=%s calls=%d err=%v", fonts, client.calls, err)
	}
}
