import { ref, type Ref } from "vue";
import type { EditorFontsState } from "./editorFonts";
import { toPdfFileName } from "./documentRules";
import "./print.css";

export type PdfExportErrorCode = "no-pages" | "pages-not-ready" | "print-unavailable" | "unknown";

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

/** 编辑器只渲染视口附近的页面（远距离页面为空占位），导出前需临时展开滚动容器以物化全部页面 */
const MATERIALIZE_TIMEOUT_MS = 30_000;
const EXPANDED_HEIGHT_BUFFER_PX = 1024;
const SCROLLER_EXPAND_CLASS = "we-pdf-export-scroller";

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

function nextFrame(): Promise<void> {
  return new Promise((resolve) => {
    if (typeof requestAnimationFrame !== "function") {
      window.setTimeout(resolve, 16);
      return;
    }
    requestAnimationFrame(() => resolve());
  });
}

function listPages(pagesEl: HTMLElement): HTMLElement[] {
  return Array.from(pagesEl.children).filter(
    (child): child is HTMLElement =>
      child instanceof HTMLElement && child.classList.contains("docx-page"),
  );
}

function isPageMaterialized(page: HTMLElement): boolean {
  if (page.dataset.materialized === "false") return false;
  return Array.from(page.children).some((child) =>
    child.classList.contains("docx-page-content"),
  );
}

function pagesFullyMaterialized(pagesEl: HTMLElement): boolean {
  const pages = listPages(pagesEl);
  return pages.length > 0 && pages.every(isPageMaterialized);
}

function findScrollContainer(editorEl: HTMLElement, pagesEl: HTMLElement): HTMLElement | null {
  const explicit = editorEl.querySelector<HTMLElement>(".docx-editor__scroll-container");
  if (explicit && explicit.scrollHeight > explicit.clientHeight + 1) return explicit;
  let node: HTMLElement | null = pagesEl.parentElement;
  while (node && node !== document.body) {
    const overflowY = window.getComputedStyle(node).overflowY;
    if (/(auto|scroll)/.test(overflowY) && node.scrollHeight > node.clientHeight + 1) {
      return node;
    }
    node = node.parentElement;
  }
  return null;
}

/**
 * 编辑器按滚动视口窗口化物化页面，未进入视口的页面只有空占位。
 * 临时把滚动容器高度撑到全部内容高度并回到顶部，促使编辑器一次物化所有页面；返回恢复函数。
 */
async function ensureAllPagesMaterialized(
  stageEl: HTMLElement,
  editorEl: HTMLElement,
  pagesEl: HTMLElement,
): Promise<() => void> {
  if (pagesFullyMaterialized(pagesEl)) return () => {};

  const scroller = findScrollContainer(editorEl, pagesEl);
  const previousScrollTop = scroller ? scroller.scrollTop : 0;
  const previousVisibility = stageEl.style.visibility;
  let styleEl: HTMLStyleElement | null = null;
  let expanded = false;

  function restore(): void {
    if (scroller && expanded) {
      scroller.classList.remove(SCROLLER_EXPAND_CLASS);
      scroller.scrollTop = previousScrollTop;
      expanded = false;
    }
    styleEl?.remove();
    styleEl = null;
    stageEl.style.visibility = previousVisibility;
  }

  try {
    // 展开期间隐藏编辑区，避免页面短暂跳回顶部造成闪烁
    stageEl.style.visibility = "hidden";
    if (scroller) {
      const contentHeight = pagesEl.getBoundingClientRect().height || scroller.scrollHeight;
      const expandedHeight = Math.max(
        Math.ceil(contentHeight) + EXPANDED_HEIGHT_BUFFER_PX,
        2048,
      );
      scroller.classList.add(SCROLLER_EXPAND_CLASS);
      expanded = true;
      styleEl = document.createElement("style");
      styleEl.dataset.weMaterializeStyle = "true";
      styleEl.textContent =
        `.${SCROLLER_EXPAND_CLASS} { height: ${expandedHeight}px !important;` +
        " max-height: none !important; min-height: 0 !important; }";
      document.head.appendChild(styleEl);
      scroller.scrollTop = 0;
      scroller.dispatchEvent(new Event("scroll"));
    }
    // 滚动/尺寸变化都会触发编辑器重新计算物化窗口
    window.dispatchEvent(new Event("resize"));

    const deadline = performance.now() + MATERIALIZE_TIMEOUT_MS;
    let stableFrames = 0;
    let lastCount = -1;
    for (;;) {
      if (pagesFullyMaterialized(pagesEl)) {
        const count = listPages(pagesEl).length;
        if (count === lastCount) stableFrames += 1;
        else {
          lastCount = count;
          stableFrames = 1;
        }
        if (stableFrames >= 2) break;
      } else {
        stableFrames = 0;
        lastCount = -1;
      }
      if (performance.now() > deadline) {
        throw new PdfExportError("pages-not-ready", "文档页面准备超时，请稍后重试");
      }
      await nextFrame();
    }
  } catch (err) {
    restore();
    throw err;
  }

  return restore;
}

/**
 * 从编辑器实际 DOM 克隆一份只含文档页面的打印面，追加到 document.body 供打印媒体输出。
 * 导出前会先把全部页面物化，避免窗口化渲染导致预览出现空白页。
 * 打印面与编辑器共用同一文档字体与样式；调用方必须在打印结束或取消后调用 cleanup()。
 */
export async function buildPrintSurface(
  options: BuildPrintSurfaceOptions,
): Promise<PrintSurface> {
  const { stageEl } = options;
  const editorEl = stageEl.querySelector<HTMLElement>(".docx-editor");
  const pagesEl = editorEl?.querySelector<HTMLElement>(".docx-pages");
  if (!editorEl || !pagesEl || listPages(pagesEl).length === 0) {
    throw new PdfExportError("no-pages", "未找到可打印的文档页面");
  }

  const restore = await ensureAllPagesMaterialized(stageEl, editorEl, pagesEl);

  let clone: HTMLElement;
  let pagesClone: HTMLElement;
  let pageCount = 0;
  const sizes: { width: number; height: number }[] = [];
  try {
    const sourcePages = listPages(pagesEl);
    clone = editorEl.cloneNode(true) as HTMLElement;
    clone.classList.remove("dark");
    clone.classList.add("we-print-shell");

    pagesClone = pagesEl.cloneNode(true) as HTMLElement;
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
    pageCount = clonedPages.length;

    const sizeIndexByKey = new Map<string, number>();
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
  } finally {
    restore();
  }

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
    pageCount,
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

      const surface = await buildPrintSurface({ stageEl: stage });
      if (disposed) {
        surface.cleanup();
        return;
      }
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
