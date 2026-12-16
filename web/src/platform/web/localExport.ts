import type { UiParams } from "../../types";
import type { RenderClient } from "./renderClient";
import { buildStoredZip } from "./zip";

export type LocalExportFormat = "pdf" | "png_zip";

type DevOverride = "off" | "fail" | null;

function devOverride(): DevOverride {
  if (!import.meta.env.DEV) return null;
  try {
    const value = localStorage.getItem("hw.localExport");
    if (value === "off" || value === "fail") return value;
  } catch {
    // ignore storage errors
  }
  return null;
}

export function isLocalExportSupported(): boolean {
  if (devOverride() === "off") return false;
  if (typeof window === "undefined" || typeof Blob === "undefined" || typeof Worker === "undefined") {
    return false;
  }
  if (typeof WebAssembly === "undefined") return false;
  const ua = navigator.userAgent || "";
  if (/Android|iPhone|iPad|iPod|Mobile|HarmonyOS/i.test(ua)) return false;
  return typeof window.matchMedia === "function" && window.matchMedia("(pointer: fine)").matches;
}

export async function buildLocalExport(
  client: RenderClient,
  params: UiParams,
  seed: number,
  pages: number,
  format: LocalExportFormat,
  onProgress: (msg: string) => void,
): Promise<{ blob: Blob; fileName: string }> {
  if (devOverride() === "fail") {
    onProgress("本地渲染中…");
    throw new Error("本地导出调试失败（hw.localExport=fail）");
  }
  if (format === "pdf") {
    const pdf = await client.exportPdf(params, seed, ({ current, total }) => {
      onProgress(`渲染 PDF 第 ${current}/${total} 页…`);
    });
    onProgress("写入 PDF…");
    return {
      blob: new Blob([pdf], { type: "application/pdf" }),
      fileName: "handwrite.pdf",
    };
  }

  const entries: { name: string; data: Uint8Array }[] = [];
  for (let page = 0; page < pages; page += 1) {
    const pageNumber = page + 1;
    onProgress(`渲染第 ${pageNumber}/${pages} 页…`);
    const png = await client.renderPage(params, page, seed);
    entries.push({
      name: `page-${String(pageNumber).padStart(3, "0")}.png`,
      data: new Uint8Array(png),
    });
  }
  onProgress("打包 ZIP…");
  return {
    blob: buildStoredZip(entries),
    fileName: "handwrite-png.zip",
  };
}
