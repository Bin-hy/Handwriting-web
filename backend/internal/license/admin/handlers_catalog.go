package admin

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/license/service"
	"handwriting/web/backend/internal/platform/httpx"
	"handwriting/web/backend/internal/platform/id"
)

type productDTO struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	KeyPrefix string    `json:"key_prefix"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

func toProductDTO(p *domain.Product) productDTO {
	return productDTO{ID: p.ID, Code: p.Code, Name: p.Name, KeyPrefix: p.KeyPrefix, Status: p.Status, CreatedAt: p.CreatedAt}
}

type skuDTO struct {
	ID         string    `json:"id"`
	ProductID  string    `json:"product_id"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	PriceCents int       `json:"price_cents"`
	Currency   string    `json:"currency"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
}

func toSKUDTO(s *domain.SKU) skuDTO {
	return skuDTO{ID: s.ID, ProductID: s.ProductID, Code: s.Code, Name: s.Name, PriceCents: s.PriceCents, Currency: s.Currency, Status: s.Status, CreatedAt: s.CreatedAt}
}

type templateDTO struct {
	ID             string    `json:"id"`
	ProductID      string    `json:"product_id"`
	Name           string    `json:"name"`
	QuotaKind      string    `json:"quota_kind"`
	ValidityDays   *int      `json:"validity_days,omitempty"`
	MaxUses        *int64    `json:"max_uses,omitempty"`
	DailyExportCap int       `json:"daily_export_cap"`
	DailyPageCap   int       `json:"daily_page_cap"`
	MaxPagesPerJob int       `json:"max_pages_per_job"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
}

func toTemplateDTO(t *domain.KeyTemplate) templateDTO {
	return templateDTO{
		ID: t.ID, ProductID: t.ProductID, Name: t.Name, QuotaKind: string(t.QuotaKind),
		ValidityDays: t.ValidityDays, MaxUses: t.MaxUses, DailyExportCap: t.DailyExportCap,
		DailyPageCap: t.DailyPageCap, MaxPagesPerJob: t.MaxPagesPerJob, Status: t.Status, CreatedAt: t.CreatedAt,
	}
}

type batchDTO struct {
	ID         string    `json:"id"`
	ProductID  string    `json:"product_id"`
	SKUID      string    `json:"sku_id"`
	TemplateID string    `json:"template_id"`
	Quantity   int       `json:"quantity"`
	Note       string    `json:"note"`
	Status     string    `json:"status"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
}

func toBatchDTO(b *domain.KeyBatch) batchDTO {
	return batchDTO{ID: b.ID, ProductID: b.ProductID, SKUID: b.SKUID, TemplateID: b.TemplateID,
		Quantity: b.Quantity, Note: b.Note, Status: string(b.Status), CreatedBy: b.CreatedBy, CreatedAt: b.CreatedAt}
}

func (h *Handlers) ListProducts(w http.ResponseWriter, r *http.Request) {
	products, err := h.store.ListProducts(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询产品失败")
		return
	}
	out := make([]productDTO, 0, len(products))
	for _, p := range products {
		out = append(out, toProductDTO(p))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handlers) CreateProduct(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code      string `json:"code"`
		Name      string `json:"name"`
		KeyPrefix string `json:"key_prefix"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	req.Code = strings.ToLower(strings.TrimSpace(req.Code))
	req.Name = strings.TrimSpace(req.Name)
	req.KeyPrefix = strings.ToUpper(strings.TrimSpace(req.KeyPrefix))
	if req.Code == "" || req.Name == "" {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "code 与 name 必填")
		return
	}
	if err := domain.ValidatePrefix(req.KeyPrefix); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_PREFIX", "密钥前缀必须是 2-4 位 Crockford 字符")
		return
	}
	now := h.now()
	p := &domain.Product{ID: id.New(), Code: req.Code, Name: req.Name, KeyPrefix: req.KeyPrefix, Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := h.store.CreateProduct(r.Context(), p); err != nil {
		httpx.Error(w, http.StatusConflict, "CREATE_FAILED", "创建产品失败，code 或前缀可能已存在")
		return
	}
	_ = h.audit(r.Context(), r, p.ID, "product.create", "product", p.ID, nil, toProductDTO(p))
	httpx.JSON(w, http.StatusCreated, toProductDTO(p))
}

func (h *Handlers) UpdateProduct(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p, err := h.store.GetProduct(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "产品不存在")
		return
	}
	before := toProductDTO(p)
	var req struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		p.Name = strings.TrimSpace(req.Name)
	}
	if req.Status != "" {
		if req.Status != "active" && req.Status != "disabled" {
			httpx.Error(w, http.StatusBadRequest, "INVALID_STATUS", "状态必须是 active 或 disabled")
			return
		}
		p.Status = req.Status
	}
	if err := h.store.UpdateProduct(r.Context(), p); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "更新产品失败")
		return
	}
	_ = h.audit(r.Context(), r, p.ID, "product.update", "product", p.ID, before, toProductDTO(p))
	httpx.JSON(w, http.StatusOK, toProductDTO(p))
}

func (h *Handlers) ListSKUs(w http.ResponseWriter, r *http.Request) {
	productID := chi.URLParam(r, "id")
	skus, err := h.store.ListSKUs(r.Context(), productID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询 SKU 失败")
		return
	}
	out := make([]skuDTO, 0, len(skus))
	for _, s := range skus {
		out = append(out, toSKUDTO(s))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handlers) CreateSKU(w http.ResponseWriter, r *http.Request) {
	productID := chi.URLParam(r, "id")
	if _, err := h.store.GetProduct(r.Context(), productID); err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "产品不存在")
		return
	}
	var req struct {
		Code       string `json:"code"`
		Name       string `json:"name"`
		PriceCents int    `json:"price_cents"`
		Currency   string `json:"currency"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	req.Code = strings.TrimSpace(req.Code)
	req.Name = strings.TrimSpace(req.Name)
	if req.Code == "" || req.Name == "" {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "code 与 name 必填")
		return
	}
	if req.Currency == "" {
		req.Currency = "CNY"
	}
	now := h.now()
	s := &domain.SKU{ID: id.New(), ProductID: productID, Code: req.Code, Name: req.Name,
		PriceCents: req.PriceCents, Currency: req.Currency, Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := h.store.CreateSKU(r.Context(), s); err != nil {
		httpx.Error(w, http.StatusConflict, "CREATE_FAILED", "创建 SKU 失败，code 可能已存在")
		return
	}
	_ = h.audit(r.Context(), r, productID, "sku.create", "sku", s.ID, nil, toSKUDTO(s))
	httpx.JSON(w, http.StatusCreated, toSKUDTO(s))
}

func (h *Handlers) UpdateSKU(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	s, err := h.store.GetSKU(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "SKU 不存在")
		return
	}
	before := toSKUDTO(s)
	var req struct {
		Name       string `json:"name"`
		PriceCents int    `json:"price_cents"`
		Status     string `json:"status"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		s.Name = strings.TrimSpace(req.Name)
	}
	if req.PriceCents >= 0 {
		s.PriceCents = req.PriceCents
	}
	if req.Status == "active" || req.Status == "disabled" {
		s.Status = req.Status
	}
	if err := h.store.UpdateSKU(r.Context(), s); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "更新 SKU 失败")
		return
	}
	_ = h.audit(r.Context(), r, s.ProductID, "sku.update", "sku", s.ID, before, toSKUDTO(s))
	httpx.JSON(w, http.StatusOK, toSKUDTO(s))
}

func (h *Handlers) ListTemplates(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	templates, err := h.store.ListKeyTemplates(r.Context(), productID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询模板失败")
		return
	}
	out := make([]templateDTO, 0, len(templates))
	for _, t := range templates {
		out = append(out, toTemplateDTO(t))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

type templateRequest struct {
	ProductID      string `json:"product_id"`
	Name           string `json:"name"`
	QuotaKind      string `json:"quota_kind"`
	ValidityDays   *int   `json:"validity_days"`
	MaxUses        *int64 `json:"max_uses"`
	DailyExportCap int    `json:"daily_export_cap"`
	DailyPageCap   int    `json:"daily_page_cap"`
	MaxPagesPerJob int    `json:"max_pages_per_job"`
	Status         string `json:"status"`
}

func (req templateRequest) toDomain() (*domain.KeyTemplate, error) {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	kind := domain.QuotaKind(req.QuotaKind)
	tpl := &domain.KeyTemplate{
		Name: req.Name, QuotaKind: kind, DailyExportCap: req.DailyExportCap,
		DailyPageCap: req.DailyPageCap, MaxPagesPerJob: req.MaxPagesPerJob,
	}
	switch kind {
	case domain.QuotaOneTime:
		one := int64(1)
		tpl.MaxUses = &one
		if req.ValidityDays != nil {
			return nil, fmt.Errorf("一次性模板不能设置有效期")
		}
	case domain.QuotaLimitedUses:
		if req.MaxUses == nil || *req.MaxUses <= 0 {
			return nil, fmt.Errorf("限次模板需要 max_uses")
		}
		tpl.MaxUses = req.MaxUses
		if req.ValidityDays != nil {
			return nil, fmt.Errorf("限次模板不能设置有效期")
		}
	case domain.QuotaLimitedTime:
		if req.ValidityDays == nil || *req.ValidityDays <= 0 {
			return nil, fmt.Errorf("限时模板需要 validity_days")
		}
		tpl.ValidityDays = req.ValidityDays
	case domain.QuotaCombo:
		if req.ValidityDays == nil || *req.ValidityDays <= 0 || req.MaxUses == nil || *req.MaxUses <= 0 {
			return nil, fmt.Errorf("组合模板需要 validity_days 与 max_uses")
		}
		tpl.ValidityDays = req.ValidityDays
		tpl.MaxUses = req.MaxUses
	default:
		return nil, fmt.Errorf("未知额度类型")
	}
	if tpl.DailyExportCap <= 0 || tpl.DailyPageCap <= 0 || tpl.MaxPagesPerJob <= 0 {
		return nil, fmt.Errorf("每日上限与单任务页数必须大于 0")
	}
	if req.Status == "" {
		tpl.Status = "active"
	} else {
		tpl.Status = req.Status
	}
	return tpl, nil
}

func (h *Handlers) CreateTemplate(w http.ResponseWriter, r *http.Request) {
	var req templateRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	tpl, err := req.toDomain()
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_TEMPLATE", err.Error())
		return
	}
	productID := strings.TrimSpace(req.ProductID)
	if productID == "" {
		productID, err = h.resolveProductID(r.Context(), r)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
			return
		}
	}
	if _, err := h.store.GetProduct(r.Context(), productID); err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "产品不存在")
		return
	}
	now := h.now()
	tpl.ID = id.New()
	tpl.ProductID = productID
	tpl.CreatedAt = now
	tpl.UpdatedAt = now
	if err := h.store.CreateKeyTemplate(r.Context(), tpl); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "CREATE_FAILED", "创建模板失败")
		return
	}
	_ = h.audit(r.Context(), r, productID, "template.create", "key_template", tpl.ID, nil, toTemplateDTO(tpl))
	httpx.JSON(w, http.StatusCreated, toTemplateDTO(tpl))
}

func (h *Handlers) UpdateTemplate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	tpl, err := h.store.GetKeyTemplate(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "模板不存在")
		return
	}
	before := toTemplateDTO(tpl)
	var req templateRequest
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	updated, err := req.toDomain()
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_TEMPLATE", err.Error())
		return
	}
	updated.ID = tpl.ID
	updated.ProductID = tpl.ProductID
	updated.CreatedAt = tpl.CreatedAt
	updated.UpdatedAt = h.now()
	if err := h.store.UpdateKeyTemplate(r.Context(), updated); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "更新模板失败")
		return
	}
	_ = h.audit(r.Context(), r, tpl.ProductID, "template.update", "key_template", tpl.ID, before, toTemplateDTO(updated))
	httpx.JSON(w, http.StatusOK, toTemplateDTO(updated))
}

func (h *Handlers) ListBatches(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	limit := queryInt(r, "limit", 50)
	offset := queryInt(r, "offset", 0)
	batches, err := h.store.ListKeyBatches(r.Context(), productID, limit, offset)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询批次失败")
		return
	}
	out := make([]batchDTO, 0, len(batches))
	for _, b := range batches {
		out = append(out, toBatchDTO(b))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handlers) CreateBatch(w http.ResponseWriter, r *http.Request) {
	admin, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		ProductID  string `json:"product_id"`
		SKUID      string `json:"sku_id"`
		TemplateID string `json:"template_id"`
		Quantity   int    `json:"quantity"`
		Note       string `json:"note"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	productID := strings.TrimSpace(req.ProductID)
	if productID == "" {
		var err error
		productID, err = h.resolveProductID(r.Context(), r)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
			return
		}
	}
	res, err := h.batch.Generate(r.Context(), service.GenerateBatchRequest{
		ProductID: productID, SKUID: req.SKUID, TemplateID: req.TemplateID,
		Quantity: req.Quantity, Note: strings.TrimSpace(req.Note),
		CreatedBy: admin.ID, IP: clientIP(r),
	})
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "GENERATE_FAILED", err.Error())
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{
		"batch": toBatchDTO(res.Batch), "sample": res.Sample, "total": res.Total,
	})
}

func (h *Handlers) GetBatch(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	b, err := h.store.GetBatch(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "批次不存在")
		return
	}
	counts, _ := h.store.CountKeysByBatch(r.Context(), id)
	httpx.JSON(w, http.StatusOK, map[string]any{"batch": toBatchDTO(b), "counts": counts})
}

func (h *Handlers) ExportBatch(w http.ResponseWriter, r *http.Request) {
	admin, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	var buf bytes.Buffer
	if _, err := h.batch.ExportCSV(r.Context(), id, admin.ID, clientIP(r), &buf); err != nil {
		if errors.Is(err, domain.ErrInvalidKey) {
			httpx.Error(w, http.StatusBadRequest, "EXPORT_FAILED", err.Error())
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "EXPORT_FAILED", err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"batch-%s.csv\"", id))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	_, _ = w.Write(buf.Bytes())
}
