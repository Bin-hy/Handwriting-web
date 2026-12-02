package service

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/platform/crypto"
	"handwriting/web/backend/internal/platform/id"
)

type BatchStore interface {
	GetProduct(ctx context.Context, id string) (*domain.Product, error)
	GetKeyTemplate(ctx context.Context, id string) (*domain.KeyTemplate, error)
	GetSKU(ctx context.Context, id string) (*domain.SKU, error)
	CreateBatch(ctx context.Context, batch *domain.KeyBatch, keys []*domain.LicenseKey) error
	GetBatch(ctx context.Context, id string) (*domain.KeyBatch, error)
	ListKeysByBatch(ctx context.Context, batchID string) ([]*domain.LicenseKey, error)
	InsertCardPoolExport(ctx context.Context, e *domain.CardPoolExport) error
	RecordAudit(ctx context.Context, a *domain.AuditLog) error
}

type BatchService struct {
	store  BatchStore
	hasher *crypto.Hasher
	cipher *crypto.Cipher
	now    func() time.Time
}

func NewBatchService(store BatchStore, hasher *crypto.Hasher, cipher *crypto.Cipher) *BatchService {
	return &BatchService{
		store:  store,
		hasher: hasher,
		cipher: cipher,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

type GenerateBatchRequest struct {
	ProductID  string
	SKUID      string
	TemplateID string
	Quantity   int
	Note       string
	CreatedBy  string
	IP         string
}

type GenerateBatchResult struct {
	Batch  *domain.KeyBatch
	Sample []string
	Total  int
}

func (s *BatchService) Generate(ctx context.Context, req GenerateBatchRequest) (*GenerateBatchResult, error) {
	if req.Quantity <= 0 || req.Quantity > 10000 {
		return nil, fmt.Errorf("quantity must be between 1 and 10000")
	}
	product, err := s.store.GetProduct(ctx, req.ProductID)
	if err != nil {
		return nil, fmt.Errorf("get product: %w", err)
	}
	if product.Status != "active" {
		return nil, fmt.Errorf("product is disabled")
	}
	tpl, err := s.store.GetKeyTemplate(ctx, req.TemplateID)
	if err != nil {
		return nil, fmt.Errorf("get template: %w", err)
	}
	if tpl.ProductID != product.ID || tpl.Status != "active" {
		return nil, fmt.Errorf("template does not belong to product or is disabled")
	}
	sku, err := s.store.GetSKU(ctx, req.SKUID)
	if err != nil {
		return nil, fmt.Errorf("get sku: %w", err)
	}
	if sku.ProductID != product.ID || sku.Status != "active" {
		return nil, fmt.Errorf("sku does not belong to product or is disabled")
	}

	now := s.now()
	var expiresAt *time.Time
	if tpl.ValidityDays != nil {
		v := now.AddDate(0, 0, *tpl.ValidityDays)
		expiresAt = &v
	}
	remaining := tpl.MaxUses
	if tpl.QuotaKind == domain.QuotaOneTime {
		one := int64(1)
		remaining = &one
	}
	if tpl.QuotaKind == domain.QuotaLimitedTime {
		remaining = nil
	}

	batchID := id.New()
	batch := &domain.KeyBatch{
		ID:         batchID,
		ProductID:  product.ID,
		SKUID:      sku.ID,
		TemplateID: tpl.ID,
		Quantity:   req.Quantity,
		Note:       req.Note,
		Status:     domain.BatchGenerated,
		CreatedBy:  req.CreatedBy,
		CreatedAt:  now,
	}

	keys := make([]*domain.LicenseKey, 0, req.Quantity)
	sample := make([]string, 0, 20)
	for i := 0; i < req.Quantity; i++ {
		k, err := domain.Generate(product.KeyPrefix)
		if err != nil {
			return nil, fmt.Errorf("generate key: %w", err)
		}
		keyID := id.New()
		ct, err := s.cipher.Encrypt([]byte(k.Normalized), crypto.KeyAAD(product.ID, keyID))
		if err != nil {
			return nil, fmt.Errorf("encrypt key: %w", err)
		}
		var keyExpiry *time.Time
		if expiresAt != nil {
			v := *expiresAt
			keyExpiry = &v
		}
		keys = append(keys, &domain.LicenseKey{
			ID:             keyID,
			ProductID:      product.ID,
			BatchID:        batchID,
			SKUID:          sku.ID,
			KeyHash:        s.hasher.Hash(k.Normalized),
			KeyCiphertext:  ct,
			KeyEncVersion:  s.cipher.Version(),
			KeyPrefix:      k.Prefix,
			KeyLast4:       k.Last4,
			Status:         domain.KeyStatusActive,
			ExpiresAt:      keyExpiry,
			RemainingUses:  remaining,
			DailyExportCap: tpl.DailyExportCap,
			DailyPageCap:   tpl.DailyPageCap,
			MaxPagesPerJob: tpl.MaxPagesPerJob,
			CreatedAt:      now,
			UpdatedAt:      now,
		})
		if len(sample) < 20 {
			sample = append(sample, k.Plaintext)
		}
	}

	if err := s.store.CreateBatch(ctx, batch, keys); err != nil {
		return nil, err
	}
	auditJSON, _ := json.Marshal(map[string]any{
		"quantity":    req.Quantity,
		"product_id":  product.ID,
		"sku_id":      sku.ID,
		"template_id": tpl.ID,
	})
	if err := s.store.RecordAudit(ctx, &domain.AuditLog{
		ID:         id.New(),
		ProductID:  product.ID,
		ActorType:  "admin",
		ActorID:    req.CreatedBy,
		Action:     "batch.generate",
		TargetType: "key_batch",
		TargetID:   batchID,
		AfterJSON:  auditJSON,
		IP:         req.IP,
		CreatedAt:  now,
	}); err != nil {
		return nil, fmt.Errorf("record audit: %w", err)
	}

	return &GenerateBatchResult{Batch: batch, Sample: sample, Total: len(keys)}, nil
}

func (s *BatchService) ExportCSV(ctx context.Context, batchID, adminID, ip string, w io.Writer) (int, error) {
	batch, err := s.store.GetBatch(ctx, batchID)
	if err != nil {
		return 0, fmt.Errorf("get batch: %w", err)
	}
	product, err := s.store.GetProduct(ctx, batch.ProductID)
	if err != nil {
		return 0, fmt.Errorf("get product: %w", err)
	}
	sku, err := s.store.GetSKU(ctx, batch.SKUID)
	if err != nil {
		return 0, fmt.Errorf("get sku: %w", err)
	}
	tpl, err := s.store.GetKeyTemplate(ctx, batch.TemplateID)
	if err != nil {
		return 0, fmt.Errorf("get template: %w", err)
	}
	keys, err := s.store.ListKeysByBatch(ctx, batchID)
	if err != nil {
		return 0, fmt.Errorf("list keys: %w", err)
	}

	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"密钥", "SKU", "批次", "模板", "生成时间"}); err != nil {
		return 0, err
	}
	for _, k := range keys {
		plain, err := s.cipher.Decrypt(k.KeyCiphertext, crypto.KeyAAD(k.ProductID, k.ID))
		if err != nil {
			return 0, fmt.Errorf("decrypt key %s: %w", k.ID, err)
		}
		pretty := domain.Format(string(plain), len(product.KeyPrefix))
		if err := cw.Write([]string{pretty, sku.Code, batch.ID, tpl.Name, batch.CreatedAt.Format(time.RFC3339)}); err != nil {
			return 0, err
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return 0, err
	}

	now := s.now()
	if err := s.store.InsertCardPoolExport(ctx, &domain.CardPoolExport{
		ID:         id.New(),
		BatchID:    batchID,
		Count:      len(keys),
		ExportedBy: adminID,
		IP:         ip,
		CreatedAt:  now,
	}); err != nil {
		return 0, fmt.Errorf("record card export: %w", err)
	}
	auditJSON, _ := json.Marshal(map[string]any{"count": len(keys)})
	if err := s.store.RecordAudit(ctx, &domain.AuditLog{
		ID:         id.New(),
		ProductID:  batch.ProductID,
		ActorType:  "admin",
		ActorID:    adminID,
		Action:     "batch.export",
		TargetType: "key_batch",
		TargetID:   batchID,
		AfterJSON:  auditJSON,
		IP:         ip,
		CreatedAt:  now,
	}); err != nil {
		return 0, fmt.Errorf("record audit: %w", err)
	}
	return len(keys), nil
}
