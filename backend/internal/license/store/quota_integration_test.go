package store_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/license/service"
	"handwriting/web/backend/internal/license/store"
	keycrypto "handwriting/web/backend/internal/platform/crypto"
	"handwriting/web/backend/internal/platform/id"
)

func integrationDSN() string {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		dsn = "root:root@tcp(127.0.0.1:13306)/hw_test?parseTime=true&multiStatements=true"
	}
	return dsn
}

func requireIntegration(t *testing.T) {
	t.Helper()
	if os.Getenv("INTEGRATION") == "" {
		t.Skip("set INTEGRATION=1 to run MySQL integration tests")
	}
}

func setupDB(t *testing.T) (*sql.DB, *store.Store, *service.QuotaService, *keycrypto.Hasher) {
	t.Helper()
	requireIntegration(t)

	dsn := integrationDSN()
	adminDSN := strings.Replace(dsn, "/hw_test?", "/?", 1)
	admin, err := sql.Open("mysql", adminDSN)
	if err != nil {
		t.Fatalf("open admin: %v", err)
	}
	defer admin.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, "DROP DATABASE IF EXISTS hw_test"); err != nil {
		t.Fatalf("drop db: %v", err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE hw_test CHARACTER SET utf8mb4"); err != nil {
		t.Fatalf("create db: %v", err)
	}

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping test db: %v", err)
	}

	entries, err := os.ReadDir("../../../migrations/license")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		body, err := os.ReadFile("../../../migrations/license/" + entry.Name())
		if err != nil {
			t.Fatalf("read migration %s: %v", entry.Name(), err)
		}
		if _, err := db.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("run migration %s: %v", entry.Name(), err)
		}
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO products (id, code, name, key_prefix, status) VALUES ('prod-1','handwriting','手写','HW','active')`); err != nil {
		t.Fatalf("insert product: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO skus (id, product_id, code, name, status) VALUES ('sku-1','prod-1','pdf_1','单次 PDF','active')`); err != nil {
		t.Fatalf("insert sku: %v", err)
	}

	h := keycrypto.NewHasher("test-pepper")
	st := store.New(db)
	return db, st, service.NewQuotaService(db, st, h), h
}

func insertKey(t *testing.T, st *store.Store, hasher *keycrypto.Hasher, remaining *int64, dailyExportCap int) (*domain.LicenseKey, string) {
	t.Helper()
	key, err := domain.Generate("HW")
	if err != nil {
		t.Fatal(err)
	}
	batchID := id.New()
	now := time.Now().UTC()
	batch := &domain.KeyBatch{
		ID: batchID, ProductID: "prod-1", SKUID: "sku-1", TemplateID: "tpl-1",
		Quantity: 1, Status: domain.BatchGenerated, CreatedBy: "admin-1", CreatedAt: now,
	}
	record := &domain.LicenseKey{
		ID: id.New(), ProductID: "prod-1", BatchID: batchID, SKUID: "sku-1",
		KeyHash: hasher.Hash(key.Normalized), KeyCiphertext: []byte("cipher"), KeyEncVersion: 1,
		KeyPrefix: key.Prefix, KeyLast4: key.Last4, Status: domain.KeyStatusActive,
		RemainingUses: remaining, DailyExportCap: dailyExportCap, DailyPageCap: 300,
		MaxPagesPerJob: 100, CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateBatch(context.Background(), batch, []*domain.LicenseKey{record}); err != nil {
		t.Fatalf("create key: %v", err)
	}
	return record, key.Plaintext
}

func TestQuotaIntegrationOneTimeAndIdempotency(t *testing.T) {
	_, st, quota, hasher := setupDB(t)
	one := int64(1)
	_, plain := insertKey(t, st, hasher, &one, 20)
	ctx := context.Background()

	req := service.ReserveRequest{
		ProductID: "prod-1", ProductPrefix: "HW", Key: plain,
		JobID: "job-1", IdempotencyKey: "idem-1", Pages: 10,
	}
	first, err := quota.Reserve(ctx, req)
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if first.RemainingUses == nil || *first.RemainingUses != 0 {
		t.Fatalf("remaining = %v, want 0", first.RemainingUses)
	}

	again, err := quota.Reserve(ctx, req)
	if err != nil {
		t.Fatalf("idempotent reserve: %v", err)
	}
	if again.ReservationID != first.ReservationID {
		t.Fatalf("reservation id changed: %s != %s", again.ReservationID, first.ReservationID)
	}

	if err := quota.Commit(ctx, "prod-1", first.ReservationID); err != nil {
		t.Fatalf("commit: %v", err)
	}
	_, err = quota.Reserve(ctx, service.ReserveRequest{
		ProductID: "prod-1", ProductPrefix: "HW", Key: plain,
		JobID: "job-2", IdempotencyKey: "idem-2", Pages: 10,
	})
	if !errors.Is(err, service.ErrKeyExhausted) {
		t.Fatalf("second reserve error = %v, want exhausted", err)
	}
}

func TestQuotaIntegrationReleaseRestores(t *testing.T) {
	_, st, quota, hasher := setupDB(t)
	two := int64(2)
	_, plain := insertKey(t, st, hasher, &two, 20)
	ctx := context.Background()

	req := func(job, idem string) service.ReserveRequest {
		return service.ReserveRequest{ProductID: "prod-1", ProductPrefix: "HW", Key: plain, JobID: job, IdempotencyKey: idem, Pages: 10}
	}

	first, err := quota.Reserve(ctx, req("job-1", "idem-1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := quota.Release(ctx, "prod-1", first.ReservationID, "render failed"); err != nil {
		t.Fatalf("release: %v", err)
	}

	second, err := quota.Reserve(ctx, req("job-2", "idem-2"))
	if err != nil {
		t.Fatalf("reserve after release: %v", err)
	}
	if second.RemainingUses == nil || *second.RemainingUses != 1 {
		t.Fatalf("remaining after retry = %v, want 1", second.RemainingUses)
	}
	if err := quota.Commit(ctx, "prod-1", second.ReservationID); err != nil {
		t.Fatal(err)
	}

	third, err := quota.Reserve(ctx, req("job-3", "idem-3"))
	if err != nil {
		t.Fatal(err)
	}
	if third.RemainingUses == nil || *third.RemainingUses != 0 {
		t.Fatalf("remaining = %v, want 0", third.RemainingUses)
	}
}

func TestQuotaIntegrationDailyCap(t *testing.T) {
	_, st, quota, hasher := setupDB(t)
	five := int64(5)
	_, plain := insertKey(t, st, hasher, &five, 1)
	ctx := context.Background()

	req := func(job, idem string) service.ReserveRequest {
		return service.ReserveRequest{ProductID: "prod-1", ProductPrefix: "HW", Key: plain, JobID: job, IdempotencyKey: idem, Pages: 10}
	}
	first, err := quota.Reserve(ctx, req("job-1", "idem-1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := quota.Commit(ctx, "prod-1", first.ReservationID); err != nil {
		t.Fatal(err)
	}
	if _, err := quota.Reserve(ctx, req("job-2", "idem-2")); !errors.Is(err, service.ErrDailyExportLimit) {
		t.Fatalf("error = %v, want daily export limit", err)
	}
}

func TestQuotaIntegrationConcurrent(t *testing.T) {
	_, st, quota, hasher := setupDB(t)
	two := int64(2)
	_, plain := insertKey(t, st, hasher, &two, 20)
	ctx := context.Background()

	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := quota.Reserve(ctx, service.ReserveRequest{
				ProductID: "prod-1", ProductPrefix: "HW", Key: plain,
				JobID: "job-" + string(rune('a'+i)), IdempotencyKey: "idem-" + string(rune('a'+i)), Pages: 10,
			})
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)

	success, busy := 0, 0
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, service.ErrKeyBusy):
			busy++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if success != 1 || busy != 1 {
		t.Fatalf("success=%d busy=%d, want 1/1", success, busy)
	}
}

func TestQuotaIntegrationInvalidKey(t *testing.T) {
	_, _, quota, _ := setupDB(t)
	_, err := quota.Reserve(context.Background(), service.ReserveRequest{
		ProductID: "prod-1", ProductPrefix: "HW", Key: "HW-0000-0000-0000-0001",
		JobID: "job-1", IdempotencyKey: "idem-1", Pages: 10,
	})
	if !errors.Is(err, service.ErrInvalidKeyFormat) {
		t.Fatalf("error = %v, want invalid format", err)
	}
}
