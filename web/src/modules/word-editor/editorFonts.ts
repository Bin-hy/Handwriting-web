import { computed, onScopeDispose, ref, type ComputedRef, type Ref } from "vue";
import type { FontSource } from "@docx-editor.dev/core";
import {
  createFontSource,
  defineFontResolver,
  type MarkedFontResolver,
} from "@docx-editor.dev/core/editor";
import { packagedFonts } from "@docx-editor.dev/fonts";
import { cjkFonts } from "@docx-editor.dev/fonts-cjk/browser";
import { useFonts } from "@docx-editor.dev/vue";
import type { FontAsset } from "../../generated";
import {
  listAssetFonts,
  loadAssetFontBytes,
  listSessionFonts,
  normalizeFontFamily,
  subscribeSessionFonts,
  type SessionFont,
} from "../fonts";

export interface EditorFontOption {
  family: string;
  label: string;
  group: "asset" | "session";
  load: () => Promise<Uint8Array>;
  generation: number;
}

export interface FontSettlement {
  /** 当前代加载失败（已回退显示）的手写字体族名，去重 */
  failedFamilies: string[];
}

export interface EditorFontsState {
  options: ComputedRef<EditorFontOption[]>;
  fonts: ComputedRef<MarkedFontResolver>;
  assetError: Ref<string | null>;
  notifyFailure: (family: string) => void;
  refresh: () => void;
  waitForSettled: () => Promise<FontSettlement>;
}

interface AssetFontRecord {
  font: FontAsset;
  family: string;
  label: string;
}

export function useEditorHandwritingFonts(
  onFailure?: (family: string) => void,
): EditorFontsState {
  const generation = ref(0);
  const assetRecords = ref<AssetFontRecord[]>([]);
  const sessionFonts = ref<readonly SessionFont[]>(listSessionFonts());
  const assetError = ref<string | null>(null);
  const reportedFailures = new Set<string>();
  const failedByGeneration = new Map<number, Set<string>>();
  const pendingLoads = new Set<Promise<unknown>>();
  let disposed = false;

  const baseOrigins = [packagedFonts(), cjkFonts()] as const;

  function refresh(): void {
    generation.value += 1;
  }

  function failedSetFor(gen: number): Set<string> {
    let set = failedByGeneration.get(gen);
    if (!set) {
      set = new Set<string>();
      failedByGeneration.set(gen, set);
    }
    return set;
  }

  function reportFailure(gen: number, family: string): void {
    failedSetFor(gen).add(family);
    const key = `${gen}:${family.toLowerCase()}`;
    if (reportedFailures.has(key)) return;
    reportedFailures.add(key);
    onFailure?.(family);
  }

  async function waitForSettled(): Promise<FontSettlement> {
    const doc = typeof document !== "undefined" ? document : null;
    for (;;) {
      const pending = [...pendingLoads];
      if (pending.length > 0) {
        await Promise.allSettled(pending);
        continue;
      }
      if (doc?.fonts) {
        await doc.fonts.ready;
        if (pendingLoads.size > 0) continue;
      }
      break;
    }
    const failed = failedByGeneration.get(generation.value);
    return { failedFamilies: failed ? [...failed] : [] };
  }

  function notifyFailure(family: string): void {
    reportFailure(generation.value, family);
  }

  const unsubscribe = subscribeSessionFonts(() => {
    sessionFonts.value = [...listSessionFonts()];
    refresh();
  });
  onScopeDispose(() => {
    disposed = true;
    unsubscribe();
  });

  void (async () => {
    try {
      const manifestFonts = await listAssetFonts();
      if (disposed) return;
      const records: AssetFontRecord[] = [];
      for (const font of manifestFonts) {
        const family = normalizeFontFamily(font.family?.trim() || font.id);
        records.push({ font, family, label: font.name || family });
      }
      assetRecords.value = records;
      assetError.value = null;
      refresh();
    } catch (err) {
      if (disposed) return;
      assetError.value = err instanceof Error ? err.message : String(err);
    }
  })();

  const options = computed<EditorFontOption[]>(() => {
    const gen = generation.value;
    const seen = new Set<string>();
    const out: EditorFontOption[] = [];
    for (const record of assetRecords.value) {
      const key = record.family.toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);
      const { font, family, label } = record;
      out.push({
        family,
        label,
        group: "asset",
        generation: gen,
        load: () => loadAssetFontBytes(font),
      });
    }
    for (const font of sessionFonts.value) {
      const key = font.family.toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);
      out.push({
        family: font.family,
        label: font.label,
        group: "session",
        generation: gen,
        load: async () => font.bytes,
      });
    }
    return out;
  });

  const fonts = computed<MarkedFontResolver>(() => {
    const gen = generation.value;
    const currentOptions = options.value;
    const byFamily = new Map<string, EditorFontOption>();
    for (const option of currentOptions) {
      const key = option.family.toLowerCase();
      if (!byFamily.has(key)) byFamily.set(key, option);
    }
    const supportedFamilies = currentOptions.map((option) => option.family);
    const sourceCache = new Map<string, Promise<FontSource | null>>();

    function loadSource(option: EditorFontOption): Promise<FontSource | null> {
      const key = option.family.toLowerCase();
      const cached = sourceCache.get(key);
      if (cached) return cached;
      const task = (async (): Promise<FontSource | null> => {
        try {
          const bytes = await option.load();
          const created = createFontSource(
            bytes,
            { family: option.family, weight: 400, style: "normal" },
            { id: `handwriting-${option.family}` },
          );
          if ("failure" in created) {
            reportFailure(gen, option.family);
            return null;
          }
          failedByGeneration.get(gen)?.delete(option.family);
          return created.source;
        } catch {
          reportFailure(gen, option.family);
          return null;
        }
      })();
      sourceCache.set(key, task);
      pendingLoads.add(task);
      void task.finally(() => {
        pendingLoads.delete(task);
      });
      return task;
    }

    const resolver = defineFontResolver(async (request) => {
      const matched: EditorFontOption[] = [];
      const matchedKeys = new Set<string>();
      for (const requested of request.families) {
        const key = requested.toLowerCase();
        if (matchedKeys.has(key)) continue;
        const option = byFamily.get(key);
        if (!option) continue;
        matchedKeys.add(key);
        matched.push(option);
      }
      if (matched.length === 0) {
        return { supportedFamilies };
      }
      const loaded = await Promise.all(matched.map((option) => loadSource(option)));
      const sources = loaded.filter((source): source is FontSource => source !== null);
      return { supportedFamilies, sources };
    });

    return useFonts(resolver, baseOrigins[0], baseOrigins[1]);
  });

  return { options, fonts, assetError, notifyFailure, refresh, waitForSettled };
}
