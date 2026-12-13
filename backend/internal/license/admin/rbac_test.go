package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"handwriting/web/backend/internal/license/domain"
)

func TestPermissionMatrix(t *testing.T) {
	cases := []struct {
		role domain.AdminRole
		perm Permission
		want bool
	}{
		{domain.RoleSuperAdmin, PermAdminManage, true},
		{domain.RoleSuperAdmin, PermKeyGenerate, true},
		{domain.RoleOperator, PermKeyGenerate, true},
		{domain.RoleOperator, PermAdminManage, false},
		{domain.RoleOperator, PermSettingsWrite, false},
		{domain.RoleSupport, PermSupportRead, true},
		{domain.RoleSupport, PermKeyGenerate, false},
		{domain.RoleAuditor, PermAuditRead, true},
		{domain.RoleAuditor, PermKeyRevoke, false},
		{domain.RoleSuperAdmin, PermAssetManage, true},
		{domain.RoleOperator, PermAssetManage, true},
		{domain.RoleSupport, PermAssetManage, false},
		{domain.RoleAuditor, PermAssetManage, false},
	}
	for _, tc := range cases {
		if got := HasPermission(tc.role, tc.perm); got != tc.want {
			t.Fatalf("%s / %s = %v, want %v", tc.role, tc.perm, got, tc.want)
		}
	}
}

func TestAssetManageRequire(t *testing.T) {
	cases := []struct {
		name string
		role domain.AdminRole
		set  bool
		want int
	}{
		{"anonymous", "", false, http.StatusUnauthorized},
		{"support", domain.RoleSupport, true, http.StatusForbidden},
		{"auditor", domain.RoleAuditor, true, http.StatusForbidden},
		{"operator", domain.RoleOperator, true, http.StatusOK},
		{"super_admin", domain.RoleSuperAdmin, true, http.StatusOK},
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/fonts", nil)
			if tc.set {
				req = req.WithContext(context.WithValue(req.Context(), adminCtxKey, &domain.AdminUser{Role: tc.role}))
			}
			rec := httptest.NewRecorder()
			Require(PermAssetManage)(next).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}
