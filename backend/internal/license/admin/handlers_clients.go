package admin

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/platform/httpx"
	"handwriting/web/backend/internal/platform/id"
)

type clientDTO struct {
	ID         string     `json:"id"`
	ProductID  string     `json:"product_id"`
	Name       string     `json:"name"`
	ClientID   string     `json:"client_id"`
	Status     string     `json:"status"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

func toClientDTO(c *domain.ServiceClient) clientDTO {
	return clientDTO{ID: c.ID, ProductID: c.ProductID, Name: c.Name, ClientID: c.ClientID,
		Status: c.Status, LastUsedAt: c.LastUsedAt, CreatedAt: c.CreatedAt}
}

func (h *Handlers) ListClients(w http.ResponseWriter, r *http.Request) {
	productID := chi.URLParam(r, "id")
	clients, err := h.store.ListServiceClients(r.Context(), productID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询调用方失败")
		return
	}
	out := make([]clientDTO, 0, len(clients))
	for _, c := range clients {
		out = append(out, toClientDTO(c))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handlers) CreateClient(w http.ResponseWriter, r *http.Request) {
	productID := chi.URLParam(r, "id")
	if _, err := h.store.GetProduct(r.Context(), productID); err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "产品不存在")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "name 必填")
		return
	}
	clientID, err := randomToken(16)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "生成凭据失败")
		return
	}
	secret, err := randomToken(32)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "生成凭据失败")
		return
	}
	now := h.now()
	c := &domain.ServiceClient{
		ID: id.New(), ProductID: productID, Name: name, ClientID: clientID,
		SecretHash: h.hasher.Hash(secret), Status: "active", CreatedAt: now,
	}
	if err := h.store.CreateServiceClient(r.Context(), c); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "CREATE_FAILED", "创建调用方失败")
		return
	}
	_ = h.audit(r.Context(), r, productID, "client.create", "service_client", c.ID, nil, toClientDTO(c))
	httpx.JSON(w, http.StatusCreated, map[string]any{
		"client":  toClientDTO(c),
		"secret":  secret,
		"warning": "secret 仅显示一次，请立即保存",
	})
}

func (h *Handlers) RotateClientSecret(w http.ResponseWriter, r *http.Request) {
	idParam := chi.URLParam(r, "id")
	c, err := h.store.GetServiceClientByID(r.Context(), idParam)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "调用方不存在")
		return
	}
	secret, err := randomToken(32)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "生成凭据失败")
		return
	}
	if err := h.store.SetServiceClientSecret(r.Context(), idParam, h.hasher.Hash(secret)); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "轮换失败")
		return
	}
	_ = h.audit(r.Context(), r, c.ProductID, "client.rotate", "service_client", c.ID, nil, map[string]any{"rotated": true})
	httpx.JSON(w, http.StatusOK, map[string]any{
		"secret":  secret,
		"warning": "旧 secret 已失效，请立即更新调用方",
	})
}

func (h *Handlers) SetClientStatus(w http.ResponseWriter, r *http.Request) {
	idParam := chi.URLParam(r, "id")
	c, err := h.store.GetServiceClientByID(r.Context(), idParam)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "调用方不存在")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := httpx.Decode(r, &req); err != nil || (req.Status != "active" && req.Status != "disabled") {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "status 必须是 active 或 disabled")
		return
	}
	if err := h.store.SetServiceClientStatus(r.Context(), idParam, req.Status); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "更新失败")
		return
	}
	c.Status = req.Status
	_ = h.audit(r.Context(), r, c.ProductID, "client.status", "service_client", c.ID, nil, map[string]any{"status": req.Status})
	httpx.JSON(w, http.StatusOK, toClientDTO(c))
}
