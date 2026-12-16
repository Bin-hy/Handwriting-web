import type { UiParagraph, UiTextRun } from "../../types";
import {
  isLocalFontAccessSupported,
  loadLocalFontDescriptors,
  matchLocalFontDescriptor,
  readLocalFontBytes,
  registerLocalFont,
  type LocalFontDescriptor,
} from "../../../fonts";

export const BUILTIN_PRINT_FONT_URI = "asset://font/noto-serif-sc";

export interface MixedPrintFontBinding {
  rows: UiParagraph[];
  roleDefaultUri: string;
  hasPrintedRuns: boolean;
  usedLocalFont: boolean;
}

const resolvedByDescriptor = new WeakMap<LocalFontDescriptor, string>();

function isPrintedRun(run: UiTextRun): boolean {
  const style = run.style;
  return style?.printed === true || style?.roleId === 1;
}

function bindPrintedRuns(rows: UiParagraph[], resolveUri: (run: UiTextRun) => string): UiParagraph[] {
  return rows.map((row) => ({
    ...row,
    runs: (row.runs ?? []).map((run) => {
      if (!isPrintedRun(run)) return run;
      return {
        ...run,
        style: { ...(run.style ?? {}), fontPath: resolveUri(run) },
      };
    }),
  }));
}

export async function bindMixedPrintFonts(
  rows: UiParagraph[],
  docFontFamily: string | null,
): Promise<MixedPrintFontBinding> {
  const fallback = (): MixedPrintFontBinding => ({
    rows: bindPrintedRuns(rows, () => BUILTIN_PRINT_FONT_URI),
    roleDefaultUri: BUILTIN_PRINT_FONT_URI,
    hasPrintedRuns: true,
    usedLocalFont: false,
  });

  const hasPrintedRuns = rows.some((row) => (row.runs ?? []).some(isPrintedRun));
  if (!hasPrintedRuns) {
    return {
      rows,
      roleDefaultUri: BUILTIN_PRINT_FONT_URI,
      hasPrintedRuns: false,
      usedLocalFont: false,
    };
  }

  try {
    const descriptors = isLocalFontAccessSupported() ? await loadLocalFontDescriptors() : null;

    const resolveFamily = async (candidates: Array<string | null | undefined>): Promise<string | null> => {
      if (!descriptors || descriptors.length === 0) return null;
      try {
        const matched = matchLocalFontDescriptor(candidates, descriptors);
        if (!matched) return null;
        const cached = resolvedByDescriptor.get(matched);
        if (cached) return cached;
        const read = await readLocalFontBytes(matched);
        if (!read) return null;
        const uri = registerLocalFont(matched, read.bytes, read.ext);
        resolvedByDescriptor.set(matched, uri);
        return uri;
      } catch {
        return null;
      }
    };

    const docLocalUri = docFontFamily ? await resolveFamily([docFontFamily]) : null;
    const roleDefaultUri = docLocalUri ?? BUILTIN_PRINT_FONT_URI;

    const runUris = new Map<string, string>();
    const uriByFamilyKey = new Map<string, string>();
    for (const row of rows) {
      for (const run of row.runs ?? []) {
        if (!isPrintedRun(run)) continue;
        const family = run.style?.fontFamily?.trim() || "";
        const key = `${family}\u0000${docFontFamily ?? ""}`;
        let uri = uriByFamilyKey.get(key);
        if (!uri) {
          const local = await resolveFamily([family, docFontFamily]);
          uri = local ?? roleDefaultUri;
          uriByFamilyKey.set(key, uri);
        }
        runUris.set(family, uri);
      }
    }

    const boundRows = bindPrintedRuns(rows, (run) => {
      const family = run.style?.fontFamily?.trim() || "";
      return runUris.get(family) ?? roleDefaultUri;
    });
    const usedLocalFont = [...runUris.values(), roleDefaultUri].some((uri) =>
      uri.startsWith("local-font://"),
    );

    return {
      rows: boundRows,
      roleDefaultUri,
      hasPrintedRuns: true,
      usedLocalFont,
    };
  } catch {
    return fallback();
  }
}
