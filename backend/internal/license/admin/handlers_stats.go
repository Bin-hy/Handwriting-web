package admin

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"handwriting/web/backend/internal/platform/httpx"
)

const workerHeartbeatPrefix = "worker:heartbeat:"

type workerStat struct {
	Name       string    `json:"name"`
	LastSeen   time.Time `json:"last_seen"`
	AgeSeconds int64     `json:"age_seconds"`
	TTLSeconds int64     `json:"ttl_seconds"`
}

func (h *Handlers) Stats(w http.ResponseWriter, r *http.Request) {
	productID, err := h.resolveProductID(r.Context(), r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "PRODUCT_REQUIRED", "请指定 product_id")
		return
	}
	success, failed, err := h.store.CountTodayRedemptions(r.Context(), productID, h.now().In(adminCST))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "统计核销失败")
		return
	}

	jobs := int64(0)
	results := int64(0)
	pending := int64(0)
	if h.rdb != nil {
		jobs = h.rdb.XLen(r.Context(), h.jobStream).Val()
		results = h.rdb.XLen(r.Context(), h.resultStream).Val()
		if p, err := h.rdb.XPending(r.Context(), h.jobStream, h.renderGroup).Result(); err == nil && p != nil {
			pending = p.Count
		}
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"product_id":   productID,
		"generated_at": h.now(),
		"today":        map[string]any{"success": success, "failed": failed},
		"queue": map[string]any{
			"jobs":         jobs,
			"results":      results,
			"pending_jobs": pending,
			"render_group": h.renderGroup,
		},
		"workers": h.workerStats(r),
	})
}

func (h *Handlers) workerStats(r *http.Request) []workerStat {
	if h.rdb == nil {
		return []workerStat{}
	}
	keys, err := h.rdb.Keys(r.Context(), workerHeartbeatPrefix+"*").Result()
	if err != nil {
		return []workerStat{}
	}
	now := h.now()
	out := make([]workerStat, 0, len(keys))
	for _, key := range keys {
		raw, err := h.rdb.Get(r.Context(), key).Result()
		if err != nil {
			continue
		}
		ts, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			continue
		}
		last := time.Unix(ts, 0).UTC()
		age := int64(now.Sub(last).Seconds())
		if age < 0 {
			age = 0
		}
		ttl := int64(h.rdb.TTL(r.Context(), key).Val().Seconds())
		if ttl < 0 {
			ttl = 0
		}
		out = append(out, workerStat{
			Name:       strings.TrimPrefix(key, workerHeartbeatPrefix),
			LastSeen:   last,
			AgeSeconds: age,
			TTLSeconds: ttl,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
