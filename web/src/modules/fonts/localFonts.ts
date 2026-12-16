import { matchFontItem } from "./fontMatch";

const MAX_LOCAL_FONT_BYTES = 30 * 1024 * 1024;

export const SESSION_FONT_MAX_BYTES = MAX_LOCAL_FONT_BYTES;

export type LocalFontExt = "ttf" | "otf" | "ttc";

export interface SessionFont {
  uri: string;
  family: string;
  displayName: string;
  label: string;
  bytes: Uint8Array;
  ext: LocalFontExt;
  size: number;
}

export type SessionFontErrorCode = "empty" | "tooLarge" | "unsupported" | "readFailed";

export class SessionFontError extends Error {
  readonly code: SessionFontErrorCode;

  constructor(code: SessionFontErrorCode, message: string) {
    super(message);
    this.name = "SessionFontError";
    this.code = code;
  }
}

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
const sessionFonts = new Map<string, SessionFont>();
const sessionFontListeners = new Set<() => void>();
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

const FAMILY_CHAR_RE = /[^A-Za-z0-9 .+_,;\-]/g;

export function normalizeFontFamily(raw: string): string {
  const cleaned = raw
    .replace(/\.(ttf|ttc|otf)$/i, "")
    .replace(FAMILY_CHAR_RE, "")
    .replace(/\s+/g, " ")
    .trim()
    .slice(0, 64)
    .trim();
  return cleaned || "LocalFont";
}

function uniqueFamily(base: string, taken: Set<string>): string {
  if (!taken.has(base.toLowerCase())) return base;
  for (let index = 2; ; index += 1) {
    const suffix = `-${index}`;
    const head = base.slice(0, Math.max(1, 64 - suffix.length)).trimEnd();
    const candidate = `${head}${suffix}`;
    if (!taken.has(candidate.toLowerCase())) return candidate;
  }
}

function notifySessionFonts(): void {
  for (const listener of [...sessionFontListeners]) {
    try {
      listener();
    } catch {
      // 单个订阅者异常不影响上传结果。
    }
  }
}

function extractExt(name: string): LocalFontExt | null {
  const match = /\.(ttf|ttc|otf)$/i.exec(name.trim());
  return match ? (match[1].toLowerCase() as LocalFontExt) : null;
}

export async function addSessionFontFromFile(
  file: File,
  options: { reservedFamilies?: Iterable<string> } = {},
): Promise<SessionFont> {
  const nameExt = extractExt(file.name);
  if (!nameExt) {
    throw new SessionFontError("unsupported", "仅支持 .ttf / .ttc / .otf 字体文件");
  }
  if (file.size <= 0) {
    throw new SessionFontError("empty", "字体文件为空");
  }
  if (file.size > MAX_LOCAL_FONT_BYTES) {
    throw new SessionFontError("tooLarge", "字体文件超过 30MB 上限");
  }

  let bytes: Uint8Array;
  try {
    bytes = new Uint8Array(await file.arrayBuffer());
  } catch {
    throw new SessionFontError("readFailed", "读取字体文件失败");
  }
  if (bytes.byteLength <= 0) {
    throw new SessionFontError("empty", "字体文件为空");
  }
  if (bytes.byteLength > MAX_LOCAL_FONT_BYTES) {
    throw new SessionFontError("tooLarge", "字体文件超过 30MB 上限");
  }
  const sniffed = sniffFontExt(bytes);
  if (!sniffed || sniffed !== nameExt) {
    throw new SessionFontError("unsupported", "仅支持有效的 .ttf / .ttc / .otf 字体文件");
  }

  const displayName =
    file.name.replace(/\.(ttf|ttc|otf)$/i, "").trim() || "本地字体";
  const existing = [...sessionFonts.values()].find(
    (font) => font.displayName.toLowerCase() === displayName.toLowerCase(),
  );

  let family: string;
  let uri: string;
  if (existing) {
    family = existing.family;
    uri = existing.uri;
  } else {
    const taken = new Set<string>();
    for (const font of sessionFonts.values()) taken.add(font.family.toLowerCase());
    for (const reserved of options.reservedFamilies ?? []) {
      if (reserved.trim()) taken.add(normalizeFontFamily(reserved).toLowerCase());
    }
    family = uniqueFamily(normalizeFontFamily(displayName), taken);
    uri = `local-font://uploads/${encodeURIComponent(family)}.${sniffed}`;
  }

  const label = `本机字体 · ${displayName}`;
  const sessionFont: SessionFont = {
    uri,
    family,
    displayName,
    label,
    bytes,
    ext: sniffed,
    size: bytes.byteLength,
  };
  entries.set(uri, {
    family,
    fullName: displayName,
    postscriptName: family,
    uri,
    label,
    bytes,
    ext: sniffed,
  });
  sessionFonts.set(uri, sessionFont);
  notifySessionFonts();
  return sessionFont;
}

export function listSessionFonts(): readonly SessionFont[] {
  return [...sessionFonts.values()];
}

export function getSessionFont(uri: string): SessionFont | undefined {
  return sessionFonts.get(uri);
}

export function subscribeSessionFonts(listener: () => void): () => void {
  sessionFontListeners.add(listener);
  return () => {
    sessionFontListeners.delete(listener);
  };
}
