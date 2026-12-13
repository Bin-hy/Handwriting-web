package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/license/fontcat"
	"handwriting/web/backend/internal/license/service"
	"handwriting/web/backend/internal/license/store"
	keycrypto "handwriting/web/backend/internal/platform/crypto"
	"handwriting/web/backend/internal/platform/id"

	goredis "github.com/redis/go-redis/v9"
)

type Handlers struct {
	store         *store.Store
	batch         *service.BatchService
	hasher        *keycrypto.Hasher
	rdb           *goredis.Client
	jobStream     string
	resultStream  string
	renderGroup   string
	fonts         *service.FontService
	fontObjects   fontcat.FontStore
	publicAPIBase string
	now           func() time.Time
}

func NewHandlers(st *store.Store, batch *service.BatchService, hasher *keycrypto.Hasher, rdb *goredis.Client, jobStream, resultStream, renderGroup string, fonts *service.FontService, fontObjects fontcat.FontStore, publicAPIBase string) *Handlers {
	return &Handlers{
		store: st, batch: batch, hasher: hasher, rdb: rdb,
		jobStream: jobStream, resultStream: resultStream, renderGroup: renderGroup,
		fonts: fonts, fontObjects: fontObjects, publicAPIBase: publicAPIBase,
		now: func() time.Time { return time.Now().UTC() },
	}
}

func (h *Handlers) audit(ctx context.Context, r *http.Request, productID, action, targetType, targetID string, before, after any) error {
	admin, ok := AdminFromContext(ctx)
	if !ok {
		return fmt.Errorf("missing admin context")
	}
	var beforeJSON, afterJSON []byte
	if before != nil {
		beforeJSON, _ = json.Marshal(before)
	}
	if after != nil {
		afterJSON, _ = json.Marshal(after)
	}
	return h.store.RecordAudit(ctx, &domain.AuditLog{
		ID:         id.New(),
		ProductID:  productID,
		ActorType:  "admin",
		ActorID:    admin.ID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		BeforeJSON: beforeJSON,
		AfterJSON:  afterJSON,
		IP:         clientIP(r),
		CreatedAt:  h.now(),
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func queryInt(r *http.Request, name string, def int) int {
	v := strings.TrimSpace(r.URL.Query().Get(name))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func (h *Handlers) resolveProductID(ctx context.Context, r *http.Request) (string, error) {
	if v := strings.TrimSpace(r.URL.Query().Get("product_id")); v != "" {
		return v, nil
	}
	products, err := h.store.ListProducts(ctx)
	if err != nil {
		return "", err
	}
	if len(products) == 1 {
		return products[0].ID, nil
	}
	return "", fmt.Errorf("product_id is required")
}

func (h *Handlers) requireAdmin(w http.ResponseWriter, r *http.Request) (*domain.AdminUser, bool) {
	admin, ok := AdminFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, false
	}
	return admin, true
}
