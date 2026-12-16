import type { AutoFitResult, DocxImportOutput, UiParams } from "../../types";
import type { WorkerRequest, WorkerResponse, WorkerPage } from "./renderProtocol";

type SuccessResponse = Extract<WorkerResponse, { ok: true }>;

interface Pending {
  resolve: (value: SuccessResponse) => void;
  reject: (error: Error) => void;
  timer: number;
  arm: (ms: number) => void;
  timeoutMs: number;
  onProgress?: (p: { current: number; total: number }) => void;
}

const DEFAULT_TIMEOUT_MS = 60_000;
const EXPORT_TIMEOUT_MS = 10 * 60 * 1000;

export class RenderClient {
  private worker: Worker;
  private seq = 0;
  private pending = new Map<number, Pending>();

  constructor() {
    this.worker = new Worker(new URL("../../workers/render.worker.ts", import.meta.url), {
      type: "module",
    });
    this.worker.onmessage = (event: MessageEvent<WorkerResponse>) => {
      const msg = event.data;
      const pending = this.pending.get(msg.id);
      if (!pending) return;
      if (!("ok" in msg)) {
        pending.arm(pending.timeoutMs);
        pending.onProgress?.({ current: msg.current, total: msg.total });
        return;
      }
      this.pending.delete(msg.id);
      window.clearTimeout(pending.timer);
      if (msg.ok) pending.resolve(msg);
      else pending.reject(new Error(`${msg.error.code}: ${msg.error.message}`));
    };
  }

  async putAsset(uri: string, bytes: Uint8Array): Promise<void> {
    const buffer = bytes.slice().buffer;
    await this.call({ type: "putAsset", uri, bytes: buffer }, [buffer]);
  }

  async clearAssets(): Promise<void> {
    await this.call({ type: "clearAssets" });
  }

  async pageCount(params: UiParams, seed: number): Promise<number> {
    const msg = await this.call({ type: "pageCount", params, seed });
    return msg.pageCount ?? 0;
  }

  async renderPreview(
    params: UiParams,
    seed: number,
  ): Promise<{ pageCount: number; pages: WorkerPage[] }> {
    const msg = await this.call({ type: "renderPreview", params, seed });
    return { pageCount: msg.pageCount ?? 0, pages: msg.pages ?? [] };
  }

  async renderPage(params: UiParams, page: number, seed: number): Promise<ArrayBuffer> {
    const msg = await this.call({ type: "renderPage", params, page, seed });
    if (!msg.png) throw new Error("渲染结果缺少 PNG");
    return msg.png;
  }

  async exportPdf(
    params: UiParams,
    seed: number,
    onProgress?: (p: { current: number; total: number }) => void,
  ): Promise<ArrayBuffer> {
    const msg = await this.call({ type: "exportPdf", params, seed }, [], {
      timeoutMs: EXPORT_TIMEOUT_MS,
      onProgress,
    });
    if (!msg.pdf) throw new Error("导出结果缺少 PDF");
    return msg.pdf;
  }

  async parseDocx(bytes: Uint8Array, fontSize: number): Promise<DocxImportOutput> {
    const buffer = bytes.slice().buffer;
    const msg = await this.call({ type: "parseDocx", bytes: buffer, fontSize }, [buffer]);
    if (!msg.docx) throw new Error("docx 解析结果为空");
    return msg.docx;
  }

  async autoFit(
    fontUri: string,
    backgroundUri: string,
    options: { textHasMixedWidth: boolean; miswriteRate: number },
  ): Promise<AutoFitResult> {
    const msg = await this.call({ type: "autoFit", fontUri, backgroundUri, options });
    if (!msg.autoFit) throw new Error("自动适配结果为空");
    return msg.autoFit;
  }

  dispose(): void {
    this.worker.terminate();
    for (const pending of this.pending.values()) {
      window.clearTimeout(pending.timer);
      pending.reject(new Error("渲染器已关闭"));
    }
    this.pending.clear();
  }

  private call(
    req: { type: WorkerRequest["type"]; [key: string]: unknown },
    transfer: Transferable[] = [],
    options: {
      timeoutMs?: number;
      onProgress?: (p: { current: number; total: number }) => void;
    } = {},
  ): Promise<SuccessResponse> {
    const id = ++this.seq;
    const message = { ...req, id } as unknown as WorkerRequest;
    const timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
    return new Promise<SuccessResponse>((resolve, reject) => {
      const arm = (ms: number) => {
        window.clearTimeout(pending.timer);
        pending.timer = window.setTimeout(() => {
          this.pending.delete(id);
          reject(new Error("渲染超时"));
        }, ms);
      };
      const pending: Pending = {
        resolve,
        reject,
        timer: 0,
        arm,
        timeoutMs,
        onProgress: options.onProgress,
      };
      arm(timeoutMs);
      this.pending.set(id, pending);
      this.worker.postMessage(message, transfer);
    });
  }
}
