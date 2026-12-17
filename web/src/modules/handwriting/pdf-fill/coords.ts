/**
 * PDF 填空编辑器纯函数：查看器视口 ↔ PDF 点 ↔ 底图像素换算；页面显示框与旋转归一。
 * 约定：
 * - PDF 点：72 DPI，显示归一化（已应用页面旋转），左上角原点、x 向右、y 向下；
 * - 底图像素：按底图栅格化 DPI（默认 300）线性换算：px = pt × DPI / 72；
 * - 视口坐标：CSS 像素（clientX/clientY），pageRect 为页面显示框的 getBoundingClientRect。
 */
import type { PdfFillPageBox, PdfFillRegion } from "./types";

/** 底图栅格化 DPI（PoC 结论，见 docs/specs/web-pdf-fill-editor/poc.md §5）。 */
export const RASTER_DPI = 300;
/** 高亮建议识别画布 DPI（固定 200，与旧服务端识别输入一致）。 */
export const DETECT_DPI = 200;
/** 区域最小尺寸（PDF 点），防止误触生成 0 宽高区域。 */
export const MIN_REGION_PT = 4;

export interface Point {
  x: number;
  y: number;
}

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** 归一化页面旋转值为 0/90/180/270。 */
export function normalizeRotation(rotation: number): 0 | 90 | 180 | 270 {
  const quarters = ((Math.round(rotation / 90) % 4) + 4) % 4;
  return (quarters * 90) as 0 | 90 | 180 | 270;
}

/** 用 PDF 原始页面尺寸与旋转构造显示框（旋转 90/270 时宽高互换）。 */
export function makePageBox(
  page: number,
  widthPt: number,
  heightPt: number,
  rotation: number,
): PdfFillPageBox {
  const rot = normalizeRotation(rotation);
  const swap = rot === 90 || rot === 270;
  return {
    page,
    widthPt: swap ? heightPt : widthPt,
    heightPt: swap ? widthPt : heightPt,
    rotation: rot,
  };
}

/** 视口 CSS 坐标 → PDF 点。pageRect 与 pageBox 均按显示方向计。 */
export function viewportToPdfPoint(
  clientX: number,
  clientY: number,
  pageRect: { left: number; top: number; width: number; height: number },
  pageBox: Pick<PdfFillPageBox, "widthPt" | "heightPt">,
): Point {
  if (pageRect.width <= 0 || pageRect.height <= 0) return { x: 0, y: 0 };
  return {
    x: ((clientX - pageRect.left) / pageRect.width) * pageBox.widthPt,
    y: ((clientY - pageRect.top) / pageRect.height) * pageBox.heightPt,
  };
}

/** PDF 点 → 视口 CSS 坐标（相对页面左上角），用于 overlay 绝对定位。 */
export function pdfPointToViewport(
  point: Point,
  pageRect: { width: number; height: number },
  pageBox: Pick<PdfFillPageBox, "widthPt" | "heightPt">,
): Point {
  if (pageBox.widthPt <= 0 || pageBox.heightPt <= 0) return { x: 0, y: 0 };
  return {
    x: (point.x / pageBox.widthPt) * pageRect.width,
    y: (point.y / pageBox.heightPt) * pageRect.height,
  };
}

/** PDF 点 → 底图像素。 */
export function pdfPointsToPixels(points: number, dpi: number = RASTER_DPI): number {
  return (points * dpi) / 72;
}

/** 底图像素 → PDF 点。 */
export function pixelsToPdfPoints(pixels: number, dpi: number = RASTER_DPI): number {
  return (pixels * 72) / dpi;
}

/** PDF 点矩形 → 底图像素矩形（不取整，写回 store 时按需 round）。 */
export function pdfRectToPixels(rect: Rect, dpi: number = RASTER_DPI): Rect {
  const sx = dpi / 72;
  return { x: rect.x * sx, y: rect.y * sx, w: rect.w * sx, h: rect.h * sx };
}

/** 底图像素矩形 → PDF 点矩形。 */
export function pixelsRectToPdfRect(rect: Rect, dpi: number = RASTER_DPI): Rect {
  const sx = 72 / dpi;
  return { x: rect.x * sx, y: rect.y * sx, w: rect.w * sx, h: rect.h * sx };
}

/** PDF 点字号 → 底图像素字号（UiRegion.fontSize 使用底图像素单位）。 */
export function pdfFontSizeToPixels(fontSizePt: number, dpi: number = RASTER_DPI): number {
  return pdfPointsToPixels(fontSizePt, dpi);
}

/** 底图像素字号 → PDF 点字号。 */
export function pixelFontSizeToPdf(pixels: number, dpi: number = RASTER_DPI): number {
  return pixelsToPdfPoints(pixels, dpi);
}

function clamp(v: number, lo: number, hi: number): number {
  return Math.min(hi, Math.max(lo, v));
}

/** 规范化区域矩形：负宽高归一、裁剪到页面内、保证最小尺寸（在小页面内自动收缩到页宽高）。 */
export function normalizeRegionRect(rect: Rect, pageBox: Pick<PdfFillPageBox, "widthPt" | "heightPt">): Rect {
  const pw = Math.max(0, pageBox.widthPt);
  const ph = Math.max(0, pageBox.heightPt);
  let x1 = Math.min(rect.x, rect.x + rect.w);
  let x2 = Math.max(rect.x, rect.x + rect.w);
  let y1 = Math.min(rect.y, rect.y + rect.h);
  let y2 = Math.max(rect.y, rect.y + rect.h);
  x1 = clamp(x1, 0, pw);
  x2 = clamp(x2, 0, pw);
  y1 = clamp(y1, 0, ph);
  y2 = clamp(y2, 0, ph);
  let w = x2 - x1;
  let h = y2 - y1;
  const minW = Math.min(MIN_REGION_PT, pw);
  const minH = Math.min(MIN_REGION_PT, ph);
  if (w < minW) {
    // 优先向右扩展，贴右边则向左补齐
    if (x1 + minW > pw) x1 = Math.max(0, pw - minW);
    w = Math.min(minW, pw);
  }
  if (h < minH) {
    if (y1 + minH > ph) y1 = Math.max(0, ph - minH);
    h = Math.min(minH, ph);
  }
  return { x: x1, y: y1, w, h };
}

/** 判断点是否在页内。 */
export function isPointInPage(point: Point, pageBox: Pick<PdfFillPageBox, "widthPt" | "heightPt">): boolean {
  return point.x >= 0 && point.y >= 0 && point.x <= pageBox.widthPt && point.y <= pageBox.heightPt;
}

/** 按选区框高与行数估算字号（PDF 点）。 */
export function estimateFontSizePt(boxHeightPt: number, lineCount: number = 1): number {
  const lines = Math.max(1, lineCount);
  const raw = (boxHeightPt * 0.88) / lines;
  const clamped = clamp(raw, 4, 200);
  return Math.round(clamped * 2) / 2;
}

/** 按页取页面显示框。 */
export function getPageBox(pages: readonly PdfFillPageBox[], page: number): PdfFillPageBox | undefined {
  return pages.find((p) => p.page === page);
}

/** 区域写回像素坐标时的取整工具：与整页像素换算共用，四舍五入到整数像素。 */
export function roundRectToPixels(rect: Rect, dpi: number = RASTER_DPI): Rect {
  const p = pdfRectToPixels(rect, dpi);
  return {
    x: Math.round(p.x),
    y: Math.round(p.y),
    w: Math.max(1, Math.round(p.w)),
    h: Math.max(1, Math.round(p.h)),
  };
}

/** 区域是否在页面内（用于校验脏坐标）。 */
export function isRegionInsidePage(region: Pick<PdfFillRegion, "x" | "y" | "w" | "h">, pageBox: Pick<PdfFillPageBox, "widthPt" | "heightPt">): boolean {
  if (region.w <= 0 || region.h <= 0) return false;
  return region.x >= 0 && region.y >= 0 && region.x + region.w <= pageBox.widthPt + 0.01 && region.y + region.h <= pageBox.heightPt + 0.01;
}
