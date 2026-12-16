import type { UiRegion } from "../../types";

const API_BASE = (import.meta.env.VITE_API_BASE || "").replace(/\/$/, "");

export type ImportStage = "queued" | "running" | "converting" | "rasterizing" | "extracting";

export interface ExportJob {
  job_id: string;
  status: "queued" | "running" | "succeeded" | "failed";
  pages: number;
  format: "pdf" | "png_zip";
  file_name: string;
  download_url?: string;
  error_code?: string | null;
  error_message?: string | null;
}

export interface ImportPageURL {
  url: string;
  width: number;
  height: number;
}

export interface ImportJob {
  id: string;
  status: "queued" | "running" | "succeeded" | "failed";
  stage?: string;
  pages?: ImportPageURL[];
  regions?: UiRegion[];
  ommlCount: number;
  errorCode?: string | null;
  errorMessage?: string | null;
}

export interface ExportAssetBinding {
  asset_id: string;
  uri: string;
}

export interface CreateExportBody {
  key: string;
  format: "pdf" | "png_zip";
  params_format: "ui";
  pages: number;
  seed: number;
  params: unknown;
  assets: ExportAssetBinding[];
  local_grant_id?: string;
  local_grant_token?: string;
}

export interface LocalExportGrant {
  grant_id: string;
  reservation_id: string;
  token: string;
  pages: number;
  format: "pdf" | "png_zip";
  expires_at: string;
  remaining_uses?: number;
}

export class JobsError extends Error {
  readonly code: string;

  constructor(code: string, message: string) {
    super(message);
    this.code = code;
  }
}

export function newIdempotencyKey(): string {
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID();
  const buf = new Uint8Array(16);
  crypto.getRandomValues(buf);
  return [...buf].map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function requestJSON<T>(path: string, init: RequestInit = {}): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`${API_BASE}${path}`, init);
  } catch {
    throw new JobsError("NETWORK", "网络异常，请检查连接后重试");
  }
  const text = await res.text();
  let body: unknown = null;
  if (text) {
    try {
      body = JSON.parse(text);
    } catch {
      body = null;
    }
  }
  if (!res.ok) {
    const data = (body ?? {}) as { code?: string; message?: string };
    throw new JobsError(data.code || `HTTP_${res.status}`, data.message || `请求失败（HTTP ${res.status}）`);
  }
  return body as T;
}

export async function uploadAsset(
  bytes: Uint8Array,
  kind: "font" | "background",
  filename: string,
  signal?: AbortSignal,
): Promise<{ assetId: string }> {
  const form = new FormData();
  form.append("kind", kind);
  form.append(
    "file",
    new Blob([new Uint8Array(bytes).buffer], { type: "application/octet-stream" }),
    filename,
  );
  const data = await requestJSON<{ asset_id: string }>("/api/v1/assets", {
    method: "POST",
    body: form,
    signal,
  });
  if (!data.asset_id) throw new JobsError("INTERNAL", "上传资源失败");
  return { assetId: data.asset_id };
}

export async function createExport(
  body: CreateExportBody,
  signal?: AbortSignal,
  idempotencyKey = newIdempotencyKey(),
): Promise<ExportJob> {
  return requestJSON<ExportJob>("/api/v1/exports", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": idempotencyKey,
    },
    body: JSON.stringify(body),
    signal,
  });
}

export async function authorizeLocalExport(
  body: { key: string; pages: number; format: "pdf" | "png_zip" },
  signal?: AbortSignal,
  idempotencyKey = newIdempotencyKey(),
): Promise<LocalExportGrant> {
  return requestJSON<LocalExportGrant>("/api/v1/local-exports/authorize", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": idempotencyKey,
    },
    body: JSON.stringify(body),
    signal,
  });
}

export async function completeLocalExport(id: string, token: string): Promise<void> {
  await requestJSON<{ ok: boolean }>(
    `/api/v1/local-exports/${encodeURIComponent(id)}/complete`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ token }),
    },
  );
}

export async function releaseLocalExport(
  id: string,
  token: string,
  keepalive = false,
  reason?: string,
): Promise<void> {
  const path = `/api/v1/local-exports/${encodeURIComponent(id)}/release`;
  if (keepalive) {
    const url = `${API_BASE}${path}`;
    try {
      const res = await fetch(url, {
        method: "POST",
        keepalive: true,
        headers: { "Content-Type": "text/plain" },
        body: token,
      });
      if (res.ok) return;
    } catch {
      // fall through to sendBeacon
    }
    try {
      navigator.sendBeacon?.(url, new Blob([token], { type: "text/plain" }));
    } catch {
      // best effort on pagehide
    }
    return;
  }
  await requestJSON<{ ok: boolean }>(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ token, reason }),
  });
}

export async function getExport(id: string, signal?: AbortSignal): Promise<ExportJob> {
  return requestJSON<ExportJob>(`/api/v1/exports/${encodeURIComponent(id)}`, { signal });
}

export interface CreateImportResponse {
  id: string;
  status: ImportJob["status"];
  ommlCount: number;
}

export async function createImport(
  file: Blob,
  filename: string,
  extractRegions: boolean,
  signal?: AbortSignal,
): Promise<CreateImportResponse> {
  const form = new FormData();
  form.append("file", file, filename);
  form.append("extract_regions", String(extractRegions));
  return requestJSON<CreateImportResponse>("/api/v1/imports", {
    method: "POST",
    headers: { "Idempotency-Key": newIdempotencyKey() },
    body: form,
    signal,
  });
}

export async function getImport(id: string, signal?: AbortSignal): Promise<ImportJob> {
  return requestJSON<ImportJob>(`/api/v1/imports/${encodeURIComponent(id)}`, { signal });
}

const POLL_INTERVAL_MS = 1000;
const EXPORT_TIMEOUT_MS = 10 * 60 * 1000;
const IMPORT_TIMEOUT_MS = 10 * 60 * 1000;

async function poll<T extends { status: string }>(
  fetchOne: (signal: AbortSignal) => Promise<T>,
  onUpdate: ((job: T) => void) | undefined,
  timeoutMs: number,
  signal?: AbortSignal,
): Promise<T> {
  const deadline = Date.now() + timeoutMs;
  while (true) {
    const job = await fetchOne(signal ?? new AbortController().signal);
    onUpdate?.(job);
    if (job.status === "succeeded" || job.status === "failed") return job;
    if (Date.now() > deadline) {
      throw new JobsError("TIMEOUT", "任务等待超时，请稍后重试");
    }
    await new Promise((resolve) => setTimeout(resolve, POLL_INTERVAL_MS));
  }
}

export function waitExport(
  id: string,
  onUpdate?: (job: ExportJob) => void,
  signal?: AbortSignal,
): Promise<ExportJob> {
  return poll((s) => getExport(id, s), onUpdate, EXPORT_TIMEOUT_MS, signal);
}

export function waitImport(
  id: string,
  onUpdate?: (job: ImportJob) => void,
  signal?: AbortSignal,
): Promise<ImportJob> {
  return poll((s) => getImport(id, s), onUpdate, IMPORT_TIMEOUT_MS, signal);
}

export async function downloadRemote(url: string, filename: string): Promise<void> {
  let res: Response;
  try {
    res = await fetch(url);
  } catch {
    throw new JobsError("NETWORK", "下载失败，请检查网络后重试");
  }
  if (!res.ok) throw new JobsError("DOWNLOAD_FAILED", `下载失败（HTTP ${res.status}）`);
  const blob = await res.blob();
  const objectUrl = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = objectUrl;
  anchor.download = filename;
  anchor.click();
  window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000);
}

export async function fetchPageBlob(url: string): Promise<Blob> {
  let res: Response;
  try {
    res = await fetch(url);
  } catch {
    throw new JobsError("NETWORK", "页图下载失败，请检查网络后重试");
  }
  if (!res.ok) throw new JobsError("DOWNLOAD_FAILED", `页图下载失败（HTTP ${res.status}）`);
  return res.blob();
}
