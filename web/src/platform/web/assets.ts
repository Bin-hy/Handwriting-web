import type { AssetManifest, BackgroundAsset, FontAsset } from "../../generated";

const API_BASE = (import.meta.env.VITE_API_BASE || "").replace(/\/$/, "");
const MANIFEST_URL = `${API_BASE}/api/assets/manifest`;
const CACHE_NAME = "handwrite-assets-v1";

let manifestPromise: Promise<AssetManifest> | null = null;
const memoryCache = new Map<string, Uint8Array>();

export function loadManifest(force = false): Promise<AssetManifest> {
  if (!manifestPromise || force) {
    manifestPromise = fetch(MANIFEST_URL, { cache: "no-cache" }).then(async (res) => {
      if (!res.ok) {
        throw new Error(`加载资产清单失败：HTTP ${res.status}`);
      }
      return (await res.json()) as AssetManifest;
    });
  }
  return manifestPromise;
}

export async function fetchAssetBytes(url: string, expectedSha256?: string): Promise<Uint8Array> {
  const cachedMemory = memoryCache.get(url);
  if (cachedMemory) return cachedMemory;

  let bytes: Uint8Array | null = null;
  if (typeof caches !== "undefined") {
    try {
      const cache = await caches.open(CACHE_NAME);
      const hit = await cache.match(url);
      if (hit) bytes = new Uint8Array(await hit.arrayBuffer());
    } catch {
      // Cache Storage 在非安全上下文/隐私模式下可能不可用，回退到内存。
    }
  }

  if (!bytes) {
    const res = await fetch(url);
    if (!res.ok) throw new Error(`加载资源失败：${url}（HTTP ${res.status}）`);
    bytes = new Uint8Array(await res.arrayBuffer());
    if (typeof caches !== "undefined") {
      try {
        const cache = await caches.open(CACHE_NAME);
        await cache.put(url, new Response(bytes.slice().buffer, { headers: { "Content-Type": "application/octet-stream" } }));
      } catch {
        // 忽略缓存写入失败。
      }
    }
  }

  if (expectedSha256) {
    const actual = await sha256Hex(bytes);
    if (actual !== expectedSha256.toLowerCase()) {
      throw new Error(`资源校验失败：${url}`);
    }
  }

  memoryCache.set(url, bytes);
  return bytes;
}

export async function fontBytes(font: FontAsset): Promise<Uint8Array> {
  return fetchAssetBytes(font.fileUrl, font.sha256);
}

export async function backgroundBytes(background: BackgroundAsset): Promise<Uint8Array> {
  return fetchAssetBytes(background.fileUrl, background.sha256);
}

export function findFont(manifest: AssetManifest, id: string): FontAsset | undefined {
  return manifest.fonts.find((f) => f.id === id);
}

export function findBackground(manifest: AssetManifest, id: string): BackgroundAsset | undefined {
  return manifest.backgrounds.find((b) => b.id === id);
}

async function sha256Hex(bytes: Uint8Array): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", bytes.slice().buffer);
  return Array.from(new Uint8Array(digest))
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}
