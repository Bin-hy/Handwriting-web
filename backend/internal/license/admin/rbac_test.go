package admin

import (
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
	}
	for _, tc := range cases {
		if got := HasPermission(tc.role, tc.perm); got != tc.want {
			t.Fatalf("%s / %s = %v, want %v", tc.role, tc.perm, got, tc.want)
		}
	}
}
