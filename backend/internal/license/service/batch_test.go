package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"testing"
	"time"

	"handwriting/web/backend/internal/license/domain"
	keycrypto "handwriting/web/backend/internal/platform/crypto"
)

type fakeBatchStore struct {
	product     *domain.Product
	template    *domain.KeyTemplate
	sku         *domain.SKU
	batch       *domain.KeyBatch
	keys        []*domain.LicenseKey
	cardExports []*domain.CardPoolExport
	audits      []*domain.AuditLog
}

func (f *fakeBatchStore) GetProduct(context.Context, string) (*domain.Product, error) {
	if f.product == nil {
		return nil, sql.ErrNoRows
	}
	return f.product, nil
}
func (f *fakeBatchStore) GetKeyTemplate(context.Context, string) (*domain.KeyTemplate, error) {
	if f.template == nil {
		return nil, sql.ErrNoRows
	}
	return f.template, nil
}
func (f *fakeBatchStore) GetSKU(context.Context, string) (*domain.SKU, error) {
	if f.sku == nil {
		return nil, sql.ErrNoRows
	}
	return f.sku, nil
}
func (f *fakeBatchStore) CreateBatch(_ context.Context, batch *domain.KeyBatch, keys []*domain.LicenseKey) error {
	f.batch = batch
	f.keys = keys
	return nil
}
func (f *fakeBatchStore) GetBatch(context.Context, string) (*domain.KeyBatch, error) {
	if f.batch == nil {
		return nil, sql.ErrNoRows
	}
	return f.batch, nil
}
func (f *fakeBatchStore) ListKeysByBatch(context.Context, string) ([]*domain.LicenseKey, error) {
	return f.keys, nil
}
func (f *fakeBatchStore) InsertCardPoolExport(_ context.Context, e *domain.CardPoolExport) error {
	f.cardExports = append(f.cardExports, e)
	return nil
}
func (f *fakeBatchStore) RecordAudit(_ context.Context, a *domain.AuditLog) error {
	f.audits = append(f.audits, a)
	return nil
}

func newBatchFixture(t *testing.T) (*BatchService, *fakeBatchStore, *keycrypto.Cipher) {
	t.Helper()
	hasher := keycrypto.NewHasher("pepper")
	cipher, err := keycrypto.NewCipher(bytes.Repeat([]byte{9}, 32), 1)
	if err != nil {
		t.Fatal(err)
	}
	validity := 7
	one := int64(1)
	store := &fakeBatchStore{
		product: &domain.Product{ID: "prod-1", Code: "handwriting", Name: "手写", KeyPrefix: "HW", Status: "active"},
		template: &domain.KeyTemplate{
			ID: "tpl-1", ProductID: "prod-1", Name: "单次", QuotaKind: domain.QuotaOneTime,
			ValidityDays: &validity, MaxUses: &one, DailyExportCap: 20, DailyPageCap: 300,
			MaxPagesPerJob: 100, Status: "active",
		},
		sku: &domain.SKU{ID: "sku-1", ProductID: "prod-1", Code: "pdf_1", Name: "单次 PDF", Status: "active"},
	}
	svc := NewBatchService(store, hasher, cipher)
	svc.now = func() time.Time { return time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC) }
	return svc, store, cipher
}

func TestGenerateBatch(t *testing.T) {
	svc, store, cipher := newBatchFixture(t)
	res, err := svc.Generate(context.Background(), GenerateBatchRequest{
		ProductID: "prod-1", SKUID: "sku-1", TemplateID: "tpl-1",
		Quantity: 3, Note: "test", CreatedBy: "admin-1", IP: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if res.Total != 3 || len(res.Sample) != 3 || res.Batch.Quantity != 3 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(store.keys) != 3 || len(store.audits) != 1 || store.audits[0].Action != "batch.generate" {
		t.Fatalf("store not populated correctly")
	}

	seen := map[string]struct{}{}
	for _, k := range store.keys {
		plain, err := cipher.Decrypt(k.KeyCiphertext, keycrypto.KeyAAD(k.ProductID, k.ID))
		if err != nil {
			t.Fatalf("decrypt: %v", err)
		}
		if err := domain.Validate(string(plain), "HW"); err != nil {
			t.Fatalf("validate decrypted key: %v", err)
		}
		if !bytes.Equal(k.KeyHash, keycrypto.NewHasher("pepper").Hash(string(plain))) {
			t.Fatal("hash mismatch")
		}
		if k.RemainingUses == nil || *k.RemainingUses != 1 {
			t.Fatalf("one-time key remaining = %v", k.RemainingUses)
		}
		if k.ExpiresAt == nil || !k.ExpiresAt.Equal(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)) {
			t.Fatalf("expiry = %v", k.ExpiresAt)
		}
		seen[string(plain)] = struct{}{}
	}
	if len(seen) != 3 {
		t.Fatal("generated keys are not unique")
	}
}

func TestExportBatchCSV(t *testing.T) {
	svc, store, _ := newBatchFixture(t)
	if _, err := svc.Generate(context.Background(), GenerateBatchRequest{
		ProductID: "prod-1", SKUID: "sku-1", TemplateID: "tpl-1",
		Quantity: 3, CreatedBy: "admin-1", IP: "127.0.0.1",
	}); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	n, err := svc.ExportCSV(context.Background(), store.batch.ID, "admin-1", "127.0.0.1", &buf)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if n != 3 || len(store.cardExports) != 1 || store.cardExports[0].Count != 3 {
		t.Fatalf("export bookkeeping wrong: n=%d exports=%d", n, len(store.cardExports))
	}

	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("csv rows = %d, want 4", len(rows))
	}
	if rows[0][0] != "密钥" {
		t.Fatalf("unexpected header: %v", rows[0])
	}
	for _, row := range rows[1:] {
		if _, err := domain.Parse(row[0], "HW"); err != nil {
			t.Fatalf("exported key invalid: %q (%v)", row[0], err)
		}
	}
	lastAudit := store.audits[len(store.audits)-1]
	if lastAudit.Action != "batch.export" {
		t.Fatalf("audit action = %q", lastAudit.Action)
	}
}

func TestGenerateBatchRejectsInvalidInput(t *testing.T) {
	svc, store, _ := newBatchFixture(t)
	if _, err := svc.Generate(context.Background(), GenerateBatchRequest{ProductID: "prod-1", SKUID: "sku-1", TemplateID: "tpl-1", Quantity: 0}); err == nil {
		t.Fatal("expected quantity error")
	}

	store.product.Status = "disabled"
	if _, err := svc.Generate(context.Background(), GenerateBatchRequest{ProductID: "prod-1", SKUID: "sku-1", TemplateID: "tpl-1", Quantity: 1}); err == nil {
		t.Fatal("expected disabled product error")
	}

	store.product.Status = "active"
	store.template.ProductID = "other"
	if _, err := svc.Generate(context.Background(), GenerateBatchRequest{ProductID: "prod-1", SKUID: "sku-1", TemplateID: "tpl-1", Quantity: 1}); err == nil {
		t.Fatal("expected template mismatch error")
	}
}
