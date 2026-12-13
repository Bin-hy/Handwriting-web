//! Web 平台 API：保持与桌面 `api.desktop.ts` 相同的导出形状，
//! 让现有 store/组件无需重写即可切换到 WASM 预览。

import type {
  AutoFitResult,
  DocxImportOutput,
  DocumentImportResult,
  DownloadProgressPayload,
  MissingAsset,
  PngPage,
  PresetItem,
  SystemFontItem,
  UiParams,
  UpdateInfo,
} from "./types";
import type { AssetManifest } from "./generated";
import {
  backgroundBytes,
  fetchAssetBytes,
  fontBytes,
  loadManifest,
  reportAssetProgress,
} from "./platform/web/assets";
import { RenderClient } from "./platform/web/renderClient";

export const assetUrl = (path: string): string => path;

const files = new Map<string, File>();
const registered = new Set<string>();
const byteCache = new Map<string, Uint8Array>();
let client: RenderClient | null = null;
let currentSeed = randomSeed();
let lastUrls: string[] = [];

function getClient(): RenderClient {
  if (!client) client = new RenderClient();
  return client;
}

function randomSeed(): number {
  const buf = new Uint32Array(1);
  crypto.getRandomValues(buf);
  return buf[0] || 1;
}

function nextSeed(): number {
  currentSeed = (currentSeed + 1) >>> 0;
  return currentSeed || 1;
}

function registerFile(file: File): string {
  const id = crypto.randomUUID();
  const path = `web-file://${id}/${encodeURIComponent(file.name)}`;
  files.set(path, file);
  return path;
}

export const api = {
  async renderPreview(params: UiParams): Promise<PngPage[]> {
    await ensureAssets(params);
    const seed = nextSeed();
    const out = await getClient().renderPreview(params, seed);
    for (const url of lastUrls) URL.revokeObjectURL(url);
    lastUrls = out.pages.map((p) =>
      URL.createObjectURL(new Blob([p.png], { type: "image/png" })),
    );
    return out.pages.map((p, index) => ({
      path: "",
      url: lastUrls[index],
      width: p.width,
      height: p.height,
    }));
  },

  async exportFiles(_params: UiParams, _dir: string): Promise<string[]> {
    throw new Error("Web 导出服务尚未接入（T6）");
  },

  /** 本地 WASM 标定字体/底稿并解算布局。 */
  async autoFitLayout(
    fontPath: string,
    backgroundPath: string,
    text: string,
    miswriteRate: number,
  ): Promise<AutoFitResult> {
    await ensureAsset(fontPath);
    await ensureAsset(backgroundPath);
    return getClient().autoFit(fontPath, backgroundPath, {
      textHasMixedWidth: /[A-Za-z0-9]/.test(text),
      miswriteRate,
    });
  },

  async exportPdf(_params: UiParams, _path: string): Promise<void> {
    throw new Error("Web 导出服务尚未接入（T6）");
  },

  async importDocx(path: string, fontSize: number): Promise<DocxImportOutput> {
    const file = files.get(path);
    if (!file) throw new Error("文件已失效，请重新选择");
    const bytes = new Uint8Array(await file.arrayBuffer());
    return getClient().parseDocx(bytes, fontSize);
  },

  async importDocument(_path: string, _extractRegions?: boolean): Promise<DocumentImportResult> {
    throw new Error("Web 文档底图导入尚未接入（T5）");
  },

  async listPresets(): Promise<PresetItem[]> {
    const manifest = await loadManifest();
    return manifest.presets.map((p) => ({
      name: p.name,
      path: `asset://preset/${p.id}`,
    }));
  },

  async loadPreset(path: string): Promise<UiParams> {
    const text = await readText(path);
    return JSON.parse(text) as UiParams;
  },

  async savePreset(params: UiParams, _path: string): Promise<void> {
    const blob = new Blob([JSON.stringify(params, null, 2)], {
      type: "application/json",
    });
    downloadBlob(blob, "handwrite-preset.json");
  },

  async missingAssets(params: UiParams): Promise<MissingAsset[]> {
    const missing: MissingAsset[] = [];
    for (const uri of collectAssetUris(params)) {
      try {
        await readBytes(uri);
      } catch {
        missing.push({
          label: uri.includes("//font/") ? "字体" : "背景",
          path: uri,
        });
      }
    }
    return missing;
  },

  async defaultPresetDir(): Promise<string> {
    return "presets";
  },

  async pathExists(path: string): Promise<boolean> {
    if (path.startsWith("web-file://")) return files.has(path);
    if (path.startsWith("blob:") || path.startsWith("data:")) return true;
    if (path.startsWith("asset://font/")) {
      const manifest = await loadManifest();
      return manifest.fonts.some((f) => `asset://font/${f.id}` === path);
    }
    if (path.startsWith("asset://image/")) {
      const manifest = await loadManifest();
      return manifest.backgrounds.some((b) => `asset://image/${b.id}` === path);
    }
    return false;
  },

  async imageDimensions(path: string): Promise<[number, number] | null> {
    try {
      const bytes = await readBytes(path);
      const bitmap = await createImageBitmap(
        new Blob([new Uint8Array(bytes).buffer], { type: "application/octet-stream" }),
      );
      const size: [number, number] = [bitmap.width, bitmap.height];
      bitmap.close();
      return size;
    } catch {
      return null;
    }
  },

  async checkForUpdates(_currentVersion: string): Promise<UpdateInfo> {
    return {
      version: "",
      tagName: "",
      title: "",
      body: "",
      htmlUrl: "",
      assetName: "",
      assetUrl: "",
      assetSize: 0,
      hasUpdate: false,
    };
  },

  async downloadUpdate(_url: string, _fileName?: string): Promise<string> {
    throw new Error("Web 版不支持自动更新");
  },

  async applyPortableUpdate(_newFilePath: string): Promise<void> {
    throw new Error("Web 版不支持自动更新");
  },

  async openUrl(url: string): Promise<void> {
    window.open(url, "_blank", "noopener,noreferrer");
  },

  getSystemTheme(): Promise<string> {
    return Promise.resolve(
      window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light",
    );
  },

  onSystemThemeChanged(cb: (theme: string) => void): () => void {
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const handler = () => cb(media.matches ? "dark" : "light");
    media.addEventListener("change", handler);
    return () => media.removeEventListener("change", handler);
  },

  onDownloadProgress(_cb: (payload: DownloadProgressPayload) => void): () => void {
    return () => {};
  },

  async listSystemFonts(): Promise<SystemFontItem[]> {
    const manifest = await loadManifest();
    return manifest.fonts.map((f) => ({
      name: f.name,
      family: f.name,
      path: `asset://font/${f.id}`,
    }));
  },
};

export const dialogs = {
  pickFont: () => pickFile(".ttf,.ttc,.otf"),
  pickImage: () => pickFile("image/png,image/jpeg,image/webp,image/bmp"),
  pickDocx: () => pickFile(".docx"),
  pickDocument: () => pickFile(".pdf,.docx"),
  pickPreset: () => pickFile(".json"),
  pickFolder: (_title?: string) => Promise.resolve("download"),
  savePresetAs: (_defaultDir: string) => Promise.resolve("handwrite-preset.json"),
  savePdf: () => Promise.resolve("handwrite.pdf"),
};

function pickFile(accept: string): Promise<string | null> {
  return new Promise((resolve) => {
    const input = document.createElement("input");
    input.type = "file";
    input.accept = accept;
    input.onchange = () => {
      const file = input.files?.[0];
      resolve(file ? registerFile(file) : null);
    };
    input.click();
  });
}

async function ensureAsset(uri: string): Promise<void> {
  if (!uri || registered.has(uri)) return;
  const manifest = await loadManifest().catch(() => null);
  const label = assetLabel(uri, manifest);
  reportAssetProgress({ url: uri, label, loaded: 0, total: 0, state: "start" });
  try {
    const bytes = await readBytes(uri);
    await getClient().putAsset(uri, bytes);
    registered.add(uri);
    reportAssetProgress({ url: uri, label, loaded: bytes.byteLength, total: bytes.byteLength, state: "done" });
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    reportAssetProgress({ url: uri, label, loaded: 0, total: 0, state: "error", message });
    throw err;
  }
}

async function ensureAssets(params: UiParams): Promise<void> {
  const pending = collectAssetUris(params).filter((uri) => !registered.has(uri));
  for (const uri of pending) await ensureAsset(uri);
}

function assetLabel(uri: string, manifest: AssetManifest | null): string {
  if (uri.startsWith("asset://font/")) {
    const id = uri.slice("asset://font/".length);
    return manifest?.fonts.find((f) => f.id === id)?.name ?? `字体 ${id}`;
  }
  if (uri.startsWith("asset://image/")) {
    const id = uri.slice("asset://image/".length);
    return manifest?.backgrounds.find((b) => b.id === id)?.name ?? `背景 ${id}`;
  }
  if (uri.startsWith("asset://preset/")) {
    const id = uri.slice("asset://preset/".length);
    return manifest?.presets.find((p) => p.id === id)?.name ?? `方案 ${id}`;
  }
  if (uri.startsWith("web-file://")) return "本地文件";
  return uri.split("/").pop() || uri;
}

function collectAssetUris(params: UiParams): string[] {
  const out = new Set<string>();
  const add = (uri?: string | null) => {
    if (uri && uri.trim()) out.add(uri.trim());
  };
  add(params.fontPath);
  add(params.backgroundPath);
  params.backgroundPages.forEach(add);
  params.roles?.forEach((r) => add(r.fontPath));
  params.paragraphs.forEach((p) =>
    p.runs?.forEach((run) => add(run.style?.fontPath)),
  );
  params.regions.forEach((r) => {
    add(r.fontPath);
    r.paragraphs?.forEach((p) =>
      p.runs?.forEach((run) => add(run.style?.fontPath)),
    );
  });
  return [...out];
}

async function readBytes(uri: string): Promise<Uint8Array> {
  const cacheable = !uri.startsWith("asset://preset/");
  const cached = cacheable ? byteCache.get(uri) : undefined;
  if (cached) return cached;

  let bytes: Uint8Array;
  if (uri.startsWith("web-file://")) {
    const file = files.get(uri);
    if (!file) throw new Error("文件已失效");
    bytes = new Uint8Array(await file.arrayBuffer());
  } else if (uri.startsWith("asset://font/")) {
    const id = uri.slice("asset://font/".length);
    const manifest = await loadManifest();
    const font = manifest.fonts.find((f) => f.id === id);
    if (!font) throw new Error("字体不存在");
    bytes = await fontBytes(font);
  } else if (uri.startsWith("asset://image/")) {
    const id = uri.slice("asset://image/".length);
    const manifest = await loadManifest();
    const bg = manifest.backgrounds.find((b) => b.id === id);
    if (!bg) throw new Error("背景不存在");
    bytes = await backgroundBytes(bg);
  } else if (uri.startsWith("asset://preset/")) {
    const id = uri.slice("asset://preset/".length);
    const manifest = await loadManifest();
    const preset = manifest.presets.find((p) => p.id === id);
    if (!preset) throw new Error("预设不存在");
    // 预设 JSON 随版本更新，不能进 CacheStorage（字体/背景才需要长期缓存）。
    const res = await fetch(preset.url, { cache: "no-cache" });
    if (!res.ok) throw new Error("预设加载失败");
    bytes = new Uint8Array(await res.arrayBuffer());
  } else {
    bytes = await fetchAssetBytes(uri);
  }
  if (cacheable) byteCache.set(uri, bytes);
  return bytes;
}

async function readText(uri: string): Promise<string> {
  if (uri.startsWith("web-file://")) {
    const file = files.get(uri);
    if (!file) throw new Error("文件已失效");
    return file.text();
  }
  const bytes = await readBytes(uri);
  return new TextDecoder().decode(bytes);
}

function downloadBlob(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
