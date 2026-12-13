package fontcat

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCOSStorePresignPut(t *testing.T) {
	store, err := NewCOSStore("ap-guangzhou", "fonts-1250000000", "id", "key", 15*time.Minute)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	raw, expires, err := store.PresignPut(context.Background(), "pending/demo/Font.ttf", "font/ttf")
	if err != nil {
		t.Fatalf("presign: %v", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	if u.Host != "fonts-1250000000.cos.ap-guangzhou.myqcloud.com" {
		t.Fatalf("host = %q", u.Host)
	}
	if u.Path != "/pending/demo/Font.ttf" {
		t.Fatalf("path = %q", u.Path)
	}
	q := u.Query()
	if q.Get("q-sign-algorithm") != "sha1" || q.Get("q-signature") == "" {
		t.Fatalf("missing signature: %q", raw)
	}
	if !strings.Contains(q.Get("q-header-list"), "content-type") {
		t.Fatalf("content-type not signed: %q", q.Get("q-header-list"))
	}
	if d := time.Until(expires); d < 14*time.Minute || d > 16*time.Minute {
		t.Fatalf("unexpected expiry: %v", d)
	}
}

func TestNewCOSStoreRejectsEmptyConfig(t *testing.T) {
	if _, err := NewCOSStore("", "b", "id", "key", 0); err == nil {
		t.Fatal("expected error for empty region")
	}
	if _, err := NewCOSStore("r", "", "id", "key", 0); err == nil {
		t.Fatal("expected error for empty bucket")
	}
}
