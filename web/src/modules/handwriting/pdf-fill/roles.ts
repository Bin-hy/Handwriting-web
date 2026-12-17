/** 高亮颜色 → 角色草稿归并（纯函数）。沿用现有约定：roleId=1 为打印体，手写角色 roleId >= 2。 */
import type { PdfFillRoleDraft } from "./types";

export const PRINTED_ROLE_ID = 1;
export const FIRST_HIGHLIGHT_ROLE_ID = 2;

function normalizeColor(highlight: string | null | undefined): string | null {
  const v = (highlight ?? "").trim().toLowerCase();
  return v ? v : null;
}

/** 下一可用手写角色 ID（基于现有草稿最大值 + 1，至少为 2）。 */
export function nextHighlightRoleId(roles: readonly PdfFillRoleDraft[]): number {
  let max = FIRST_HIGHLIGHT_ROLE_ID - 1;
  for (const r of roles) max = Math.max(max, r.roleId);
  return Math.max(FIRST_HIGHLIGHT_ROLE_ID, max + 1);
}

/**
 * 按高亮色归并到角色草稿：已存在同色角色则复用，否则追加 roleId>=2 的新角色。
 * 不修改入参，返回新数组与角色 ID。
 */
export function resolveHighlightRole(
  roles: readonly PdfFillRoleDraft[],
  highlight: string | null | undefined,
): { roles: PdfFillRoleDraft[]; roleId: number; created: boolean } {
  const color = normalizeColor(highlight);
  if (!color) return { roles: [...roles], roleId: 0, created: false };
  const existing = roles.find((r) => normalizeColor(r.highlight) === color && r.roleId >= FIRST_HIGHLIGHT_ROLE_ID);
  if (existing) return { roles: [...roles], roleId: existing.roleId, created: false };
  const roleId = nextHighlightRoleId(roles);
  return { roles: [...roles, { roleId, highlight: color }], roleId, created: true };
}
