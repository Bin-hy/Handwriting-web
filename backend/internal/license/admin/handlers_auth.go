package admin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/platform/httpx"
)

type AuthHandler struct {
	auth  *Auth
	audit func(ctx context.Context, r *http.Request, action, targetID string) error
}

func NewAuthHandler(auth *Auth, audit func(ctx context.Context, r *http.Request, action, targetID string) error) *AuthHandler {
	return &AuthHandler{auth: auth, audit: audit}
}

type adminDTO struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	Role        string     `json:"role"`
	Status      string     `json:"status"`
	TOTPEnabled bool       `json:"totp_enabled"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
}

func toAdminDTO(a *domain.AdminUser) adminDTO {
	return adminDTO{ID: a.ID, Username: a.Username, Role: string(a.Role), Status: a.Status,
		TOTPEnabled: len(a.TOTPSecretCiphertext) > 0, LastLoginAt: a.LastLoginAt}
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "用户名和密码必填")
		return
	}

	result, err := h.auth.Login(r.Context(), req.Username, req.Password, strings.TrimSpace(req.TOTPCode))
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if result.RequiresTOTP {
		httpx.JSON(w, http.StatusOK, map[string]any{"requires_totp": true})
		return
	}
	h.setSessionCookie(w, result.SessionID)
	httpx.JSON(w, http.StatusOK, map[string]any{
		"requires_totp": false,
		"csrf_token":    result.CSRF,
		"admin":         toAdminDTO(result.Admin),
	})
}

func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	admin, ok := AdminFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}
	sess, _ := SessionFromContext(r.Context())
	httpx.JSON(w, http.StatusOK, map[string]any{
		"admin":       toAdminDTO(admin),
		"csrf_token":  sess.CSRF,
		"permissions": PermissionsFor(admin.Role),
	})
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookie); err == nil {
		_ = h.auth.Logout(r.Context(), cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: h.auth.SecureCookie(), SameSite: h.auth.SameSite(),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandler) Reauth(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(SessionCookie)
	if err != nil {
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}
	var req struct {
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	token, err := h.auth.Reauth(r.Context(), cookie.Value, req.Password, strings.TrimSpace(req.TOTPCode))
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"reauth_token": token, "expires_in": 300})
}

func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	admin, ok := AdminFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}
	var req struct {
		NewPassword string `json:"new_password"`
	}
	if err := httpx.Decode(r, &req); err != nil || len(req.NewPassword) < 12 {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "新密码至少 12 位")
		return
	}
	if err := h.auth.ChangePassword(r.Context(), admin, req.NewPassword); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "更新密码失败")
		return
	}
	if h.audit != nil {
		_ = h.audit(r.Context(), r, "auth.change_password", admin.ID)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *AuthHandler) SetupTOTP(w http.ResponseWriter, r *http.Request) {
	admin, ok := AdminFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}
	url, err := h.auth.SetupTOTP(r.Context(), admin)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "生成 2FA 失败")
		return
	}
	if h.audit != nil {
		_ = h.audit(r.Context(), r, "totp.setup", admin.ID)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"otpauth_url": url})
}

func (h *AuthHandler) ConfirmTOTP(w http.ResponseWriter, r *http.Request) {
	admin, ok := AdminFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	if err := h.auth.ConfirmTOTP(r.Context(), admin, strings.TrimSpace(req.Code)); err != nil {
		writeAuthError(w, err)
		return
	}
	if h.audit != nil {
		_ = h.audit(r.Context(), r, "totp.confirm", admin.ID)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"enabled": true})
}

func (h *AuthHandler) DisableTOTP(w http.ResponseWriter, r *http.Request) {
	admin, ok := AdminFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "INVALID_BODY", "请求格式错误")
		return
	}
	if err := h.auth.DisableTOTP(r.Context(), admin, strings.TrimSpace(req.Code)); err != nil {
		writeAuthError(w, err)
		return
	}
	if h.audit != nil {
		_ = h.audit(r.Context(), r, "totp.disable", admin.ID)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"enabled": false})
}

func (h *AuthHandler) setSessionCookie(w http.ResponseWriter, sid string) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: sid, Path: "/",
		MaxAge: 8 * 3600, HttpOnly: true,
		Secure: h.auth.SecureCookie(), SameSite: h.auth.SameSite(),
	})
}

func writeAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		httpx.Error(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "用户名或密码错误")
	case errors.Is(err, ErrInvalidTOTP):
		httpx.Error(w, http.StatusUnauthorized, "INVALID_TOTP", "验证码错误")
	case errors.Is(err, ErrLocked):
		httpx.Error(w, http.StatusLocked, "ACCOUNT_LOCKED", "账号已锁定，请稍后再试")
	case errors.Is(err, ErrInactive):
		httpx.Error(w, http.StatusForbidden, "ACCOUNT_DISABLED", "账号已禁用")
	case errors.Is(err, ErrTOTPNotConfigured):
		httpx.Error(w, http.StatusBadRequest, "TOTP_NOT_CONFIGURED", "请先发起 2FA 绑定")
	case errors.Is(err, ErrNoSession):
		httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "会话已失效")
	default:
		httpx.Error(w, http.StatusInternalServerError, "INTERNAL", "服务内部错误")
	}
}
