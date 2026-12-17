/**
 * 逐页栅格化 PDF 页面为 PNG，按需对应用区域做白色遮罩擦除，并注册为主站背景资源。
 * 顺序执行、逐页释放临时位图；支持进度回调与取消（取消/失败不返回半成品路径）。
 */
import { RASTER_DPI, pdfRectToPixels, type Rect } from "./coords";
import type { PdfFillPageBox } from "./types";
import { PdfFillError } from "./pickPdf";

export interface RasterRenderPageOptions {
  scaleFactor: number;
  rotation: number;
  imageType: "image/png";
}

export interface RasterizePageRequest {
  /** 0 基页码 */
  page: number;
  /** 显示方向（rotation/90 作为 renderPage 的 rotation） */
  rotation: 0 | 90 | 180 | 270;
}

export interface RasterizedPage {
  /** 0 基页码 */
  page: number;
  /** 注册后的背景资源路径（如 web-file://...） */
  path: string;
  width: number;
  height: number;
  /** 0 基页在原 PDF 中的页码 */
  sourcePage: number;
  bytes: number;
}

export interface RasterizePdfOptions {
  pages: readonly (PdfFillPageBox | RasterizePageRequest)[];
  /** 由查看器内核提供的单页渲染函数 */
  renderPage: (pageIndex: number, options: RasterRenderPageOptions) => Promise<Blob>;
  /** 注册背景资源，返回路径 */
  registerPage: (bytes: Uint8Array, fileName: string, pageIndex: number) => string | Promise<string>;
  /** 需要遮罩擦除的区域（PDF 点，显示归一化坐标） */
  maskRegions?: readonly (Rect & { page: number })[];
  dpi?: number;
  signal?: AbortSignal;
  onProgress?: (done: number, total: number, pageIndex: number) => void;
  /** 清理已注册但未提交的背景页（取消/失败时调用） */
  cleanupPage?: (path: string) => void;
}

/** 读取 PNG IHDR 宽高（字节 16..23 大端）。非 PNG 返回 null。 */
export function readPngSize(bytes: Uint8Array): { width: number; height: number } | null {
  if (bytes.byteLength < 24) return null;
  const sig = [137, 80, 78, 71, 13, 10, 26, 10];
  for (let i = 0; i < 8; i++) if (bytes[i] !== sig[i]) return null;
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  return { width: view.getUint32(16), height: view.getUint32(20) };
}

type AnyCanvas = OffscreenCanvas | HTMLCanvasElement;

async function blobToImage(blob: Blob): Promise<{ image: ImageBitmap | HTMLImageElement; cleanup: () => void }> {
  if (typeof createImageBitmap === "function") {
    const bitmap = await createImageBitmap(blob);
    return { image: bitmap, cleanup: () => bitmap.close() };
  }
  const url = URL.createObjectURL(blob);
  const img = new Image();
  try {
    await new Promise<void>((resolve, reject) => {
      img.onload = () => resolve();
      img.onerror = () => reject(new Error("图片解码失败"));
      img.src = url;
    });
  } catch (err) {
    URL.revokeObjectURL(url);
    throw err;
  }
  return { image: img, cleanup: () => URL.revokeObjectURL(url) };
}

function makeCanvas(width: number, height: number): { canvas: AnyCanvas; ctx: CanvasRenderingContext2D | OffscreenCanvasRenderingContext2D } {
  if (typeof OffscreenCanvas !== "undefined") {
    const canvas = new OffscreenCanvas(width, height);
    const ctx = canvas.getContext("2d");
    if (!ctx) throw new Error("无法创建画布上下文");
    return { canvas, ctx };
  }
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("无法创建画布上下文");
  return { canvas, ctx };
}

async function canvasToPngBlob(canvas: AnyCanvas): Promise<Blob> {
  if ("convertToBlob" in canvas) return canvas.convertToBlob({ type: "image/png" });
  return new Promise<Blob>((resolve, reject) => {
    (canvas as HTMLCanvasElement).toBlob((blob) => {
      if (blob) resolve(blob);
      else reject(new Error("PNG 编码失败"));
    }, "image/png");
  });
}

/**
 * 在页面 PNG 上擦除区域矩形（白色填充）。
 * 仅用于有遮罩的页面；无遮罩页面直接使用原始 PNG 字节。
 */
export async function eraseRegionsOnPage(
  pngBlob: Blob,
  pageWidthPx: number,
  pageHeightPx: number,
  rectsPx: readonly Rect[],
): Promise<Blob> {
  const { image, cleanup } = await blobToImage(pngBlob);
  try {
    const { canvas, ctx } = makeCanvas(pageWidthPx, pageHeightPx);
    ctx.drawImage(image as CanvasImageSource, 0, 0, pageWidthPx, pageHeightPx);
    ctx.fillStyle = "#ffffff";
    for (const r of rectsPx) {
      const x = Math.max(0, Math.floor(r.x));
      const y = Math.max(0, Math.floor(r.y));
      const right = Math.min(pageWidthPx, Math.ceil(r.x + r.w));
      const bottom = Math.min(pageHeightPx, Math.ceil(r.y + r.h));
      if (right > x && bottom > y) ctx.fillRect(x, y, right - x, bottom - y);
    }
    return await canvasToPngBlob(canvas);
  } finally {
    cleanup();
  }
}

function isAbortError(err: unknown): boolean {
  return err instanceof DOMException && err.name === "AbortError";
}

/**
 * 逐页栅格化并注册为背景资源。
 * 失败或取消时清理本次已注册的页面，并抛出 PdfFillError（含页码）。
 */
export async function rasterizePdfPages(options: RasterizePdfOptions): Promise<RasterizedPage[]> {
  const dpi = options.dpi && options.dpi > 0 ? options.dpi : RASTER_DPI;
  const total = options.pages.length;
  const scaleFactor = dpi / 72;
  const masksByPage = new Map<number, Rect[]>();
  for (const region of options.maskRegions ?? []) {
    const list = masksByPage.get(region.page) ?? [];
    list.push(region);
    masksByPage.set(region.page, list);
  }
  const registeredPaths: string[] = [];
  const results: RasterizedPage[] = [];

  const cleanup = () => {
    if (!options.cleanupPage) return;
    for (const path of registeredPaths) {
      try {
        options.cleanupPage(path);
      } catch {
        // 忽略清理异常
      }
    }
  };

  for (let i = 0; i < total; i++) {
    if (options.signal?.aborted) {
      cleanup();
      throw new PdfFillError("CANCELLED");
    }
    const box = options.pages[i];
    const pageIndex = box.page;
    const rotation = (box.rotation ?? 0) / 90;
    options.onProgress?.(i, total, pageIndex);
    let pngBlob: Blob;
    try {
      pngBlob = await options.renderPage(pageIndex, { scaleFactor, rotation, imageType: "image/png" });
      if (!(pngBlob instanceof Blob)) throw new Error("渲染结果为空");
    } catch (err) {
      if (isAbortError(err)) {
        cleanup();
        throw new PdfFillError("CANCELLED");
      }
      cleanup();
      const detail = err instanceof Error ? err.message : String(err);
      throw new PdfFillError("RENDER_FAILED", `第 ${pageIndex + 1} 页渲染失败：${detail}`);
    }
    if (options.signal?.aborted) {
      cleanup();
      throw new PdfFillError("CANCELLED");
    }
    let rawBytes = new Uint8Array(await pngBlob.arrayBuffer());
    const dims = readPngSize(rawBytes);
    if (!dims) {
      cleanup();
      throw new PdfFillError("RENDER_FAILED", `第 ${pageIndex + 1} 页渲染失败：返回的不是 PNG 图像`);
    }
    const masks = masksByPage.get(pageIndex);
    if (masks && masks.length > 0) {
      try {
        const rectsPx = masks.map((m) => pdfRectToPixels(m, dpi));
        const maskedBlob = await eraseRegionsOnPage(pngBlob, dims.width, dims.height, rectsPx);
        rawBytes = new Uint8Array(await maskedBlob.arrayBuffer());
      } catch (err) {
        cleanup();
        const detail = err instanceof Error ? err.message : String(err);
        throw new PdfFillError("RENDER_FAILED", `第 ${pageIndex + 1} 页底图遮罩处理失败：${detail}`);
      }
    }
    if (options.signal?.aborted) {
      cleanup();
      throw new PdfFillError("CANCELLED");
    }
    const fileName = `pdf-page-${String(pageIndex + 1).padStart(3, "0")}.png`;
    let path: string;
    try {
      path = await options.registerPage(rawBytes, fileName, pageIndex);
      registeredPaths.push(path);
    } catch (err) {
      cleanup();
      const detail = err instanceof Error ? err.message : String(err);
      throw new PdfFillError("RENDER_FAILED", `第 ${pageIndex + 1} 页背景注册失败：${detail}`);
    }
    results.push({
      page: pageIndex,
      sourcePage: pageIndex,
      path,
      width: dims.width,
      height: dims.height,
      bytes: rawBytes.byteLength,
    });
    options.onProgress?.(i + 1, total, pageIndex);
  }
  return results;
}
