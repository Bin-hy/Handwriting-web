import type { AssetManifest, FontAsset } from "../../generated";

const API_BASE = (import.meta.env.VITE_API_BASE || "").replace(/\/$/, "");
const MANIFEST_URL = `${API_BASE}/api/assets/manifest`;
// 与主站资产缓存共用同一 CacheStorage，同一字体只落一份持久缓存。
const CACHE_NAME = "handwrite-assets-v1";
const MEMORY_BUDGET_BYTES = 64 * 1024 * 1024;

let manifestPromise: Promise<AssetManifest> | null = null;
const memoryCache = new Map<string, Uint8Array>();
let memoryBytes = 0;
const inflight = new Map<string, Promise<Uint8Array>>();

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

function loadFontManifest(force = false): Promise<AssetManifest> {
  if (!manifestPromise || force) {
    manifestPromise = fetch(MANIFEST_URL, { cache: "no-cache" })
      .then(async (res) => {
        if (!res.ok) throw new Error(`加载字体清单失败：HTTP ${res.status}`);
        return (await res.json()) as AssetManifest;
      })
      .catch((err) => {
        manifestPromise = null;
        const message = err instanceof Error ? err.message : String(err);
        throw new Error(message.includes("加载字体清单") ? message : "加载字体清单失败（网络异常）");
      });
  }
  return manifestPromise;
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

async function sha256Hex(bytes: Uint8Array): Promise<string | null> {
  const subtle = globalThis.crypto?.subtle;
  if (!subtle) return null;
  const digest = await subtle.digest("SHA-256", bytes.slice().buffer);
  return Array.from(new Uint8Array(digest))
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}

async function verifySha256(bytes: Uint8Array, expectedSha256?: string): Promise<boolean> {
  if (!expectedSha256) return true;
  const actual = await sha256Hex(bytes);
  if (actual === null) return true;
  return actual === expectedSha256.toLowerCase();
}

/** 素材库字体清单（字体管理端发布的 manifest.fonts）。 */
export async function listAssetFonts(force = false): Promise<readonly FontAsset[]> {
  const manifest = await loadFontManifest(force);
  return manifest.fonts;
}

/** 读取素材库字体字节；内存 + CacheStorage 缓存，并按清单 sha256 校验。 */
export function loadAssetFontBytes(font: FontAsset): Promise<Uint8Array> {
  const url = font.fileUrl;
  const cached = memoryGet(url);
  if (cached) return Promise.resolve(cached);

  const pending = inflight.get(url);
  if (pending) return pending;

  const task = (async (): Promise<Uint8Array> => {
    const persistent = await readPersistent(url);
    if (persistent) {
      if (await verifySha256(persistent, font.sha256)) {
        memoryPut(url, persistent);
        return persistent;
      }
      await deletePersistent(url);
    }

    const res = await fetch(url);
    if (!res.ok) throw new Error(`加载字体失败：${font.name}（HTTP ${res.status}）`);
    const bytes = new Uint8Array(await res.arrayBuffer());
    if (!(await verifySha256(bytes, font.sha256))) {
      throw new Error(`字体校验失败：${url}`);
    }
    memoryPut(url, bytes);
    await writePersistent(url, bytes);
    return bytes;
  })().finally(() => {
    inflight.delete(url);
  });

  inflight.set(url, task);
  return task;
}
