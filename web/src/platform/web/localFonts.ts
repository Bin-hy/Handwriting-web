import { matchFontItem } from "./fontMatch";

const MAX_LOCAL_FONT_BYTES = 30 * 1024 * 1024;

export type LocalFontExt = "ttf" | "otf" | "ttc";

interface LocalFontDataLike {
  family: string;
  fullName: string;
  postscriptName: string;
  style?: string;
  blob: () => Promise<Blob>;
}

export interface LocalFontDescriptor {
  family: string;
  fullName: string;
  postscriptName: string;
  style?: string;
}

export interface LocalFontEntry extends LocalFontDescriptor {
  uri: string;
  label: string;
  bytes: Uint8Array;
  ext: LocalFontExt;
}

const descriptorSources = new WeakMap<LocalFontDescriptor, LocalFontDataLike>();
const entries = new Map<string, LocalFontEntry>();
let descriptorsPromise: Promise<LocalFontDescriptor[] | null> | null = null;

export function isLocalFontAccessSupported(): boolean {
  if (typeof window === "undefined") return false;
  if (typeof window.isSecureContext === "boolean" && !window.isSecureContext) return false;
  return typeof (window as unknown as { queryLocalFonts?: unknown }).queryLocalFonts === "function";
}

export function loadLocalFontDescriptors(): Promise<LocalFontDescriptor[] | null> {
  if (!isLocalFontAccessSupported()) return Promise.resolve(null);
  if (!descriptorsPromise) {
    const query = (window as unknown as {
      queryLocalFonts: () => Promise<LocalFontDataLike[]>;
    }).queryLocalFonts.bind(window);
    descriptorsPromise = query()
      .then((fonts) => {
        const list: LocalFontDescriptor[] = [];
        for (const font of fonts ?? []) {
          if (!font || typeof font.blob !== "function") continue;
          const descriptor: LocalFontDescriptor = {
            family: font.family || "",
            fullName: font.fullName || "",
            postscriptName: font.postscriptName || "",
            style: font.style,
          };
          descriptorSources.set(descriptor, font);
          list.push(descriptor);
        }
        return list;
      })
      .catch(() => null);
  }
  return descriptorsPromise;
}

export function matchLocalFontDescriptor(
  candidates: Array<string | null | undefined>,
  descriptors: LocalFontDescriptor[],
): LocalFontDescriptor | undefined {
  for (const candidate of candidates) {
    if (!candidate || !candidate.trim()) continue;
    const matched = matchFontItem(candidate, descriptors, (d) => [
      d.family,
      d.fullName,
      d.postscriptName,
    ]);
    if (matched) return matched;
  }
  return undefined;
}

function sniffFontExt(bytes: Uint8Array): LocalFontExt | null {
  if (bytes.length < 4) return null;
  const tag = String.fromCharCode(bytes[0], bytes[1], bytes[2], bytes[3]);
  if (tag === "OTTO") return "otf";
  if (tag === "ttcf") return "ttc";
  if (
    (bytes[0] === 0x00 && bytes[1] === 0x01 && bytes[2] === 0x00 && bytes[3] === 0x00) ||
    tag === "true"
  ) {
    return "ttf";
  }
  return null;
}

export async function readLocalFontBytes(
  desc: LocalFontDescriptor,
): Promise<{ bytes: Uint8Array; ext: LocalFontExt } | null> {
  const source = descriptorSources.get(desc);
  if (!source) return null;
  try {
    const blob = await source.blob();
    if (!blob || blob.size <= 0 || blob.size > MAX_LOCAL_FONT_BYTES) return null;
    const bytes = new Uint8Array(await blob.arrayBuffer());
    if (bytes.byteLength <= 0 || bytes.byteLength > MAX_LOCAL_FONT_BYTES) return null;
    const ext = sniffFontExt(bytes);
    if (!ext) return null;
    return { bytes, ext };
  } catch {
    return null;
  }
}

function sanitizeName(desc: LocalFontDescriptor): string {
  const raw = (desc.postscriptName || desc.fullName || desc.family || "font")
    .replace(/\.(ttf|otf|ttc)$/i, "")
    .trim();
  const safe = raw.replace(/[^A-Za-z0-9._-]/g, "_").slice(0, 64);
  return safe || "font";
}

export function registerLocalFont(
  desc: LocalFontDescriptor,
  bytes: Uint8Array,
  ext: LocalFontExt,
): string {
  const uri = `local-font://${encodeURIComponent(sanitizeName(desc))}.${ext}`;
  const labelName = desc.family || desc.fullName || desc.postscriptName || sanitizeName(desc);
  entries.set(uri, {
    ...desc,
    uri,
    label: `本机字体 · ${labelName}`,
    bytes,
    ext,
  });
  return uri;
}

export function getLocalFontEntry(uri: string): LocalFontEntry | undefined {
  return entries.get(uri);
}
