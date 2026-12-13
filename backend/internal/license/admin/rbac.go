package admin

import (
	"context"
	"net/http"
	"strings"

	"handwriting/web/backend/internal/license/domain"
	"handwriting/web/backend/internal/platform/httpx"
)

type Permission string

const (
	PermKeyGenerate    Permission = "key.generate"
	PermKeyExport      Permission = "key.export"
	PermKeyRevoke      Permission = "key.revoke"
	PermOrderManage    Permission = "order.manage"
	PermAdminManage    Permission = "admin.manage"
	PermAuditRead      Permission = "audit.read"
	PermSupportRead    Permission = "support.read"
	PermProductManage  Permission = "product.manage"
	PermTemplateManage Permission = "template.manage"
	PermSettingsWrite  Permission = "settings.write"
	PermAssetManage    Permission = "asset.manage"
)

var rolePermissions = map[domain.AdminRole]map[Permission]bool{
	domain.RoleSuperAdmin: {
		PermKeyGenerate: true, PermKeyExport: true, PermKeyRevoke: true,
		PermOrderManage: true, PermAdminManage: true, PermAuditRead: true,
		PermSupportRead: true, PermProductManage: true, PermTemplateManage: true,
		PermSettingsWrite: true, PermAssetManage: true,
	},
	domain.RoleOperator: {
		PermKeyGenerate: true, PermKeyExport: true, PermKeyRevoke: true,
		PermOrderManage: true, PermAuditRead: true, PermSupportRead: true,
		PermTemplateManage: true, PermAssetManage: true,
	},
	domain.RoleSupport: {
		PermSupportRead: true,
	},
	domain.RoleAuditor: {
		PermAuditRead: true, PermSupportRead: true,
	},
}

func HasPermission(role domain.AdminRole, perm Permission) bool {
	return rolePermissions[role][perm]
}

func PermissionsFor(role domain.AdminRole) []string {
	set := rolePermissions[role]
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, string(p))
	}
	return out
}

type authCtxKey int

const (
	sessionCtxKey authCtxKey = iota
	adminCtxKey
)

func SessionFromContext(ctx context.Context) (*Session, bool) {
	v, ok := ctx.Value(sessionCtxKey).(*Session)
	return v, ok
}

func AdminFromContext(ctx context.Context) (*domain.AdminUser, bool) {
	v, ok := ctx.Value(adminCtxKey).(*domain.AdminUser)
	return v, ok
}

func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(SessionCookie)
		if err != nil || cookie.Value == "" {
			httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
			return
		}
		admin, sess, err := a.Me(r.Context(), cookie.Value)
		if err != nil {
			httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "会话已失效")
			return
		}
		ctx := context.WithValue(r.Context(), sessionCtxKey, sess)
		ctx = context.WithValue(ctx, adminCtxKey, admin)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func CSRFMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		sess, ok := SessionFromContext(r.Context())
		if !ok {
			httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
			return
		}
		token := r.Header.Get("X-CSRF-Token")
		if token == "" || token != sess.CSRF {
			httpx.Error(w, http.StatusForbidden, "CSRF_FAILED", "CSRF 校验失败")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func Require(perm Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			admin, ok := AdminFromContext(r.Context())
			if !ok {
				httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
				return
			}
			if !HasPermission(admin.Role, perm) {
				httpx.Error(w, http.StatusForbidden, "FORBIDDEN", "没有权限执行该操作")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func RequireReauth(a *Auth) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			admin, ok := AdminFromContext(r.Context())
			if !ok {
				httpx.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
				return
			}
			token := strings.TrimSpace(r.Header.Get("X-Reauth-Token"))
			if !a.CheckReauth(r.Context(), admin.ID, token) {
				httpx.Error(w, http.StatusForbidden, "REAUTH_REQUIRED", "请重新验证身份")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
