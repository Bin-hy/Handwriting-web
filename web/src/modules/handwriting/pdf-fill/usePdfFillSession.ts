/** PDF 填空编辑器会话状态：区域增删改、角色草稿归并、打开/清理。 */
import { ref, shallowRef } from "vue";
import type {
  PdfFillPageBox,
  PdfFillRegion,
  PdfFillRegionSource,
  PdfFillRoleDraft,
} from "./types";
import { estimateFontSizePt, getPageBox, normalizeRegionRect } from "./coords";
import { PdfFillError, mapPdfOpenError, validatePageCount } from "./pickPdf";
import { resolveHighlightRole } from "./roles";

export interface AddRegionInput {
  page: number;
  x: number;
  y: number;
  w: number;
  h: number;
  text?: string;
  source: PdfFillRegionSource;
  fontSizePt?: number;
  lineSpacing?: number;
  highlight?: string | null;
  /** 未传时：有 highlight 按颜色自动归并 roleId>=2；无 highlight 为 0 */
  roleId?: number;
}

export interface UpdateRegionPatch {
  x?: number;
  y?: number;
  w?: number;
  h?: number;
  text?: string;
  fontSizePt?: number;
  lineSpacing?: number;
  highlight?: string | null;
  roleId?: number;
}

export function usePdfFillSession() {
  const fileName = ref("");
  const fileBytes = shallowRef<ArrayBuffer | null>(null);
  const pageCount = ref(0);
  const pages = ref<PdfFillPageBox[]>([]);
  const regions = ref<PdfFillRegion[]>([]);
  const roles = ref<PdfFillRoleDraft[]>([]);
  let seq = 0;
  let disposed = false;

  function assertAlive(): void {
    if (disposed) throw new PdfFillError("NO_SESSION_PDF");
  }

  /** 以给定页信息开启/重置会话（文件字节仅存内存）。 */
  function openSession(name: string, bytes: ArrayBuffer, pageBoxes: PdfFillPageBox[]): void {
    const pageErr = validatePageCount(pageBoxes.length);
    if (pageErr) throw pageErr;
    disposed = false;
    fileName.value = name;
    fileBytes.value = bytes;
    pageCount.value = pageBoxes.length;
    pages.value = pageBoxes;
    regions.value = [];
    roles.value = [];
    seq = 0;
  }

  /** 从上次应用快照恢复会话（区域与角色草稿深拷贝，ID 序号继续递增）。 */
  function restoreSession(
    name: string,
    bytes: ArrayBuffer,
    pageBoxes: PdfFillPageBox[],
    savedRegions: readonly PdfFillRegion[],
    savedRoles: readonly PdfFillRoleDraft[],
  ): void {
    openSession(name, bytes, pageBoxes);
    const cloned = savedRegions.map((r) => ({ ...r }));
    regions.value = cloned;
    roles.value = savedRoles.map((r) => ({ ...r }));
    seq = 0;
    for (const r of cloned) {
      const m = /^region-(\d+)$/.exec(r.id);
      if (m) seq = Math.max(seq, Number(m[1]));
    }
  }

  function resolvePageBox(page: number): PdfFillPageBox {
    const box = getPageBox(pages.value, page);
    if (!box) throw new PdfFillError("UNKNOWN", `页码 ${page + 1} 不存在`);
    return box;
  }

  function addRegion(input: AddRegionInput): PdfFillRegion {
    assertAlive();
    const box = resolvePageBox(input.page);
    const rect = normalizeRegionRect(input, box);
    const highlight = input.highlight?.trim().toLowerCase() || null;
    let roleId = input.roleId;
    if (roleId === undefined) {
      if (highlight) {
        const resolved = resolveHighlightRole(roles.value, highlight);
        roles.value = resolved.roles;
        roleId = resolved.roleId;
      } else {
        roleId = 0;
      }
    }
    const fontSizePt =
      input.fontSizePt && input.fontSizePt > 0
        ? input.fontSizePt
        : estimateFontSizePt(rect.h, 1);
    const region: PdfFillRegion = {
      id: `region-${++seq}`,
      page: input.page,
      ...rect,
      text: input.text ?? "",
      roleId,
      fontSizePt,
      source: input.source,
      highlight,
    };
    if (input.lineSpacing !== undefined) region.lineSpacing = input.lineSpacing;
    regions.value = [...regions.value, region];
    return region;
  }

  function addRegions(inputs: AddRegionInput[]): PdfFillRegion[] {
    return inputs.map((input) => addRegion(input));
  }

  function updateRegion(id: string, patch: UpdateRegionPatch): boolean {
    const idx = regions.value.findIndex((r) => r.id === id);
    if (idx < 0) return false;
    const cur = regions.value[idx];
    const box = resolvePageBox(cur.page);
    const geometryChanged =
      patch.x !== undefined || patch.y !== undefined || patch.w !== undefined || patch.h !== undefined;
    const rect = geometryChanged
      ? normalizeRegionRect(
          {
            x: patch.x ?? cur.x,
            y: patch.y ?? cur.y,
            w: patch.w ?? cur.w,
            h: patch.h ?? cur.h,
          },
          box,
        )
      : { x: cur.x, y: cur.y, w: cur.w, h: cur.h };
    const next: PdfFillRegion = { ...cur, ...rect };
    if (patch.text !== undefined) next.text = patch.text;
    if (patch.fontSizePt !== undefined && patch.fontSizePt > 0) next.fontSizePt = patch.fontSizePt;
    if (patch.lineSpacing !== undefined) next.lineSpacing = patch.lineSpacing;
    if (patch.highlight !== undefined) next.highlight = patch.highlight?.trim().toLowerCase() || null;
    if (patch.roleId !== undefined) next.roleId = patch.roleId;
    const list = [...regions.value];
    list[idx] = next;
    regions.value = list;
    return true;
  }

  function setRegionText(id: string, text: string): boolean {
    return updateRegion(id, { text });
  }

  function setRegionFontSize(id: string, fontSizePt: number): boolean {
    return updateRegion(id, { fontSizePt });
  }

  function setRegionRole(id: string, roleId: number): boolean {
    return updateRegion(id, { roleId });
  }

  /** 清理不再被任何区域引用的手写角色草稿（roleId>=2）。 */
  function pruneRoles(): void {
    const used = new Set(regions.value.map((r) => r.roleId));
    const next = roles.value.filter((r) => r.roleId < 2 || used.has(r.roleId));
    if (next.length !== roles.value.length) roles.value = next;
  }

  function removeRegion(id: string): boolean {
    const next = regions.value.filter((r) => r.id !== id);
    if (next.length === regions.value.length) return false;
    regions.value = next;
    pruneRoles();
    return true;
  }

  function removeRegionsBySource(source: PdfFillRegionSource): number {
    const next = regions.value.filter((r) => r.source !== source);
    const removed = regions.value.length - next.length;
    if (removed > 0) {
      regions.value = next;
      pruneRoles();
    }
    return removed;
  }

  /** 清空全部高亮建议（不影响手动/文本选择区域）。 */
  function clearSuggestions(): number {
    return removeRegionsBySource("highlight");
  }

  /** 全部接受高亮建议：转为普通区域（保留 highlight 供角色/颜色显示）。返回接受数量。 */
  function acceptAllSuggestions(): number {
    let count = 0;
    const next = regions.value.map((r) => {
      if (r.source !== "highlight") return r;
      count++;
      return { ...r, source: "manual" as PdfFillRegionSource };
    });
    if (count > 0) regions.value = next;
    return count;
  }

  function clearRegions(): void {
    regions.value = [];
    roles.value = [];
  }

  function getRegionsOnPage(page: number): PdfFillRegion[] {
    return regions.value.filter((r) => r.page === page);
  }

  /** 销毁会话：释放 PDF 字节引用（仅保留当前页面内存）。 */
  function dispose(): void {
    disposed = true;
    fileName.value = "";
    fileBytes.value = null;
    pageCount.value = 0;
    pages.value = [];
    regions.value = [];
    roles.value = [];
    seq = 0;
  }

  /** 打开失败时的统一错误对象。 */
  function normalizeOpenError(err: unknown): PdfFillError {
    return mapPdfOpenError(err);
  }

  return {
    fileName,
    fileBytes,
    pageCount,
    pages,
    regions,
    roles,
    openSession,
    restoreSession,
    addRegion,
    addRegions,
    updateRegion,
    setRegionText,
    setRegionFontSize,
    setRegionRole,
    removeRegion,
    removeRegionsBySource,
    clearSuggestions,
    acceptAllSuggestions,
    clearRegions,
    getRegionsOnPage,
    normalizeOpenError,
    dispose,
  };
}

export type PdfFillSessionApi = ReturnType<typeof usePdfFillSession>;
