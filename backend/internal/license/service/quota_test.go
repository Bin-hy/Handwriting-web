package service

import (
	"errors"
	"testing"
	"time"

	"handwriting/web/backend/internal/license/domain"
)

func i64(v int64) *int64        { return &v }
func tp(t time.Time) *time.Time { return &t }

func baseKey() *domain.LicenseKey {
	return &domain.LicenseKey{
		ID:             "key-1",
		Status:         domain.KeyStatusActive,
		RemainingUses:  i64(1),
		DailyExportCap: 20,
		DailyPageCap:   300,
		MaxPagesPerJob: 100,
	}
}

func TestPlanReservationOneTime(t *testing.T) {
	now := time.Now()
	plan, err := planReservation(baseKey(), 10, now)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.newRemaining == nil || *plan.newRemaining != 0 {
		t.Fatalf("remaining = %v, want 0", plan.newRemaining)
	}
	if plan.newStatus != domain.KeyStatusExhausted {
		t.Fatalf("status = %q, want exhausted", plan.newStatus)
	}
}

func TestPlanReservationLimitedUses(t *testing.T) {
	key := baseKey()
	key.RemainingUses = i64(3)
	plan, err := planReservation(key, 10, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if plan.newRemaining == nil || *plan.newRemaining != 2 {
		t.Fatalf("remaining = %v, want 2", plan.newRemaining)
	}
	if plan.newStatus != domain.KeyStatusActive {
		t.Fatalf("status = %q, want active", plan.newStatus)
	}
}

func TestPlanReservationUnlimited(t *testing.T) {
	key := baseKey()
	key.RemainingUses = nil
	plan, err := planReservation(key, 10, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if plan.newRemaining != nil {
		t.Fatalf("remaining = %v, want nil", plan.newRemaining)
	}
	if plan.newStatus != domain.KeyStatusActive {
		t.Fatalf("status = %q, want active", plan.newStatus)
	}
}

func TestPlanReservationRejections(t *testing.T) {
	now := time.Now()

	cases := []struct {
		name  string
		key   *domain.LicenseKey
		pages int
		want  error
	}{
		{"revoked", func() *domain.LicenseKey { k := baseKey(); k.Status = domain.KeyStatusRevoked; return k }(), 10, ErrKeyRevoked},
		{"expired", func() *domain.LicenseKey { k := baseKey(); k.ExpiresAt = tp(now.Add(-time.Second)); return k }(), 10, ErrKeyExpired},
		{"expired-now", func() *domain.LicenseKey { k := baseKey(); k.ExpiresAt = tp(now); return k }(), 10, ErrKeyExpired},
		{"exhausted-status", func() *domain.LicenseKey { k := baseKey(); k.Status = domain.KeyStatusExhausted; return k }(), 10, ErrKeyExhausted},
		{"no-remaining", func() *domain.LicenseKey { k := baseKey(); k.RemainingUses = i64(0); return k }(), 10, ErrKeyExhausted},
		{"zero-pages", baseKey(), 0, ErrInvalidPages},
		{"too-many-pages", baseKey(), 101, ErrPageLimit},
		{"busy", func() *domain.LicenseKey { k := baseKey(); r := "res-1"; k.ActiveReservationID = &r; return k }(), 10, ErrKeyBusy},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := planReservation(tc.key, tc.pages, now); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestPlanReservationTimeStillValid(t *testing.T) {
	key := baseKey()
	key.ExpiresAt = tp(time.Now().Add(time.Hour))
	if _, err := planReservation(key, 10, time.Now()); err != nil {
		t.Fatalf("future expiry should be valid: %v", err)
	}
}

func TestEntitlementFor(t *testing.T) {
	now := time.Now()
	valid := entitlementFor(baseKey(), 10, now)
	if !valid.Valid || valid.Reason != "" {
		t.Fatalf("valid entitlement = %+v", valid)
	}

	revoked := baseKey()
	revoked.Status = domain.KeyStatusRevoked
	if ent := entitlementFor(revoked, 10, now); ent.Valid || ent.Reason != "KEY_REVOKED" {
		t.Fatalf("revoked = %+v", ent)
	}

	expired := baseKey()
	expired.ExpiresAt = tp(now.Add(-time.Minute))
	if ent := entitlementFor(expired, 10, now); ent.Valid || ent.Reason != "KEY_EXPIRED" {
		t.Fatalf("expired = %+v", ent)
	}

	exhausted := baseKey()
	exhausted.RemainingUses = i64(0)
	if ent := entitlementFor(exhausted, 10, now); ent.Valid || ent.Reason != "KEY_EXHAUSTED" {
		t.Fatalf("exhausted = %+v", ent)
	}

	if ent := entitlementFor(baseKey(), 101, now); ent.Valid || ent.Reason != "PAGE_LIMIT" {
		t.Fatalf("page limit = %+v", ent)
	}
}
