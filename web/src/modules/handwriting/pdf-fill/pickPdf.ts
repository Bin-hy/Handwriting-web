/** PDF 选择/拖拽校验与错误归一。仅接受 .pdf，大小 ≤ 100MB，页数 ≤ 100。 */

export const MAX_PDF_BYTES = 100 * 1024 * 1024;
export const MAX_PDF_PAGES = 100;

export type PdfFillErrorCode =
  | "NOT_PDF"
  | "TOO_LARGE"
  | "EMPTY"
  | "ENCRYPTED"
  | "CORRUPT"
  | "TOO_MANY_PAGES"
  | "CANCELLED"
  | "RENDER_FAILED"
  | "NO_HIGHLIGHT"
  | "NO_SESSION_PDF"
  | "UNKNOWN";

const MESSAGES: Record<PdfFillErrorCode, string> = {
  NOT_PDF: "仅支持 .pdf 文件；Word 文档请先在 Word 中另存为 PDF，或使用「导入 Word 正文 (.docx)」/ Word 编辑器",
  TOO_LARGE: "文件过大（上限 100MB）",
  EMPTY: "PDF 文件为空",
  ENCRYPTED: "PDF 已加密，暂不支持打开",
  CORRUPT: "PDF 文件已损坏或无法解析",
  TOO_MANY_PAGES: "PDF 页数超出限制（最多 100 页）",
  CANCELLED: "已取消",
  RENDER_FAILED: "PDF 渲染失败",
  NO_HIGHLIGHT: "未检测到高亮区域",
  NO_SESSION_PDF: "当前页面已失效，请重新选择同一 PDF",
  UNKNOWN: "操作失败，请重试",
};

export class PdfFillError extends Error {
  readonly code: PdfFillErrorCode;
  constructor(code: PdfFillErrorCode, message?: string) {
    super(message || MESSAGES[code]);
    this.name = "PdfFillError";
    this.code = code;
  }
}

export function pdfFillErrorMessage(err: unknown): string {
  if (err instanceof PdfFillError) return err.message;
  if (err instanceof Error && err.message) return err.message;
  return MESSAGES.UNKNOWN;
}

/** 选择/拖入的文件名是否 PDF（忽略大小写）。 */
export function isPdfFileName(name: string): boolean {
  return /\.pdf$/i.test(name.trim());
}

/** 校验文件元信息（扩展名、大小、空文件）。返回错误或 null。 */
export function validatePdfFile(file: Pick<File, "name" | "size">): PdfFillError | null {
  if (!isPdfFileName(file.name)) return new PdfFillError("NOT_PDF");
  if (file.size <= 0) return new PdfFillError("EMPTY");
  if (file.size > MAX_PDF_BYTES) {
    const mb = (file.size / 1024 / 1024).toFixed(1);
    return new PdfFillError("TOO_LARGE", `文件过大（${mb} MB），上限 100MB`);
  }
  return null;
}

/** 字节级预检：PDF 头、加密标记。返回错误或 null。 */
export function preflightPdfBytes(bytes: ArrayBuffer | Uint8Array): PdfFillError | null {
  const view = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
  if (view.byteLength <= 0) return new PdfFillError("EMPTY");
  const head = latin1(view, 0, Math.min(view.byteLength, 1024));
  if (!head.includes("%PDF-")) return new PdfFillError("NOT_PDF", "文件不是有效的 PDF");
  // 粗略检查 trailer 中的加密字典（/Encrypt）。PDFium 打开时会返回 code=4，这里用于提前提示。
  const tail = latin1(view, Math.max(0, view.byteLength - 65536), Math.min(view.byteLength, 65536));
  if (/\/Encrypt\s+\d+\s+\d+\s+R/.test(tail)) return new PdfFillError("ENCRYPTED");
  return null;
}

function latin1(view: Uint8Array, start: number, length: number): string {
  let out = "";
  const end = Math.min(view.byteLength, start + length);
  const chunk = 0x4000;
  for (let i = start; i < end; i += chunk) {
    out += String.fromCharCode(...view.subarray(i, Math.min(end, i + chunk)));
  }
  return out;
}

/** 页数上限校验。 */
export function validatePageCount(count: number): PdfFillError | null {
  if (!Number.isFinite(count) || count <= 0) return new PdfFillError("CORRUPT");
  if (count > MAX_PDF_PAGES) return new PdfFillError("TOO_MANY_PAGES");
  return null;
}

/**
 * PDF 打开/解析失败的归一化映射。
 * EmbedPDF/PDFium 错误码：3 = 文件/格式错误（损坏、空文件），4 = 需要密码（加密）。
 */
export function mapPdfOpenError(err: unknown): PdfFillError {
  if (err instanceof PdfFillError) return err;
  const record = (err ?? {}) as { code?: number; message?: string };
  const code = typeof record.code === "number" ? record.code : undefined;
  const message = typeof record.message === "string" ? record.message : err instanceof Error ? err.message : "";
  if (code === 4) return new PdfFillError("ENCRYPTED");
  if (code === 3) return new PdfFillError("CORRUPT");
  if (/password|encrypt/i.test(message)) return new PdfFillError("ENCRYPTED");
  if (/FPDF_LoadMemDocument|failed|invalid|corrupt|format/i.test(message)) return new PdfFillError("CORRUPT");
  return new PdfFillError("UNKNOWN", message || undefined);
}

/**
 * 打开本地文件选择框挑选 PDF。
 * 返回 null 表示用户取消；校验失败返回 PdfFillError 给调用方展示。
 */
export function pickPdfFile(): Promise<{ file: File } | { error: PdfFillError } | null> {
  return new Promise((resolve) => {
    const input = document.createElement("input");
    input.type = "file";
    input.accept = ".pdf,application/pdf";
    input.style.display = "none";
    let settled = false;
    const finish = (value: { file: File } | { error: PdfFillError } | null) => {
      if (settled) return;
      settled = true;
      input.remove();
      resolve(value);
    };
    input.onchange = () => {
      const file = input.files?.[0];
      if (!file) {
        finish(null);
        return;
      }
      const error = validatePdfFile(file);
      finish(error ? { error } : { file });
    };
    input.oncancel = () => finish(null);
    document.body.appendChild(input);
    input.click();
  });
}
