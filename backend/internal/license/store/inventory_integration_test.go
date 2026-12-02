package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"handwriting/web/backend/internal/license/domain"
	licensesvc "handwriting/web/backend/internal/license/service"
	"handwriting/web/backend/internal/license/store"
	keycrypto "handwriting/web/backend/internal/platform/crypto"
	"handwriting/web/backend/internal/platform/id"
)

func reserveReq(key, jobID, idem string) licensesvc.ReserveRequest {
	return licensesvc.ReserveRequest{
		ProductID: "prod-1", ProductPrefix: "HW", Key: key,
		JobID: jobID, IdempotencyKey: idem, Pages: 1,
	}
}

func insertBatchWithKeys(t *testing.T, st *store.Store, hasher *keycrypto.Hasher, count int) (string, []*domain.LicenseKey, []string) {
	t.Helper()
	batchID := id.New()
	now := time.Now().UTC()
	batch := &domain.KeyBatch{
		ID: batchID, ProductID: "prod-1", SKUID: "sku-1", TemplateID: "tpl-1",
		Quantity: count, Status: domain.BatchGenerated, CreatedBy: "admin-1", CreatedAt: now,
	}
	keys := make([]*domain.LicenseKey, 0, count)
	plain := make([]string, 0, count)
	for i := 0; i < count; i++ {
		k, err := domain.Generate("HW")
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, &domain.LicenseKey{
			ID: id.New(), ProductID: "prod-1", BatchID: batchID, SKUID: "sku-1",
			KeyHash: hasher.Hash(k.Normalized), KeyCiphertext: []byte("cipher"), KeyEncVersion: 1,
			KeyPrefix: k.Prefix, KeyLast4: k.Last4, Status: domain.KeyStatusActive,
			DailyExportCap: 20, DailyPageCap: 300, MaxPagesPerJob: 100,
			CreatedAt: now.Add(time.Duration(i) * time.Millisecond), UpdatedAt: now,
		})
		plain = append(plain, k.Plaintext)
	}
	if err := st.CreateBatch(context.Background(), batch, keys); err != nil {
		t.Fatalf("create batch: %v", err)
	}
	return batchID, keys, plain
}

func TestInventoryMarkUnmarkAndCounts(t *testing.T) {
	_, st, _, hasher := setupDB(t)
	ctx := context.Background()
	batchID, _, _ := insertBatchWithKeys(t, st, hasher, 5)

	inv, err := st.BatchInventory(ctx, batchID)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Total != 5 || inv.Available != 5 || inv.Sold != 0 {
		t.Fatalf("initial inventory = %+v", inv)
	}

	marked, err := st.MarkKeysSold(ctx, batchID, 2, time.Now().UTC())
	if err != nil || marked != 2 {
		t.Fatalf("mark sold: marked=%d err=%v", marked, err)
	}
	inv, _ = st.BatchInventory(ctx, batchID)
	if inv.Available != 3 || inv.Sold != 2 || inv.ManualSold != 2 {
		t.Fatalf("after mark = %+v", inv)
	}

	if _, err := st.MarkKeysSold(ctx, batchID, 4, time.Now().UTC()); !errors.Is(err, store.ErrInsufficientUnsold) {
		t.Fatalf("overfill error = %v", err)
	}
	inv, _ = st.BatchInventory(ctx, batchID)
	if inv.Sold != 2 {
		t.Fatalf("overfill changed sold: %+v", inv)
	}

	unmarked, err := st.UnmarkManualSold(ctx, batchID, 1)
	if err != nil || unmarked != 1 {
		t.Fatalf("unmark: n=%d err=%v", unmarked, err)
	}
	inv, _ = st.BatchInventory(ctx, batchID)
	if inv.Available != 4 || inv.Sold != 1 {
		t.Fatalf("after unmark = %+v", inv)
	}
}

func TestSoldKeyStillReserves(t *testing.T) {
	_, st, quota, hasher := setupDB(t)
	ctx := context.Background()
	batchID, _, plain := insertBatchWithKeys(t, st, hasher, 1)
	if _, err := st.MarkKeysSold(ctx, batchID, 1, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := quota.Reserve(ctx, reserveReq(plain[0], "job-sold", "idem-sold")); err != nil {
		t.Fatalf("sold key should still reserve: %v", err)
	}
}

func TestUnmarkProtectsOrderBound(t *testing.T) {
	_, st, _, hasher := setupDB(t)
	ctx := context.Background()
	batchID, keys, _ := insertBatchWithKeys(t, st, hasher, 2)
	if _, err := st.MarkKeysSold(ctx, batchID, 2, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	order := &domain.Order{
		ID: id.New(), ProductID: "prod-1", OrderNo: "TA-ORDER-1", AmountCents: 500,
		Status: domain.OrderPaid, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if _, err := st.UpsertOrder(ctx, order); err != nil {
		t.Fatal(err)
	}
	if err := st.BindOrderKeyAndMarkSold(ctx, order.ID, keys[0].ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	if _, err := st.UnmarkManualSold(ctx, batchID, 2); !errors.Is(err, store.ErrInsufficientManualSold) {
		t.Fatalf("unmark should be rejected, got %v", err)
	}
	inv, _ := st.BatchInventory(ctx, batchID)
	if inv.Sold != 2 || inv.ManualSold != 1 {
		t.Fatalf("inventory after order bind = %+v", inv)
	}
}

func TestMarkKeysSoldConcurrentNoOversell(t *testing.T) {
	_, st, _, hasher := setupDB(t)
	ctx := context.Background()
	batchID, _, _ := insertBatchWithKeys(t, st, hasher, 5)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := st.MarkKeysSold(ctx, batchID, 3, time.Now().UTC())
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	success, insufficient := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, store.ErrInsufficientUnsold):
			insufficient++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if success != 1 || insufficient != 1 {
		t.Fatalf("success=%d insufficient=%d", success, insufficient)
	}
	inv, _ := st.BatchInventory(ctx, batchID)
	if inv.Sold != 3 {
		t.Fatalf("sold = %d, want 3", inv.Sold)
	}
}

func TestListKeysSoldFilter(t *testing.T) {
	_, st, _, hasher := setupDB(t)
	ctx := context.Background()
	batchID, _, _ := insertBatchWithKeys(t, st, hasher, 3)
	if _, err := st.MarkKeysSold(ctx, batchID, 1, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	sold := true
	rows, total, err := st.ListKeys(ctx, store.KeyFilter{ProductID: "prod-1", Sold: &sold})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 || rows[0].SoldAt == nil || rows[0].SoldSource != "manual" {
		t.Fatalf("sold filter: total=%d rows=%+v", total, rows)
	}
}
