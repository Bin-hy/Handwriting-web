/** 会话结果 → 主站 store 数据换算与快照（纯函数，不直接 import store，避免循环依赖）。 */
import {
  RASTER_DPI,
  pdfFontSizeToPixels,
  roundRectToPixels,
} from "./coords";
import type { PdfFillPageBox, PdfFillRegion, PdfFillRoleDraft } from "./types";
import type { UiRegion } from "../types";

export interface PdfFillApplyPayload {
  fileName: string;
  /** 原 PDF 字节（仅当前页面内存） */
  fileBytes: ArrayBuffer;
  pages: PdfFillPageBox[];
  /** 会话真源：显示归一化 PDF 点 */
  regions: PdfFillRegion[];
  roles: PdfFillRoleDraft[];
  /** 栅格化注册后的背景页路径（按页序） */
  pagePaths: string[];
  dpi: number;
}

/** 应用时保留的会话快照，用于「编辑 PDF 框选」重开回填。 */
export type PdfFillSnapshot = PdfFillApplyPayload;

export interface ConvertedStoreRegions {
  regions: UiRegion[];
  /** 因空白文字被忽略的区域数量 */
  skippedEmpty: number;
}

function cleanRegionText(text: string): string {
  return text.replace(/\u2060/g, "").replace(/[\u00a0\uffa0]/g, " ");
}

/**
 * 会话区域（PDF 点）→ 主站 Region（底图像素坐标）。
 * 空白文字区域在应用时忽略（返回计数供提示）；字号按 DPI 换算为底图像素。
 */
export function convertRegionsToStore(
  regions: readonly PdfFillRegion[],
  dpi: number = RASTER_DPI,
): ConvertedStoreRegions {
  const out: UiRegion[] = [];
  let skippedEmpty = 0;
  for (const region of regions) {
    const text = cleanRegionText(region.text);
    if (!text.trim()) {
      skippedEmpty++;
      continue;
    }
    const px = roundRectToPixels(
      { x: region.x, y: region.y, w: region.w, h: region.h },
      dpi,
    );
    const fontSize = Math.max(1, Math.round(pdfFontSizeToPixels(region.fontSizePt, dpi)));
    const outRegion: UiRegion = {
      x: px.x,
      y: px.y,
      w: px.w,
      h: px.h,
      text,
      roleId: region.roleId,
      highlight: region.highlight ?? null,
      fontPath: "",
      printed: region.roleId === 1,
      fontSize,
      page: region.page + 1,
      tableIndex: null,
      align: 0,
      indentEm: 0,
      paragraphs: [],
    };
    if (region.lineSpacing !== undefined) outRegion.lineSpacing = region.lineSpacing;
    out.push(outRegion);
  }
  return { regions: out, skippedEmpty };
}

/** 由应用结果构造快照（深拷贝区域/角色，保留原 PDF 字节引用）。 */
export function buildPdfFillSnapshot(payload: PdfFillApplyPayload): PdfFillSnapshot {
  return {
    fileName: payload.fileName,
    fileBytes: payload.fileBytes,
    pages: payload.pages.map((p) => ({ ...p })),
    regions: payload.regions.map((r) => ({ ...r })),
    roles: payload.roles.map((r) => ({ ...r })),
    pagePaths: [...payload.pagePaths],
    dpi: payload.dpi,
  };
}

/**
 * 判断快照是否仍对应当前主站底图（用于重开回填前的校验）。
 * 底图路径或页序变化即视为不一致。
 */
export function snapshotMatchesDocPages(
  snapshot: PdfFillSnapshot | null,
  docPages: readonly string[] | null,
  backgroundPath: string,
): boolean {
  if (!snapshot || !docPages || docPages.length === 0) return false;
  if (docPages.length !== snapshot.pagePaths.length) return false;
  for (let i = 0; i < docPages.length; i++) {
    if (docPages[i] !== snapshot.pagePaths[i]) return false;
  }
  return backgroundPath.trim() === snapshot.pagePaths[0];
}
