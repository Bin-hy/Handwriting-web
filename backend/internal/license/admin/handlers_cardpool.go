package admin

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/license/store"
	"handwriting/web/backend/internal/platform/httpx"
)

type soldRequest struct {
	Count int `json:"count"`
}

func cardPoolResult(batchID, inventoryStatusValue string, marked int, inv *store.BatchInventory) map[string]any {
	return map[string]any{
		"batch_id":         batchID,
		"marked":           marked,
		"total":            inv.Total,
		"available":        inv.Available,
		"sold":             inv.Sold,
		"manual_sold":      inv.ManualSold,
		"revoked":          inv.Revoked,
		"exhausted":        inv.Exhausted,
		"expired":          inv.Expired,
		"inventory_status": inventoryStatusValue,
	}
}

func (h *Handlers) BackfillSold(w http.ResponseWriter, r *http.Request) {
	batchID := chi.URLParam(r, "batchId")
	b, err := h.store.GetBatch(r.Context(), batchID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "BATCH_NOT_FOUND", "批次不存在")
		return
	}
	var req soldRequest
	if err := httpx.Decode(r, &req); err != nil || req.Count <= 0 {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "count 必须是正整数")
		return
	}
	before, _ := h.store.BatchInventory(r.Context(), batchID)
	marked, err := h.store.MarkKeysSold(r.Context(), batchID, req.Count, h.now())
	if errors.Is(err, store.ErrInsufficientUnsold) {
		httpx.Error(w, http.StatusBadRequest, "INSUFFICIENT_UNSOLD", "可售数量不足，未做任何修改")
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "回填售出失败")
		return
	}
	after, err := h.store.BatchInventory(r.Context(), batchID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "统计失败")
		return
	}
	_ = h.audit(r.Context(), r, b.ProductID, "card_pool.backfill_sold", "key_batch", batchID, before, after)
	httpx.JSON(w, http.StatusOK, cardPoolResult(batchID, inventoryStatus(b.Status, after), marked, after))
}

func (h *Handlers) UnmarkSold(w http.ResponseWriter, r *http.Request) {
	batchID := chi.URLParam(r, "batchId")
	b, err := h.store.GetBatch(r.Context(), batchID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "BATCH_NOT_FOUND", "批次不存在")
		return
	}
	var req soldRequest
	if err := httpx.Decode(r, &req); err != nil || req.Count <= 0 {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "count 必须是正整数")
		return
	}
	before, _ := h.store.BatchInventory(r.Context(), batchID)
	unmarked, err := h.store.UnmarkManualSold(r.Context(), batchID, req.Count)
	if errors.Is(err, store.ErrInsufficientManualSold) {
		httpx.Error(w, http.StatusBadRequest, "INSUFFICIENT_MANUAL_SOLD", "可撤销的手工售出数量不足，未做任何修改")
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "撤销售出失败")
		return
	}
	after, err := h.store.BatchInventory(r.Context(), batchID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "统计失败")
		return
	}
	_ = h.audit(r.Context(), r, b.ProductID, "card_pool.unmark_sold", "key_batch", batchID, before, after)
	httpx.JSON(w, http.StatusOK, cardPoolResult(batchID, inventoryStatus(b.Status, after), unmarked, after))
}
