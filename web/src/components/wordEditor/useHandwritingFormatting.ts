import { onScopeDispose, ref, watch, type Ref } from "vue";
import type {
  Editor,
  EditorCommand,
  RunFormatting,
} from "@docx-editor.dev/core/contracts/editor";

export interface HandwritingSelectionState {
  hasSelection: boolean;
  fontFamily: string | null;
  fontMixed: boolean;
  fontSizePt: number | null;
  sizeMixed: boolean;
  bold: boolean | null;
  boldMixed: boolean;
}

export interface HandwritingCommandResult {
  ok: boolean;
  changed: boolean;
  error?: string;
}

function emptyState(): HandwritingSelectionState {
  return {
    hasSelection: false,
    fontFamily: null,
    fontMixed: false,
    fontSizePt: null,
    sizeMixed: false,
    bold: null,
    boldMixed: false,
  };
}

function readSelectionState(editor: Editor): HandwritingSelectionState {
  const snapshot = editor.snapshot();
  if (snapshot.selectionCollapsed) return emptyState();
  const formatting = editor.getSelectionFormatting();
  if (!formatting) {
    return {
      hasSelection: true,
      fontFamily: null,
      fontMixed: true,
      fontSizePt: null,
      sizeMixed: true,
      bold: null,
      boldMixed: true,
    };
  }
  const family =
    typeof formatting.fontFamily === "string" && formatting.fontFamily.trim()
      ? formatting.fontFamily.trim()
      : null;
  const halfPoints = formatting.fontSizeHalfPoints;
  const size =
    typeof halfPoints === "number" && Number.isFinite(halfPoints) && halfPoints > 0
      ? halfPoints / 2
      : null;
  const boldRaw = typeof formatting.bold === "boolean" ? formatting.bold : null;
  // 引擎的 bold 对“部分加粗”会返回 false，需借助补丁提供的 boldMixed 区分混合态。
  const boldMixed =
    (formatting as { boldMixed?: boolean }).boldMixed === true || boldRaw === null;
  return {
    hasSelection: true,
    fontFamily: family,
    fontMixed: family === null,
    fontSizePt: size,
    sizeMixed: size === null,
    bold: boldMixed ? null : boldRaw,
    boldMixed,
  };
}

export function useHandwritingFormatting(editor: Ref<Editor | null>) {
  const state = ref<HandwritingSelectionState>(emptyState());
  let unsubscribeSelection: (() => void) | null = null;
  let unsubscribeChange: (() => void) | null = null;

  function detach(): void {
    if (unsubscribeSelection) {
      unsubscribeSelection();
      unsubscribeSelection = null;
    }
    if (unsubscribeChange) {
      unsubscribeChange();
      unsubscribeChange = null;
    }
  }

  function refresh(): void {
    const current = editor.value;
    if (!current) {
      state.value = emptyState();
      return;
    }
    try {
      state.value = readSelectionState(current);
    } catch {
      state.value = emptyState();
    }
  }

  function attach(current: Editor | null): void {
    detach();
    if (!current) {
      state.value = emptyState();
      return;
    }
    try {
      unsubscribeSelection = current.on("selectionChange", () => refresh());
    } catch {
      unsubscribeSelection = null;
    }
    try {
      // 撤销/重做及自带工具栏改格式后可能不触发 selectionChange，需要随文档变更同步状态。
      unsubscribeChange = current.on("change", () => refresh());
    } catch {
      unsubscribeChange = null;
    }
    refresh();
  }

  watch(editor, (current) => attach(current), { immediate: true, flush: "sync" });
  onScopeDispose(() => detach());

  function runApply(marks: RunFormatting): HandwritingCommandResult {
    const current = editor.value;
    if (!current) {
      return { ok: false, changed: false, error: "编辑器尚未就绪" };
    }
    if (!state.value.hasSelection) {
      return { ok: false, changed: false, error: "请先在文档中选中文字" };
    }
    const command = { type: "applyFormatting", marks } as unknown as EditorCommand;
    let result;
    try {
      result = current.exec(command);
    } catch (err) {
      refresh();
      return {
        ok: false,
        changed: false,
        error: err instanceof Error ? err.message : String(err),
      };
    }
    refresh();
    if (!result.ok) {
      return {
        ok: false,
        changed: false,
        error: result.reason || "格式修改被编辑器拒绝",
      };
    }
    try {
      current.focus();
    } catch {
      // 焦点恢复失败不影响已提交的格式。
    }
    return { ok: true, changed: result.changed };
  }

  function applyFont(family: string): HandwritingCommandResult {
    const trimmed = family.trim();
    if (!trimmed) {
      return { ok: false, changed: false, error: "字体名称无效" };
    }
    return runApply({ fontFamily: trimmed });
  }

  function applyFontSize(pt: number): HandwritingCommandResult {
    if (!Number.isFinite(pt) || pt < 1 || pt > 1638) {
      return { ok: false, changed: false, error: "字号需在 1–1638 pt 之间" };
    }
    const rounded = Math.round(pt * 2) / 2;
    if (rounded < 1 || rounded > 1638) {
      return { ok: false, changed: false, error: "字号需在 1–1638 pt 之间" };
    }
    return runApply({ fontSizePt: rounded });
  }

  function toggleBold(): HandwritingCommandResult {
    const shouldEnable = state.value.bold !== true;
    return runApply({ bold: shouldEnable });
  }

  return { state, refresh, applyFont, applyFontSize, toggleBold };
}
