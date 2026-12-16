import init, { Renderer } from "../wasm/pkg/handwrite_wasm.js";
import wasmUrl from "../wasm/pkg/handwrite_wasm_bg.wasm?url";
import type { WorkerRequest, WorkerResponse } from "../platform/web/renderProtocol";

const ctx = self as unknown as {
  onmessage: ((event: MessageEvent<WorkerRequest>) => void) | null;
  postMessage: (message: unknown, transfer?: Transferable[]) => void;
};

let renderer: Renderer | null = null;

async function getRenderer(): Promise<Renderer> {
  if (!renderer) {
    await init(wasmUrl);
    renderer = new Renderer();
  }
  return renderer;
}

ctx.onmessage = async (event: MessageEvent<WorkerRequest>) => {
  const req = event.data;
  try {
    const r = await getRenderer();
    switch (req.type) {
      case "putAsset":
        r.put_asset(req.uri, new Uint8Array(req.bytes));
        post({ id: req.id, ok: true });
        return;
      case "clearAssets":
        r.clear_assets();
        post({ id: req.id, ok: true });
        return;
      case "pageCount": {
        const pageCount = r.page_count(JSON.stringify(req.params), BigInt(req.seed));
        post({ id: req.id, ok: true, pageCount });
        return;
      }
      case "renderPreview": {
        const out = r.render_preview(JSON.stringify(req.params), BigInt(req.seed)) as {
          pageCount: number;
          pages: { png: Uint8Array; width: number; height: number }[];
        };
        const pages = out.pages.map((p) => ({
          png: p.png.buffer as ArrayBuffer,
          width: p.width,
          height: p.height,
        }));
        ctx.postMessage({ id: req.id, ok: true, pageCount: out.pageCount, pages }, pages.map((p) => p.png as ArrayBuffer));
        return;
      }
      case "renderPage": {
        const png = r.render_page(JSON.stringify(req.params), req.page, BigInt(req.seed));
        const buffer = png.buffer as ArrayBuffer;
        ctx.postMessage({ id: req.id, ok: true, png: buffer }, [buffer]);
        return;
      }
      case "exportPdf": {
        const pdf = r.export_pdf(JSON.stringify(req.params), BigInt(req.seed), (current: number, total: number) => {
          ctx.postMessage({ id: req.id, type: "progress", current, total });
        });
        const buffer = pdf.buffer as ArrayBuffer;
        ctx.postMessage({ id: req.id, ok: true, pdf: buffer }, [buffer]);
        return;
      }
      case "parseDocx": {
        const json = r.parse_docx(new Uint8Array(req.bytes), req.fontSize);
        post({ id: req.id, ok: true, docx: JSON.parse(json) });
        return;
      }
      case "autoFit": {
        const json = r.auto_fit(req.fontUri, req.backgroundUri, JSON.stringify(req.options));
        post({ id: req.id, ok: true, autoFit: JSON.parse(json) });
        return;
      }
    }
  } catch (e) {
    const message = e instanceof Error ? e.message : String(e);
    post({ id: req.id, ok: false, error: { code: "RENDER_FAILED", message } });
  }
};

function post(message: WorkerResponse): void {
  ctx.postMessage(message);
}
