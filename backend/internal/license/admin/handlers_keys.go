package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/license/store"
	"handwriting/web/backend/internal/platform/httpx"
)

var adminCST = time.FixedZone("CST", 8*3600)

type keyDTO struct {
	ID                  string     `json:"id"`
	ProductID           string     `json:"product_id"`
	BatchID             string     `json:"batch_id"`
	SKUID               string     `json:"sku_id"`
	KeyPrefix           string     `json:"key_prefix"`
	KeyLast4            string     `json:"key_last4"`
	Status              string     `json:"status"`
	RemainingUses       *int64     `json:"remaining_uses"`
	ExpiresAt           *time.Time `json:"expires_at"`
	DailyExportCap      int        `json:"daily_export_cap"`
	DailyPageCap        int        `json:"daily_page_cap"`
	MaxPagesPerJob      int        `json:"max_pages_per_job"`
	ActiveReservationID *string    `json:"active_reservation_id,omitempty"`
	SoldAt              *time.Time `json:"sold_at,omitempty"`
	SoldSource          string     `json:"sold_source,omitempty"`
	SoldOrderID         *string    `json:"sold_order_id,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

func toKeyDTO(k *domain.LicenseKey) keyDTO {
	return keyDTO{
		ID: k.ID, ProductID: k.ProductID, BatchID: k.BatchID, SKUID: k.SKUID,
		KeyPrefix: k.KeyPrefix, KeyLast4: k.KeyLast4, Status: string(k.Status),
		RemainingUses: k.RemainingUses, ExpiresAt: k.ExpiresAt,
		DailyExportCap: k.DailyExportCap, DailyPageCap: k.DailyPageCap, MaxPagesPerJob: k.MaxPagesPerJob,
		ActiveReservationID: k.ActiveReservationID,
		SoldAt:              k.SoldAt, SoldSource: k.SoldSource, SoldOrderID: k.SoldOrderID,
		CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
	}
}

func (h *Handlers) ListKeys(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	limit := queryInt(r, "limit", 50)
	offset := queryInt(r, "offset", 0)
	filter := store.KeyFilter{
		ProductID:  productID,
		Status:     strings.TrimSpace(r.URL.Query().Get("status")),
		BatchID:    strings.TrimSpace(r.URL.Query().Get("batch_id")),
		SKUID:      strings.TrimSpace(r.URL.Query().Get("sku_id")),
		TemplateID: strings.TrimSpace(r.URL.Query().Get("template_id")),
		Prefix:     strings.TrimSpace(r.URL.Query().Get("prefix")),
		Last4:      strings.TrimSpace(r.URL.Query().Get("last4")),
		Limit:      limit,
		Offset:     offset,
	}
	switch strings.TrimSpace(r.URL.Query().Get("sold")) {
	case "true":
		v := true
		filter.Sold = &v
	case "false":
		v := false
		filter.Sold = &v
	}
	keys, total, err := h.store.ListKeys(r.Context(), filter)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询密钥失败")
		return
	}
	out := make([]keyDTO, 0, len(keys))
	for _, k := range keys {
		out = append(out, toKeyDTO(k))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out, "total": total, "limit": limit, "offset": offset})
}

func (h *Handlers) GetKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	k, err := h.store.GetKeyByID(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "密钥不存在")
		return
	}
	httpx.JSON(w, http.StatusOK, toKeyDTO(k))
}

func (h *Handlers) RevokeKey(w http.ResponseWriter, r *http.Request) {
	admin, ok := AdminFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}
	id := chi.URLParam(r, "id")
	k, err := h.store.GetKeyByID(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "密钥不存在")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	before := toKeyDTO(k)
	if err := h.store.RevokeKey(r.Context(), id, admin.ID, strings.TrimSpace(req.Reason), h.now()); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "撤销失败")
		return
	}
	k.Status = domain.KeyStatusRevoked
	_ = h.audit(r.Context(), r, k.ProductID, "key.revoke", "license_key", id, before, toKeyDTO(k))
	httpx.JSON(w, http.StatusOK, toKeyDTO(k))
}

func (h *Handlers) ExtendKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	k, err := h.store.GetKeyByID(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "密钥不存在")
		return
	}
	var req struct {
		ExpiresAt string `json:"expires_at"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	var expires *time.Time
	if strings.TrimSpace(req.ExpiresAt) != "" {
		t, err := time.Parse(time.RFC3339, req.ExpiresAt)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "INVALID_TIME", "expires_at 必须是 RFC3339")
			return
		}
		v := t.UTC()
		expires = &v
	}
	before := toKeyDTO(k)
	if err := h.store.ExtendKey(r.Context(), id, expires); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "延期失败")
		return
	}
	k.ExpiresAt = expires
	k.Status = domain.KeyStatusActive
	_ = h.audit(r.Context(), r, k.ProductID, "key.extend", "license_key", id, before, toKeyDTO(k))
	httpx.JSON(w, http.StatusOK, toKeyDTO(k))
}

func (h *Handlers) AddKeyUses(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	k, err := h.store.GetKeyByID(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "密钥不存在")
		return
	}
	var req struct {
		Delta int64 `json:"delta"`
	}
	if err := httpx.Decode(r, &req); err != nil || req.Delta <= 0 || req.Delta > 10000 {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "delta 必须在 1-10000")
		return
	}
	before := toKeyDTO(k)
	if err := h.store.AddKeyUses(r.Context(), id, req.Delta); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "增加次数失败")
		return
	}
	if k.RemainingUses != nil {
		v := *k.RemainingUses + req.Delta
		k.RemainingUses = &v
	}
	if k.Status != domain.KeyStatusRevoked {
		k.Status = domain.KeyStatusActive
	}
	_ = h.audit(r.Context(), r, k.ProductID, "key.add_uses", "license_key", id, before, toKeyDTO(k))
	httpx.JSON(w, http.StatusOK, toKeyDTO(k))
}

func (h *Handlers) Dashboard(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	counts, err := h.store.CountKeysByStatus(r.Context(), productID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "统计失败")
		return
	}
	success, failed, err := h.store.CountTodayRedemptions(r.Context(), productID, h.now().In(adminCST))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "统计失败")
		return
	}
	available, err := h.store.ProductAvailableKeys(r.Context(), productID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "统计失败")
		return
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	rate := 0.0
	if success+failed > 0 {
		rate = float64(success) / float64(success+failed)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"keys":       counts,
		"total_keys": total,
		"today":      map[string]any{"success": success, "failed": failed, "success_rate": rate},
		"card_pool":  map[string]any{"available": available},
	})
}

type auditDTO struct {
	ID         string          `json:"id"`
	ProductID  string          `json:"product_id"`
	ActorType  string          `json:"actor_type"`
	ActorID    string          `json:"actor_id"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Before     json.RawMessage `json:"before,omitempty"`
	After      json.RawMessage `json:"after,omitempty"`
	IP         string          `json:"ip"`
	CreatedAt  time.Time       `json:"created_at"`
}

func (h *Handlers) ListAudit(w http.ResponseWriter, r *http.Request) {
	targetID := strings.TrimSpace(r.URL.Query().Get("target_id"))
	productID := ""
	if targetID == "" {
		resolved, err := h.resolveProductID(r.Context(), r)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
			return
		}
		productID = resolved
	}
	limit := queryInt(r, "limit", 50)
	offset := queryInt(r, "offset", 0)
	logs, err := h.store.ListAudit(r.Context(), productID, targetID, limit, offset)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询审计失败")
		return
	}
	out := make([]auditDTO, 0, len(logs))
	for _, a := range logs {
		dto := auditDTO{ID: a.ID, ProductID: a.ProductID, ActorType: a.ActorType, ActorID: a.ActorID,
			Action: a.Action, TargetType: a.TargetType, TargetID: a.TargetID, IP: a.IP, CreatedAt: a.CreatedAt}
		if len(a.BeforeJSON) > 0 {
			dto.Before = json.RawMessage(a.BeforeJSON)
		}
		if len(a.AfterJSON) > 0 {
			dto.After = json.RawMessage(a.AfterJSON)
		}
		out = append(out, dto)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out, "limit": limit, "offset": offset})
}

type cardPoolRow struct {
	Batch           batchDTO `json:"batch"`
	Total           int      `json:"total"`
	Available       int      `json:"available"`
	Sold            int      `json:"sold"`
	ManualSold      int      `json:"manual_sold"`
	Revoked         int      `json:"revoked"`
	Exhausted       int      `json:"exhausted"`
	Expired         int      `json:"expired"`
	InventoryStatus string   `json:"inventory_status"`
}

func inventoryStatus(batchStatus domain.BatchStatus, inv *store.BatchInventory) string {
	if inv.Total > 0 && inv.Sold >= inv.Total {
		return string(domain.BatchSoldOut)
	}
	if inv.Sold > 0 {
		return string(domain.BatchPartialSold)
	}
	return string(batchStatus)
}

func (h *Handlers) ListCardPool(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	batches, err := h.store.ListKeyBatches(r.Context(), productID, 200, 0)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询卡密池失败")
		return
	}
	rows := make([]cardPoolRow, 0, len(batches))
	for _, b := range batches {
		inv, err := h.store.BatchInventory(r.Context(), b.ID)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "统计失败")
			return
		}
		rows = append(rows, cardPoolRow{
			Batch: toBatchDTO(b), Total: inv.Total, Available: inv.Available, Sold: inv.Sold,
			ManualSold: inv.ManualSold, Revoked: inv.Revoked, Exhausted: inv.Exhausted, Expired: inv.Expired,
			InventoryStatus: inventoryStatus(b.Status, inv),
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) MarkBatchUploaded(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "batchId")
	b, err := h.store.GetBatch(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "批次不存在")
		return
	}
	before := toBatchDTO(b)
	if err := h.store.UpdateBatchStatus(r.Context(), id, domain.BatchUploaded); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "更新批次失败")
		return
	}
	b.Status = domain.BatchUploaded
	_ = h.audit(r.Context(), r, b.ProductID, "batch.mark_uploaded", "key_batch", id, before, toBatchDTO(b))
	httpx.JSON(w, http.StatusOK, toBatchDTO(b))
}

func (h *Handlers) SupportLookup(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		httpx.Error(w, http.StatusBadRequest, "INVALID_QUERY", "请输入密钥片段或订单号")
		return
	}
	normalized := domain.Normalize(q)
	filter := store.KeyFilter{ProductID: productID, Limit: 20}
	if len(normalized) >= 4 {
		filter.Last4 = normalized[len(normalized)-4:]
	}
	if len(normalized) > 4 {
		filter.Prefix = normalized[:min(12, len(normalized))]
	}
	keys, _, err := h.store.ListKeys(r.Context(), filter)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询失败")
		return
	}
	out := make([]keyDTO, 0, len(keys))
	for _, k := range keys {
		out = append(out, toKeyDTO(k))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"keys": out})
}

type redemptionDTO struct {
	ID            string    `json:"id"`
	KeyID         string    `json:"key_id"`
	ReservationID string    `json:"reservation_id"`
	JobID         string    `json:"job_id"`
	IP            string    `json:"ip"`
	UserAgent     string    `json:"user_agent"`
	Pages         int       `json:"pages"`
	Status        string    `json:"status"`
	ErrorCode     *string   `json:"error_code,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

func (h *Handlers) ListRedemptions(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	limit := queryInt(r, "limit", 50)
	offset := queryInt(r, "offset", 0)
	items, err := h.store.ListRedemptions(r.Context(), productID, limit, offset)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询核销记录失败")
		return
	}
	out := make([]redemptionDTO, 0, len(items))
	for _, x := range items {
		out = append(out, redemptionDTO{ID: x.ID, KeyID: x.KeyID, ReservationID: x.ReservationID,
			JobID: x.JobID, IP: x.IP, UserAgent: x.UserAgent, Pages: x.Pages,
			Status: string(x.Status), ErrorCode: x.ErrorCode, CreatedAt: x.CreatedAt})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out, "limit": limit, "offset": offset})
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
