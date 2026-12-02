package admin

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/platform/httpx"
	"handwriting/web/backend/internal/platform/id"
)

func (h *Handlers) ListAdmins(w http.ResponseWriter, r *http.Request) {
	admins, err := h.store.ListAdmins(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "查询管理员失败")
		return
	}
	out := make([]adminDTO, 0, len(admins))
	for _, a := range admins {
		out = append(out, toAdminDTO(a))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handlers) CreateAdmin(w http.ResponseWriter, r *http.Request) {
	actor, _ := AdminFromContext(r.Context())
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || len(req.Password) < 12 {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "用户名必填，密码至少 12 位")
		return
	}
	role := domain.AdminRole(req.Role)
	if !validRole(role) {
		httpx.Error(w, http.StatusBadRequest, "INVALID_ROLE", "角色无效")
		return
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "生成密码失败")
		return
	}
	now := h.now()
	a := &domain.AdminUser{ID: id.New(), Username: req.Username, PasswordHash: hash,
		Role: role, Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := h.store.CreateAdmin(r.Context(), a); err != nil {
		httpx.Error(w, http.StatusConflict, "CREATE_FAILED", "创建失败，用户名可能已存在")
		return
	}
	if actor != nil {
		_ = h.audit(r.Context(), r, "", "admin.create", "admin_user", a.ID, nil, toAdminDTO(a))
	}
	httpx.JSON(w, http.StatusCreated, toAdminDTO(a))
}

func (h *Handlers) SetAdminStatus(w http.ResponseWriter, r *http.Request) {
	actor, _ := AdminFromContext(r.Context())
	idParam := chi.URLParam(r, "id")
	target, err := h.store.GetAdminByID(r.Context(), idParam)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "管理员不存在")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := httpx.Decode(r, &req); err != nil || (req.Status != "active" && req.Status != "disabled") {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "status 必须是 active 或 disabled")
		return
	}
	if req.Status == "disabled" && actor != nil && actor.ID == target.ID {
		httpx.Error(w, http.StatusBadRequest, "SELF_DISABLE", "不能禁用自己的账号")
		return
	}
	if req.Status == "disabled" && target.Role == domain.RoleSuperAdmin {
		n, err := h.store.CountActiveSuperAdmins(r.Context())
		if err != nil || n <= 1 {
			httpx.Error(w, http.StatusBadRequest, "LAST_SUPER_ADMIN", "不能禁用最后一个超级管理员")
			return
		}
	}
	before := toAdminDTO(target)
	if err := h.store.SetAdminStatus(r.Context(), idParam, req.Status); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "更新失败")
		return
	}
	target.Status = req.Status
	_ = h.audit(r.Context(), r, "", "admin.status", "admin_user", target.ID, before, toAdminDTO(target))
	httpx.JSON(w, http.StatusOK, toAdminDTO(target))
}

func (h *Handlers) ResetAdminPassword(w http.ResponseWriter, r *http.Request) {
	idParam := chi.URLParam(r, "id")
	target, err := h.store.GetAdminByID(r.Context(), idParam)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "管理员不存在")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &req); err != nil || len(req.Password) < 12 {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "密码至少 12 位")
		return
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "生成密码失败")
		return
	}
	if err := h.store.SetAdminPassword(r.Context(), idParam, hash); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "更新密码失败")
		return
	}
	_ = h.audit(r.Context(), r, "", "admin.reset_password", "admin_user", target.ID, nil, nil)
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handlers) ResetAdminTOTP(w http.ResponseWriter, r *http.Request) {
	idParam := chi.URLParam(r, "id")
	target, err := h.store.GetAdminByID(r.Context(), idParam)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "NOT_FOUND", "管理员不存在")
		return
	}
	if err := h.store.SetAdminTOTP(r.Context(), idParam, nil); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "重置 2FA 失败")
		return
	}
	_ = h.audit(r.Context(), r, "", "admin.reset_totp", "admin_user", target.ID, nil, nil)
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

func validRole(role domain.AdminRole) bool {
	switch role {
	case domain.RoleSuperAdmin, domain.RoleOperator, domain.RoleSupport, domain.RoleAuditor:
		return true
	default:
		return false
	}
}

func (h *Handlers) GetSettings(w http.ResponseWriter, r *http.Request) {
	productID := strings.TrimSpace(r.URL.Query().Get("product_id"))
	scope := "product"
	if productID == "" {
		scope = "global"
	}
	values, err := h.store.LoadSettings(r.Context(), scope, productID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "读取设置失败")
		return
	}
	out := make(map[string]json.RawMessage, len(values))
	for k, v := range values {
		out[k] = json.RawMessage(v)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"scope": scope, "product_id": productID, "settings": out})
}

var allowedSettings = map[string]bool{
	"default_daily_export_cap":  true,
	"default_daily_page_cap":    true,
	"default_max_pages_per_job": true,
	"pdf_ttl_hours":             true,
	"asset_ttl_hours":           true,
	"png_watermark":             true,
	"paid_pdf_watermark":        true,
}

func (h *Handlers) PutSettings(w http.ResponseWriter, r *http.Request) {
	admin, ok := AdminFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}
	productID := strings.TrimSpace(r.URL.Query().Get("product_id"))
	scope := "product"
	if productID == "" {
		scope = "global"
	}
	var req struct {
		Settings map[string]json.RawMessage `json:"settings"`
	}
	if err := httpx.Decode(r, &req); err != nil || len(req.Settings) == 0 {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "settings 必填")
		return
	}
	for key, value := range req.Settings {
		if !allowedSettings[key] {
			httpx.Error(w, http.StatusBadRequest, "INVALID_SETTING", "未知设置项: "+key)
			return
		}
		if !json.Valid(value) {
			httpx.Error(w, http.StatusBadRequest, "INVALID_SETTING", "设置值必须是合法 JSON")
			return
		}
		if err := h.store.SaveSetting(r.Context(), scope, productID, key, value, admin.ID); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "保存设置失败")
			return
		}
	}
	_ = h.audit(r.Context(), r, productID, "settings.update", "settings", productID, nil, req.Settings)
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}
