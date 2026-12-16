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
  findManifestFont,
  fontBytes,
  loadManifest,
  reportAssetProgress,
} from "./platform/web/assets";
import {
  addSessionFontFromFile,
  getLocalFontEntry,
  normalizeFontFamily,
} from "./platform/web/localFonts";
import { RenderClient } from "./platform/web/renderClient";
import {
  JobsError,
  authorizeLocalExport,
  completeLocalExport,
  createExport,
  createImport,
  downloadRemote,
  fetchPageBlob,
  newIdempotencyKey,
  releaseLocalExport,
  uploadAsset,
  waitExport,
  waitImport,
  type ExportJob,
  type LocalExportGrant,
} from "./platform/web/jobs";
import { buildLocalExport, isLocalExportSupported } from "./platform/web/localExport";
import { getLicenseKey, licenseErrorText } from "./platform/web/license";

export const assetUrl = (path: string): string => path;

const files = new Map<string, File>();
const registered = new Set<string>();
let client: RenderClient | null = null;
let currentSeed = randomSeed();
let lastSeed = 0;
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
    lastSeed = seed;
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

  async exportFiles(
    params: UiParams,
    _dir: string,
    onProgress?: (message: string) => void,
  ): Promise<string[]> {
    const name = await runExport(params, "png_zip", onProgress);
    return [name];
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

  async exportPdf(
    params: UiParams,
    _path: string,
    onProgress?: (message: string) => void,
  ): Promise<void> {
    await runExport(params, "pdf", onProgress);
  },

  lastPreviewSeed(): number {
    return lastSeed;
  },

  async importDocx(path: string, fontSize: number): Promise<DocxImportOutput> {
    const file = files.get(path);
    if (!file) throw new Error("文件已失效，请重新选择");
    const bytes = new Uint8Array(await file.arrayBuffer());
    return getClient().parseDocx(bytes, fontSize);
  },

  /** 把内存中的 DOCX 字节登记为本地文件，返回可供 importDocx 使用的路径。 */
  registerDocx(bytes: Uint8Array, name: string): string {
    const fileName = name.toLowerCase().endsWith(".docx") ? name : `${name}.docx`;
    const type = "application/vnd.openxmlformats-officedocument.wordprocessingml.document";
    return registerFile(new File([bytes.slice().buffer], fileName, { type }));
  },

  async importDocument(
    path: string,
    extractRegions?: boolean,
    onProgress?: (stage: string) => void,
  ): Promise<DocumentImportResult> {
    const file = files.get(path);
    if (!file) throw new Error("文件已失效，请重新选择");
    const created = await createImport(file, file.name, !!extractRegions);
    onProgress?.("queued");
    const job = await waitImport(created.id, (update) => {
      if (update.stage) onProgress?.(update.stage);
    });
    if (job.status === "failed") {
      throw new JobsError(
        job.errorCode || "CONVERT_FAILED",
        licenseErrorText(job.errorCode, job.errorMessage || undefined),
      );
    }
    const pageUrls = job.pages ?? [];
    if (!pageUrls.length) throw new Error("未得到任何页面");
    onProgress?.("downloading");
    const pages: string[] = [];
    for (let index = 0; index < pageUrls.length; index += 1) {
      const blob = await fetchPageBlob(pageUrls[index].url);
      const name = `page-${String(index + 1).padStart(3, "0")}.png`;
      pages.push(registerFile(new File([blob], name, { type: "image/png" })));
    }
    return {
      pages,
      regions: job.regions ?? [],
      ommlCount: job.ommlCount ?? 0,
    };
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
    if (path.startsWith("local-font://")) return getLocalFontEntry(path) !== undefined;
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

function assetKind(uri: string): "font" | "background" {
  const lower = uri.toLowerCase();
  if (lower.startsWith("local-font://")) return "font";
  return lower.includes("//font/") || /\.(ttf|ttc|otf)(\?|$)/.test(lower) ? "font" : "background";
}

function assetFileName(uri: string, kind: "font" | "background", index: number): string {
  const raw = decodeURIComponent(uri.split("/").pop() || "");
  const base = raw.replace(/[^A-Za-z0-9._-]/g, "").slice(-48);
  if (base && /\.[A-Za-z0-9]+$/.test(base)) return base;
  return `${kind}-${index}${kind === "font" ? ".ttf" : ".png"}`;
}

const PENDING_EXPORT_KEY = "hw.pendingExport";
const PENDING_EXPORT_TTL_MS = 15 * 60 * 1000;

interface PendingExport {
  id: string;
  format: "pdf" | "png_zip";
  at: number;
}

function readPendingExport(): PendingExport | null {
  try {
    const raw = localStorage.getItem(PENDING_EXPORT_KEY);
    if (!raw) return null;
    const value = JSON.parse(raw) as Partial<PendingExport>;
    if (!value.id) return null;
    if (Date.now() - Number(value.at ?? 0) > PENDING_EXPORT_TTL_MS) {
      localStorage.removeItem(PENDING_EXPORT_KEY);
      return null;
    }
    return {
      id: value.id,
      format: value.format === "png_zip" ? "png_zip" : "pdf",
      at: Number(value.at ?? 0),
    };
  } catch {
    return null;
  }
}

function clearPendingExport(): void {
  try {
    localStorage.removeItem(PENDING_EXPORT_KEY);
  } catch {
    // ignore
  }
}

async function finishExport(
  job: ExportJob,
  format: "pdf" | "png_zip",
  onProgress?: (message: string) => void,
): Promise<string> {
  if (job.status === "failed") {
    throw new JobsError(
      job.error_code || "RENDER_FAILED",
      licenseErrorText(job.error_code, job.error_message || undefined),
    );
  }
  if (!job.download_url) throw new JobsError("INTERNAL", "服务未返回下载地址");
  onProgress?.(format === "png_zip" ? "下载压缩包…" : "下载 PDF…");
  const fileName = job.file_name || (format === "png_zip" ? "handwrite-png.zip" : "handwrite.pdf");
  await downloadRemote(job.download_url, fileName);
  return fileName;
}

async function runServerJob(
  params: UiParams,
  format: "pdf" | "png_zip",
  key: string,
  seed: number,
  pages: number,
  onProgress?: (message: string) => void,
  grant?: { id: string; token: string; idempotencyKey: string },
  onGrantConsumed?: () => void,
): Promise<string> {
  const bindings = [];
  let index = 0;
  for (const uri of collectAssetUris(params)) {
    const kind = assetKind(uri);
    const bytes = await readBytes(uri);
    const { assetId } = await uploadAsset(bytes, kind, assetFileName(uri, kind, index));
    index += 1;
    bindings.push({ asset_id: assetId, uri });
  }

  onProgress?.("已提交渲染任务…");
  const created: ExportJob = await createExport(
    {
      key,
      format,
      params_format: "ui",
      pages,
      seed,
      params,
      assets: bindings,
      ...(grant ? { local_grant_id: grant.id, local_grant_token: grant.token } : {}),
    },
    undefined,
    grant?.idempotencyKey,
  );
  onGrantConsumed?.();
  const pending: PendingExport = { id: created.job_id, format, at: Date.now() };
  try {
    localStorage.setItem(PENDING_EXPORT_KEY, JSON.stringify(pending));
  } catch {
    // localStorage 不可用时仅本次会话轮询
  }
  try {
    const job = await waitExport(created.job_id, (update) => {
      if (update.status === "queued") onProgress?.("排队中…");
      else if (update.status === "running") {
        onProgress?.(format === "png_zip" ? "渲染并打包中…" : "渲染 PDF 中…");
      }
    });
    return await finishExport(job, format, onProgress);
  } finally {
    clearPendingExport();
  }
}

async function completeLocalWithRetry(id: string, token: string): Promise<void> {
  let lastError: unknown;
  for (let attempt = 0; attempt < 3; attempt += 1) {
    try {
      await completeLocalExport(id, token);
      return;
    } catch (err) {
      lastError = err;
      if (attempt < 2) {
        await new Promise((resolve) => setTimeout(resolve, 400 * (attempt + 1)));
      }
    }
  }
  throw lastError;
}

async function runLocalExport(
  params: UiParams,
  format: "pdf" | "png_zip",
  key: string,
  onProgress?: (message: string) => void,
): Promise<string> {
  const seed = lastSeed || nextSeed();
  lastSeed = seed;
  const pages = await getClient().pageCount(params, seed);
  if (!pages) throw new JobsError("PAGE_LIMIT", "没有可导出的页面");
  if (pages > 100) throw new JobsError("PAGE_LIMIT", "页数超出限制（最多 100 页）");

  const idempotencyKey = newIdempotencyKey();
  const grant: LocalExportGrant = await authorizeLocalExport(
    { key, pages, format },
    undefined,
    idempotencyKey,
  );

  let settled = false;
  const onPageHide = () => {
    if (!settled) void releaseLocalExport(grant.grant_id, grant.token, true);
  };
  window.addEventListener("pagehide", onPageHide);
  const cleanup = () => {
    if (settled) return;
    settled = true;
    window.removeEventListener("pagehide", onPageHide);
  };

  const fallback = async (): Promise<string> => {
    console.warn("本地导出失败，切换服务端渲染");
    onProgress?.("本地渲染失败，切换服务端渲染…");
    let consumed = false;
    try {
      return await runServerJob(
        params,
        format,
        key,
        seed,
        pages,
        onProgress,
        { id: grant.grant_id, token: grant.token, idempotencyKey },
        () => {
          consumed = true;
          cleanup();
        },
      );
    } catch (err) {
      if (!consumed) {
        try {
          await releaseLocalExport(grant.grant_id, grant.token, false, "fallback failed");
        } catch {
          // best effort; reconcile will expire the grant
        }
      }
      cleanup();
      throw err;
    }
  };

  try {
    let built: { blob: Blob; fileName: string };
    try {
      built = await buildLocalExport(getClient(), params, seed, pages, format, (msg) => {
        onProgress?.(msg);
      });
    } catch (err) {
      console.warn("本地构建失败:", err instanceof Error ? err.message : String(err));
      return await fallback();
    }

    try {
      await completeLocalWithRetry(grant.grant_id, grant.token);
    } catch (err) {
      console.warn("本地导出确认失败:", err instanceof Error ? err.message : String(err));
      return await fallback();
    }
    cleanup();
    onProgress?.(format === "png_zip" ? "下载压缩包…" : "下载 PDF…");
    downloadBlob(built.blob, built.fileName);
    return built.fileName;
  } catch (err) {
    cleanup();
    throw err;
  }
}

async function runExport(
  params: UiParams,
  format: "pdf" | "png_zip",
  onProgress?: (message: string) => void,
): Promise<string> {
  const key = getLicenseKey();
  if (!key) throw new JobsError("MISSING_KEY", "请先输入授权码");
  onProgress?.("准备字体与底图…");
  await ensureAssets(params);
  if (isLocalExportSupported()) {
    return runLocalExport(params, format, key, onProgress);
  }
  const seed = lastSeed || nextSeed();
  lastSeed = seed;
  const pages = await getClient().pageCount(params, seed);
  if (!pages) throw new JobsError("PAGE_LIMIT", "没有可导出的页面");
  if (pages > 100) throw new JobsError("PAGE_LIMIT", "页数超出限制（最多 100 页）");
  return runServerJob(params, format, key, seed, pages, onProgress);
}

/** 页面刷新后恢复未完成的导出轮询；无待恢复任务时返回 null。 */
export async function resumePendingExport(
  onProgress?: (message: string) => void,
): Promise<string | null> {
  const pending = readPendingExport();
  if (!pending) return null;
  try {
    const job = await waitExport(pending.id, (update) => {
      if (update.status === "running") {
        onProgress?.(pending.format === "png_zip" ? "渲染并打包中…" : "渲染 PDF 中…");
      }
    });
    return await finishExport(job, pending.format, onProgress);
  } catch (err) {
    clearPendingExport();
    if (err instanceof JobsError && err.code === "NOT_FOUND") return null;
    throw err;
  }
}

export const dialogs = {
  pickFont: () => pickSessionFont(),
  pickImage: () => pickFile("image/png,image/jpeg,image/webp,image/bmp"),
  pickDocx: () => pickFile(".docx"),
  pickDocument: () => pickFile(".pdf,.docx"),
  pickPreset: () => pickFile(".json"),
  pickFolder: (_title?: string) => Promise.resolve("download"),
  savePresetAs: (_defaultDir: string) => Promise.resolve("handwrite-preset.json"),
  savePdf: () => Promise.resolve("handwrite.pdf"),
};

function pickRawFile(accept: string): Promise<File | null> {
  return new Promise((resolve) => {
    const input = document.createElement("input");
    input.type = "file";
    input.accept = accept;
    input.onchange = () => {
      resolve(input.files?.[0] ?? null);
    };
    input.oncancel = () => resolve(null);
    input.click();
  });
}

function pickFile(accept: string): Promise<string | null> {
  return pickRawFile(accept).then((file) => (file ? registerFile(file) : null));
}

async function pickSessionFont(): Promise<string | null> {
  const file = await pickRawFile(".ttf,.ttc,.otf");
  if (!file) return null;
  try {
    const manifest = await loadManifest().catch(() => null);
    const reservedFamilies = manifest
      ? manifest.fonts.map((font) => normalizeFontFamily(font.family?.trim() || font.id))
      : [];
    const font = await addSessionFontFromFile(file, { reservedFamilies });
    return font.uri;
  } catch {
    return null;
  }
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
    const font = manifest ? findManifestFont(manifest, id) : undefined;
    return font?.name ?? `字体 ${id}`;
  }
  if (uri.startsWith("local-font://")) {
    return getLocalFontEntry(uri)?.label ?? "本机字体";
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
  if (uri.startsWith("web-file://")) {
    const file = files.get(uri);
    if (!file) throw new Error("文件已失效");
    return new Uint8Array(await file.arrayBuffer());
  }
  if (uri.startsWith("local-font://")) {
    const entry = getLocalFontEntry(uri);
    if (!entry) throw new Error("本机字体已失效，请重新导入文档");
    return entry.bytes;
  }
  if (uri.startsWith("asset://font/")) {
    const id = uri.slice("asset://font/".length);
    const manifest = await loadManifest();
    const font = findManifestFont(manifest, id);
    if (!font) throw new Error("字体不存在");
    return fontBytes(font);
  }
  if (uri.startsWith("asset://image/")) {
    const id = uri.slice("asset://image/".length);
    const manifest = await loadManifest();
    const bg = manifest.backgrounds.find((b) => b.id === id);
    if (!bg) throw new Error("背景不存在");
    return backgroundBytes(bg);
  }
  if (uri.startsWith("asset://preset/")) {
    const id = uri.slice("asset://preset/".length);
    const manifest = await loadManifest();
    const preset = manifest.presets.find((p) => p.id === id);
    if (!preset) throw new Error("预设不存在");
    // 预设 JSON 随版本更新，不能进 CacheStorage（字体/背景才需要长期缓存）。
    const res = await fetch(preset.url, { cache: "no-cache" });
    if (!res.ok) throw new Error("预设加载失败");
    return new Uint8Array(await res.arrayBuffer());
  }
  return fetchAssetBytes(uri);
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
