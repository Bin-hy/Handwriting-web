import { ref, type Ref } from "vue";
import type { EditorFontsState } from "./editorFonts";
import { toPdfFileName } from "./documentRules";
import "./print.css";

export type PdfExportErrorCode = "no-pages" | "print-unavailable" | "unknown";

export class PdfExportError extends Error {
  readonly code: PdfExportErrorCode;

  constructor(code: PdfExportErrorCode, message: string) {
    super(message);
    this.name = "PdfExportError";
    this.code = code;
  }
}

export interface PrintSurface {
  readonly root: HTMLElement;
  readonly pageCount: number;
  readonly styleEl: HTMLStyleElement;
  cleanup(): void;
}

export interface BuildPrintSurfaceOptions {
  stageEl: HTMLElement;
}

const STRIP_ATTRS = [
  "id",
  "contenteditable",
  "spellcheck",
  "tabindex",
  "autofocus",
  "role",
  "draggable",
];

function pxToPt(px: number): string {
  const pt = Math.round(px * 0.75 * 1000) / 1000;
  return `${pt}pt`;
}

function getPageSize(page: HTMLElement): { width: number; height: number } {
  const style = window.getComputedStyle(page);
  let width = Number.parseFloat(style.width);
  let height = Number.parseFloat(style.height);
  if (!Number.isFinite(width) || width <= 0 || !Number.isFinite(height) || height <= 0) {
    const rect = page.getBoundingClientRect();
    width = rect.width;
    height = rect.height;
  }
  return { width, height };
}

function stripCloneAttributes(root: HTMLElement): void {
  const elements = [root, ...Array.from(root.querySelectorAll<HTMLElement>("*"))];
  for (const el of elements) {
    if (el.classList.contains("dark")) el.classList.remove("dark");
    for (const attr of [...el.attributes]) {
      const name = attr.name.toLowerCase();
      if (STRIP_ATTRS.includes(name) || name.startsWith("aria-") || name.startsWith("on")) {
        el.removeAttribute(attr.name);
      }
    }
  }
}

/**
 * 从编辑器实际 DOM 克隆一份只含文档页面的打印面，追加到 document.body 供打印媒体输出。
 * 打印面与编辑器共用同一文档字体与样式；调用方必须在打印结束或取消后调用 cleanup()。
 */
export function buildPrintSurface(options: BuildPrintSurfaceOptions): PrintSurface {
  const { stageEl } = options;
  const editorEl = stageEl.querySelector<HTMLElement>(".docx-editor");
  const pagesEl = editorEl?.querySelector<HTMLElement>(".docx-pages");
  const sourcePages = pagesEl
    ? Array.from(pagesEl.querySelectorAll<HTMLElement>(".docx-page"))
    : [];
  if (!editorEl || !pagesEl || sourcePages.length === 0) {
    throw new PdfExportError("no-pages", "未找到可打印的文档页面");
  }

  const clone = editorEl.cloneNode(true) as HTMLElement;
  clone.classList.remove("dark");
  clone.classList.add("we-print-shell");

  const pagesClone = pagesEl.cloneNode(true) as HTMLElement;
  for (const el of Array.from(
    pagesClone.querySelectorAll<HTMLElement>('[class*="overlay"], .docx-table-furniture'),
  )) {
    el.remove();
  }
  const surface = clone.querySelector<HTMLElement>(".docx-paginated-surface");
  if (surface) {
    // 只保留从 .docx-editor 到 .docx-paginated-surface 的祖先链，剔除标题、菜单、工具栏、标尺、导航与浮层
    let node: HTMLElement | null = surface;
    while (node && node !== clone) {
      const parent: HTMLElement | null = node.parentElement;
      if (!parent) break;
      for (const child of Array.from(parent.children)) {
        if (child !== node) child.remove();
      }
      node = parent;
    }
    surface.replaceChildren(pagesClone);
  } else {
    clone.replaceChildren(pagesClone);
  }

  const clonedPages = Array.from(pagesClone.querySelectorAll<HTMLElement>(".docx-page"));
  if (clonedPages.length === 0) {
    throw new PdfExportError("no-pages", "未找到可打印的文档页面");
  }

  const sizeIndexByKey = new Map<string, number>();
  const sizes: { width: number; height: number }[] = [];
  clonedPages.forEach((page, index) => {
    const source = sourcePages[index];
    const size = source ? getPageSize(source) : getPageSize(page);
    const key = `${size.width.toFixed(2)}x${size.height.toFixed(2)}`;
    let sizeIndex = sizeIndexByKey.get(key);
    if (sizeIndex === undefined) {
      sizeIndex = sizes.length;
      sizes.push(size);
      sizeIndexByKey.set(key, sizeIndex);
    }
    page.classList.add("we-print-page");
    page.dataset.printSize = String(sizeIndex);
  });

  stripCloneAttributes(clone);

  const root = document.createElement("div");
  root.className = "we-print-root";
  root.setAttribute("aria-hidden", "true");
  root.appendChild(clone);

  let css = "";
  if (sizes.length === 1) {
    const only = sizes[0];
    if (only) css += `@page { size: ${pxToPt(only.width)} ${pxToPt(only.height)}; margin: 0; }\n`;
  }
  sizes.forEach((size, index) => {
    css += `@page we-print-${index} { size: ${pxToPt(size.width)} ${pxToPt(size.height)}; margin: 0; }\n`;
    css += `.we-print-root .we-print-page[data-print-size="${index}"] { page: we-print-${index}; }\n`;
  });

  const styleEl = document.createElement("style");
  styleEl.media = "print";
  styleEl.dataset.wePrintStyle = "true";
  styleEl.textContent = css;

  document.body.appendChild(root);
  document.head.appendChild(styleEl);

  let cleaned = false;
  function cleanup(): void {
    if (cleaned) return;
    cleaned = true;
    styleEl.remove();
    root.remove();
  }

  return {
    root,
    pageCount: clonedPages.length,
    styleEl,
    cleanup,
  };
}

export interface PdfExportOptions {
  stageEl: () => HTMLElement | null;
  documentName: () => string;
  fontState: Pick<EditorFontsState, "waitForSettled">;
  /** 手写字体加载失败时的确认：true 继续导出，false 取消 */
  confirmFontFallback: (families: string[]) => Promise<boolean>;
  /** 打印前说明「另存为 PDF」与默认文件名的确认：true 打开打印窗口，false 取消 */
  confirmPrintHint: (fileName: string) => Promise<boolean>;
  reportError: (message: string) => void;
}

export interface PdfExportController {
  exporting: Ref<boolean>;
  exportActive(): Promise<void>;
  dispose(): void;
}

function nextPaint(): Promise<void> {
  return new Promise((resolve) => {
    if (typeof requestAnimationFrame !== "function") {
      window.setTimeout(resolve, 0);
      return;
    }
    requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
  });
}

function pdfErrorMessage(err: unknown): string {
  if (err instanceof PdfExportError) return err.message;
  if (err instanceof Error && err.message) return `导出 PDF 失败：${err.message}`;
  return "导出 PDF 失败：未知错误";
}

const PRINT_CLEANUP_TIMEOUT_MS = 5 * 60 * 1000;

export function usePdfExport(options: PdfExportOptions): PdfExportController {
  const exporting = ref(false);
  let activeSurface: PrintSurface | null = null;
  let previousTitle: string | null = null;
  let cleanupTimer: number | null = null;
  let printing = false;
  let disposed = false;

  function cleanup(): void {
    if (!printing) return;
    printing = false;
    if (cleanupTimer !== null) {
      window.clearTimeout(cleanupTimer);
      cleanupTimer = null;
    }
    window.removeEventListener("afterprint", handleAfterPrint);
    activeSurface?.cleanup();
    activeSurface = null;
    document.body.classList.remove("we-printing");
    document.documentElement.classList.remove("we-printing");
    if (previousTitle !== null) {
      document.title = previousTitle;
      previousTitle = null;
    }
  }

  function handleAfterPrint(): void {
    cleanup();
  }

  async function exportActive(): Promise<void> {
    if (exporting.value || disposed) return;
    exporting.value = true;
    try {
      const settled = await options.fontState.waitForSettled();
      if (disposed) return;
      if (settled.failedFamilies.length > 0) {
        const continueExport = await options.confirmFontFallback(settled.failedFamilies);
        if (disposed || !continueExport) return;
      }

      const fileName = toPdfFileName(options.documentName());
      const confirmed = await options.confirmPrintHint(fileName);
      if (disposed || !confirmed) return;

      const stage = options.stageEl();
      if (!stage || typeof window.print !== "function") {
        throw new PdfExportError(
          "print-unavailable",
          "当前浏览器不支持打印导出 PDF，请使用桌面版 Chrome / Edge / Safari / Firefox",
        );
      }

      const surface = buildPrintSurface({ stageEl: stage });
      activeSurface = surface;
      printing = true;
      previousTitle = document.title;
      document.title = fileName;
      document.body.classList.add("we-printing");
      document.documentElement.classList.add("we-printing");
      window.addEventListener("afterprint", handleAfterPrint, { once: true });
      cleanupTimer = window.setTimeout(() => {
        cleanup();
      }, PRINT_CLEANUP_TIMEOUT_MS);

      await nextPaint();
      if (disposed || !printing || activeSurface !== surface) return;
      if (document.fonts) await document.fonts.ready;
      if (disposed || !printing || activeSurface !== surface) return;

      window.print();
    } catch (err) {
      cleanup();
      if (!disposed) options.reportError(pdfErrorMessage(err));
    } finally {
      exporting.value = false;
    }
  }

  function dispose(): void {
    disposed = true;
    cleanup();
    exporting.value = false;
  }

  return { exporting, exportActive, dispose };
}
