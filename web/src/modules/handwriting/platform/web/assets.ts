import type { AssetManifest, BackgroundAsset, FontAsset } from "../../../../generated";

const API_BASE = (import.meta.env.VITE_API_BASE || "").replace(/\/$/, "");
const MANIFEST_URL = `${API_BASE}/api/assets/manifest`;
const CACHE_NAME = "handwrite-assets-v1";
const IDLE_TIMEOUT_MS = 30_000;
const MEMORY_BUDGET_BYTES = 64 * 1024 * 1024;

let manifestPromise: Promise<AssetManifest> | null = null;
const memoryCache = new Map<string, Uint8Array>();
let memoryBytes = 0;

function memoryGet(url: string): Uint8Array | undefined {
  const bytes = memoryCache.get(url);
  if (!bytes) return undefined;
  memoryCache.delete(url);
  memoryCache.set(url, bytes);
  return bytes;
}

function memoryPut(url: string, bytes: Uint8Array): void {
  const size = bytes.byteLength;
  if (size > MEMORY_BUDGET_BYTES) return;
  const previous = memoryCache.get(url);
  if (previous) {
    memoryCache.delete(url);
    memoryBytes -= previous.byteLength;
  }
  while (memoryBytes + size > MEMORY_BUDGET_BYTES && memoryCache.size > 0) {
    const oldest = memoryCache.keys().next().value;
    if (oldest === undefined) break;
    const evicted = memoryCache.get(oldest);
    memoryCache.delete(oldest);
    if (evicted) memoryBytes -= evicted.byteLength;
  }
  memoryCache.set(url, bytes);
  memoryBytes += size;
}

export type AssetProgressEvent = {
  url: string;
  label: string;
  loaded: number;
  total: number;
  state: "start" | "progress" | "done" | "error";
  message?: string;
};

type AssetProgressListener = (event: AssetProgressEvent) => void;
const progressListeners = new Set<AssetProgressListener>();

/** 订阅资源下载进度；返回取消订阅函数。 */
export function subscribeAssetProgress(fn: AssetProgressListener): () => void {
  progressListeners.add(fn);
  return () => progressListeners.delete(fn);
}

export function reportAssetProgress(event: AssetProgressEvent): void {
  for (const fn of progressListeners) {
    try {
      fn(event);
    } catch {
      // 单个订阅者异常不影响下载流程。
    }
  }
}

export function loadManifest(force = false): Promise<AssetManifest> {
  if (!manifestPromise || force) {
    manifestPromise = fetch(MANIFEST_URL, { cache: "no-cache" })
      .then(async (res) => {
        if (!res.ok) {
          throw new Error(`加载资产清单失败：HTTP ${res.status}`);
        }
        const manifest = (await res.json()) as AssetManifest;
        schedulePrune(manifest);
        return manifest;
      })
      .catch((err) => {
        // 失败的 promise 不能缓存，否则网络恢复后的「重试」永远拿旧异常
        manifestPromise = null;
        const message = err instanceof Error ? err.message : String(err);
        throw new Error(
          message.includes("加载资产清单") ? message : "加载资产清单失败（网络异常）",
        );
      });
  }
  return manifestPromise;
}

type FetchOptions = { label?: string };

const inflight = new Map<string, Promise<Uint8Array>>();

export function fetchAssetBytes(
  url: string,
  expectedSha256?: string,
  options: FetchOptions = {},
): Promise<Uint8Array> {
  const cachedMemory = memoryGet(url);
  if (cachedMemory) return Promise.resolve(cachedMemory);

  const pending = inflight.get(url);
  if (pending) return pending;

  const label = options.label ?? url;
  const task = loadResource(url, expectedSha256, label).finally(() => {
    inflight.delete(url);
  });
  inflight.set(url, task);
  return task;
}

async function loadResource(
  url: string,
  expectedSha256: string | undefined,
  label: string,
): Promise<Uint8Array> {
  const cached = await readPersistent(url);
  if (cached) {
    if (await verifySha256(cached, expectedSha256)) {
      memoryPut(url, cached);
      return cached;
    }
    await deletePersistent(url);
  }

  const bytes = await fetchStreaming(url, label);
  if (!(await verifySha256(bytes, expectedSha256))) {
    throw new Error(`资源校验失败：${url}`);
  }
  memoryPut(url, bytes);
  await writePersistent(url, bytes);
  return bytes;
}

async function readPersistent(url: string): Promise<Uint8Array | null> {
  if (typeof caches === "undefined") return null;
  try {
    const cache = await caches.open(CACHE_NAME);
    const hit = await cache.match(url);
    if (!hit) return null;
    return new Uint8Array(await hit.arrayBuffer());
  } catch {
    return null;
  }
}

async function writePersistent(url: string, bytes: Uint8Array): Promise<void> {
  if (typeof caches === "undefined") return;
  try {
    const cache = await caches.open(CACHE_NAME);
    await cache.put(
      url,
      new Response(bytes.slice().buffer, {
        headers: { "Content-Type": "application/octet-stream" },
      }),
    );
  } catch {
    // 配额不足或隐私模式下写入失败时降级为仅内存缓存。
  }
}

async function deletePersistent(url: string): Promise<void> {
  if (typeof caches === "undefined") return;
  try {
    const cache = await caches.open(CACHE_NAME);
    await cache.delete(url);
  } catch {
    // 忽略缓存删除失败。
  }
}

async function pruneStaleEntries(activeUrls: Set<string>): Promise<void> {
  if (typeof caches === "undefined") return;
  try {
    const cache = await caches.open(CACHE_NAME);
    const requests = await cache.keys();
    for (const request of requests) {
      if (!activeUrls.has(request.url)) {
        await cache.delete(request);
      }
    }
  } catch {
    // 清理失败不影响资源加载。
  }
}

function absoluteUrl(url: string): string {
  try {
    return new URL(url, location.href).href;
  } catch {
    return url;
  }
}

function schedulePrune(manifest: AssetManifest): void {
  const activeUrls = new Set<string>();
  for (const font of manifest.fonts) activeUrls.add(absoluteUrl(font.fileUrl));
  for (const font of manifest.printFonts ?? []) activeUrls.add(absoluteUrl(font.fileUrl));
  for (const background of manifest.backgrounds) activeUrls.add(absoluteUrl(background.fileUrl));
  void pruneStaleEntries(activeUrls);
}

async function fetchStreaming(url: string, label: string): Promise<Uint8Array> {
  const controller = new AbortController();
  let idleTimer: ReturnType<typeof setTimeout> | undefined;
  const armIdleTimer = () => {
    if (idleTimer !== undefined) clearTimeout(idleTimer);
    idleTimer = setTimeout(() => controller.abort(), IDLE_TIMEOUT_MS);
  };

  const cleanup = () => {
    if (idleTimer !== undefined) clearTimeout(idleTimer);
    idleTimer = undefined;
  };

  armIdleTimer();
  try {
    const res = await fetch(url, { signal: controller.signal });
    if (!res.ok) throw new Error(`加载资源失败：${label}（HTTP ${res.status}）`);

    const total = Number(res.headers.get("Content-Length")) || 0;
    if (!res.body) {
      const bytes = new Uint8Array(await res.arrayBuffer());
      reportAssetProgress({ url, label, loaded: bytes.byteLength, total: bytes.byteLength, state: "progress" });
      return bytes;
    }

    const reader = res.body.getReader();
    const chunks: Uint8Array[] = [];
    let loaded = 0;
    let lastEmit = 0;
    let lastPercent = -1;

    for (;;) {
      armIdleTimer();
      const { done, value } = await reader.read();
      if (done) break;
      chunks.push(value);
      loaded += value.byteLength;

      const percent = total > 0 ? Math.floor((loaded / total) * 100) : -1;
      const now = Date.now();
      if (now - lastEmit >= 100 || percent !== lastPercent) {
        lastEmit = now;
        lastPercent = percent;
        reportAssetProgress({ url, label, loaded, total, state: "progress" });
      }
    }

    const bytes = new Uint8Array(loaded);
    let offset = 0;
    for (const chunk of chunks) {
      bytes.set(chunk, offset);
      offset += chunk.byteLength;
    }
    reportAssetProgress({ url, label, loaded, total: total || loaded, state: "progress" });
    return bytes;
  } catch (err) {
    if (controller.signal.aborted) {
      throw new Error(`下载超时（${IDLE_TIMEOUT_MS / 1000} 秒无响应）：${label}`);
    }
    const message = err instanceof Error ? err.message : String(err);
    if (message.startsWith("加载资源失败")) throw err;
    throw new Error(`加载资源失败：${label}（网络异常）`);
  } finally {
    cleanup();
  }
}

export async function fontBytes(font: FontAsset): Promise<Uint8Array> {
  return fetchAssetBytes(font.fileUrl, font.sha256, { label: font.name });
}

export async function backgroundBytes(background: BackgroundAsset): Promise<Uint8Array> {
  return fetchAssetBytes(background.fileUrl, background.sha256, { label: background.name });
}

export function findManifestFont(manifest: AssetManifest, id: string): FontAsset | undefined {
  return (
    manifest.fonts.find((f) => f.id === id) ??
    (manifest.printFonts ?? []).find((f) => f.id === id)
  );
}

export function findBackground(manifest: AssetManifest, id: string): BackgroundAsset | undefined {
  return manifest.backgrounds.find((b) => b.id === id);
}

async function sha256Hex(bytes: Uint8Array): Promise<string | null> {
  const subtle = globalThis.crypto?.subtle;
  if (!subtle) return null;
  const digest = await subtle.digest("SHA-256", bytes.slice().buffer);
  return Array.from(new Uint8Array(digest))
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}

async function verifySha256(
  bytes: Uint8Array,
  expectedSha256: string | undefined,
): Promise<boolean> {
  if (!expectedSha256) return true;
  const actual = await sha256Hex(bytes);
  // 非安全上下文没有 WebCrypto，跳过校验让资源仍可加载。
  if (actual === null) return true;
  return actual === expectedSha256.toLowerCase();
}
