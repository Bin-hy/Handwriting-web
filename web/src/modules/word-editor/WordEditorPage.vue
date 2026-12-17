<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { onBeforeRouteLeave, useRouter } from "vue-router";
import { usePreferredDark } from "@vueuse/core";
import {
  createDiscreteApi,
  darkTheme,
  NButton,
  NConfigProvider,
  NDialogProvider,
  NMessageProvider,
} from "naive-ui";
import type { GlobalThemeOverrides } from "naive-ui";
import type { Editor } from "@docx-editor.dev/core/contracts/editor";
import { zhCN } from "@docx-editor.dev/i18n";
import { DocxEditor } from "@docx-editor.dev/vue";
import "@docx-editor.dev/vue/styles.css";
import { addSessionFontFromFile, SessionFontError } from "../fonts";
import DocumentList from "./DocumentList.vue";
import HandwritingToolbar from "./HandwritingToolbar.vue";
import { useEditorHandwritingFonts } from "./editorFonts";
import {
  useHandwritingFormatting,
  type HandwritingCommandResult,
} from "./useHandwritingFormatting";
import { useWordDocumentSession } from "./useWordDocumentSession";
import { usePdfExport } from "./pdfExport";
import type { WordEditorColorMode } from "./types";

const router = useRouter();
const prefersDark = usePreferredDark();
const colorMode = computed<WordEditorColorMode>(() => (prefersDark.value ? "dark" : "light"));

const lightThemeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: "#2e7d74",
    primaryColorHover: "#3d948a",
    primaryColorPressed: "#25645d",
    primaryColorSuppl: "#2e7d74",
    borderRadius: "6px",
    fontSize: "13px",
  },
};

const darkThemeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: "#5ea84d",
    primaryColorHover: "#72c761",
    primaryColorPressed: "#438536",
    primaryColorSuppl: "#5ea84d",
    bodyColor: "#141816",
    cardColor: "#232b26",
    modalColor: "#232b26",
    popoverColor: "#232b26",
    inputColor: "#232b26",
    borderColor: "#38453d",
    textColorBase: "#e8f0eb",
    textColor1: "#e8f0eb",
    textColor2: "#dce5df",
    textColor3: "#8e9e95",
    borderRadius: "6px",
    fontSize: "13px",
  },
  Input: {
    color: "#232b26",
    colorFocus: "#232b26",
    border: "1px solid #38453d",
    borderFocus: "1px solid #5ea84d",
    textColor: "#e8f0eb",
    placeholderColor: "#6c7d74",
  },
};

const activeTheme = computed(() => (prefersDark.value ? darkTheme : null));
const activeOverrides = computed(() => (prefersDark.value ? darkThemeOverrides : lightThemeOverrides));
const configProviderProps = computed(() => ({
  theme: activeTheme.value,
  themeOverrides: activeOverrides.value,
}));
const { dialog, message, unmount: unmountDiscreteApi } = createDiscreteApi(
  ["dialog", "message"],
  { configProviderProps },
);

const session = useWordDocumentSession();
const {
  documents,
  activeId,
  activeDocument,
  editorReady,
  loadingDocument,
  importing,
  saveStatus,
  storageError,
} = session;

const initializing = ref(true);
const listOpen = ref(false);
const docName = computed(() => activeDocument.value?.name ?? "未命名文档.docx");

const editorInstance = ref<Editor | null>(null);
const stageEl = ref<HTMLElement | null>(null);
const uploading = ref(false);
const pageFileInput = ref<HTMLInputElement | null>(null);

const fontState = useEditorHandwritingFonts((family) => {
  message.warning(`字体「${family}」加载失败，已回退显示`);
});
const { fonts, options: fontOptions } = fontState;
const { state: selectionState, refresh: refreshSelection, applyFont, applyFontSize, toggleBold } =
  useHandwritingFormatting(editorInstance);

function askDialog(options: {
  type: "info" | "warning";
  title: string;
  content: string;
  positiveText: string;
  negativeText: string;
}): Promise<boolean> {
  return new Promise((resolve) => {
    let settled = false;
    const finish = (value: boolean): void => {
      if (settled) return;
      settled = true;
      resolve(value);
    };
    const handlers = {
      title: options.title,
      content: options.content,
      positiveText: options.positiveText,
      negativeText: options.negativeText,
      onPositiveClick: () => {
        finish(true);
      },
      onNegativeClick: () => {
        finish(false);
      },
      onClose: () => {
        finish(false);
      },
      onCancel: () => {
        finish(false);
      },
    };
    if (options.type === "warning") dialog.warning(handlers);
    else dialog.info(handlers);
  });
}

const {
  exporting,
  exportActive,
  dispose: disposePdfExport,
} = usePdfExport({
  stageEl: () => stageEl.value,
  documentName: () => activeDocument.value?.name ?? "未命名文档.docx",
  fontState,
  confirmFontFallback: (families) =>
    askDialog({
      type: "warning",
      title: "部分手写字体未加载",
      content: `字体「${families.join("、")}」加载失败，导出的 PDF 中对应文字将按回退字体显示。是否继续导出？`,
      positiveText: "继续导出",
      negativeText: "取消",
    }),
  confirmPrintHint: (fileName) =>
    askDialog({
      type: "info",
      title: "导出 PDF",
      content:
        `接下来将打开浏览器打印窗口：请在「目标打印机」中选择「另存为 PDF」（不要直接点击「打印」，否则不会生成文件），默认文件名为「${fileName}」。` +
        `建议展开「更多设置」取消勾选「页眉和页脚」，避免 PDF 中带上网址与日期。`,
      positiveText: "打开打印窗口",
      negativeText: "取消",
    }),
  reportError: (msg) => message.error(msg),
});

const busy = computed(
  () => initializing.value || loadingDocument.value || importing.value || exporting.value,
);

watch(fontState.assetError, (error) => {
  if (error) message.warning(`素材库字体清单加载失败，仅显示本机字体：${error}`);
});

function formatClock(ts: number): string {
  const date = new Date(ts);
  const pad = (value: number) => String(value).padStart(2, "0");
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

const saveStatusText = computed(() => {
  if (!activeDocument.value && saveStatus.value.state === "idle") return "";
  const status = saveStatus.value;
  switch (status.state) {
    case "idle":
      return "已保存";
    case "dirty":
      return "未保存";
    case "saving":
      return "保存中…";
    case "saved":
      return `已保存 ${formatClock(status.at)}`;
    case "error":
      return "保存失败";
  }
});

const saveStatusTitle = computed(() =>
  saveStatus.value.state === "error" ? saveStatus.value.message : "",
);

function goBack(): void {
  if (exporting.value) return;
  void router.push("/");
}

function onReady(editor: Editor): void {
  editorInstance.value = editor;
  session.attachEditor(editor);
  refreshSelection();
}

function handleChange(change: { source?: string } | undefined): void {
  session.onEditorChange(change);
}

function handleEditorSave(): void {
  void session.flushSave();
}

function showFormatResult(result: HandwritingCommandResult): void {
  if (!result.ok) message.warning(result.error || "格式修改失败");
}

function onApplyFont(family: string): void {
  showFormatResult(applyFont(family));
}

function onApplyFontSize(pt: number): void {
  showFormatResult(applyFontSize(pt));
}

function onToggleBold(): void {
  showFormatResult(toggleBold());
}

function onInvalidSize(msg: string): void {
  message.warning(msg);
}

async function onUpload(file: File): Promise<void> {
  if (uploading.value) return;
  uploading.value = true;
  try {
    const reservedFamilies = fontState.options.value
      .filter((option) => option.group === "asset")
      .map((option) => option.family);
    const added = await addSessionFontFromFile(file, { reservedFamilies });
    fontState.refresh();
    message.success(`已添加本机字体「${added.displayName}」，可在「手写字体」下拉中选择应用`);
  } catch (err) {
    message.error(
      err instanceof SessionFontError
        ? err.message
        : `添加本地字体失败：${err instanceof Error ? err.message : String(err)}`,
    );
  } finally {
    uploading.value = false;
  }
}

function pickImport(): void {
  if (busy.value) return;
  pageFileInput.value?.click();
}

function onPageFileChange(event: Event): void {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  closeList();
  void session.importDocxFile(file);
}

function closeList(): void {
  listOpen.value = false;
}

function handleCreate(): void {
  listOpen.value = false;
  void session.newBlankDocument();
}

function handleImport(file: File): void {
  listOpen.value = false;
  void session.importDocxFile(file);
}

function handleSelect(id: string): void {
  listOpen.value = false;
  void session.openDocument(id);
}

async function handleRename(id: string, name: string): Promise<void> {
  const ok = await session.renameDocument(id, name);
  if (!ok && !storageError.value) {
    message.warning("重命名失败：名称不能为空，且不能与现有文档重名");
  }
}

function handleDelete(id: string): void {
  const doc = documents.value.find((item) => item.id === id);
  if (!doc) return;
  dialog.warning({
    title: "删除文档",
    content: `确定删除「${doc.name}」吗？删除后无法恢复。`,
    positiveText: "删除",
    negativeText: "取消",
    onPositiveClick: () => {
      void session.deleteDocument(doc.id);
    },
  });
}

function dismissError(): void {
  storageError.value = null;
}

function onWindowKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape" && listOpen.value) closeList();
}

function onVisibilityChange(): void {
  if (document.hidden) void session.flushSave();
}

function onPageHide(): void {
  void session.flushSave();
}

function onBeforeUnload(event: BeforeUnloadEvent): void {
  const state = saveStatus.value.state;
  if (state === "dirty" || state === "saving" || state === "error") {
    event.preventDefault();
    event.returnValue = "";
  }
}

onBeforeRouteLeave(async () => {
  await session.flushSave();
  return true;
});

onMounted(async () => {
  document.addEventListener("visibilitychange", onVisibilityChange);
  window.addEventListener("pagehide", onPageHide);
  window.addEventListener("beforeunload", onBeforeUnload);
  window.addEventListener("keydown", onWindowKeydown);
  try {
    await session.init();
  } finally {
    initializing.value = false;
  }
});

onBeforeUnmount(() => {
  document.removeEventListener("visibilitychange", onVisibilityChange);
  window.removeEventListener("pagehide", onPageHide);
  window.removeEventListener("beforeunload", onBeforeUnload);
  window.removeEventListener("keydown", onWindowKeydown);
  disposePdfExport();
  session.dispose();
  unmountDiscreteApi();
});
</script>

<template>
  <NConfigProvider :theme="activeTheme" :theme-overrides="activeOverrides" abstract>
    <NDialogProvider>
      <NMessageProvider>
        <div class="word-editor-page" :class="prefersDark ? 'is-dark' : 'is-light'">
          <header class="we-header">
            <div class="we-header-left">
              <NButton
                size="small"
                quaternary
                aria-label="返回手写"
                :disabled="exporting"
                @click="goBack"
              >
                <span class="we-back-arrow">←</span><span class="we-back-label"> 返回手写</span>
              </NButton>
              <strong class="we-title" :title="docName">{{ docName }}</strong>
            </div>
            <HandwritingToolbar
              class="we-toolbar"
              :options="fontOptions"
              :state="selectionState"
              :disabled="busy || !editorReady"
              :uploading="uploading"
              @apply-font="onApplyFont"
              @apply-font-size="onApplyFontSize"
              @toggle-bold="onToggleBold"
              @upload="onUpload"
              @invalid-size="onInvalidSize"
            />
            <div class="we-header-right">
              <NButton
                class="we-docs-toggle"
                size="small"
                secondary
                :aria-expanded="listOpen"
                aria-label="打开本地文档库"
                @click="listOpen = !listOpen"
              >
                文档
              </NButton>
              <span
                v-if="saveStatusText"
                class="we-save-status"
                :class="`is-${saveStatus.state}`"
                :title="saveStatusTitle"
              >
                {{ saveStatusText }}
              </span>
              <NButton
                size="small"
                secondary
                :disabled="busy || !activeDocument || !editorReady || exporting"
                :loading="exporting"
                @click="exportActive"
              >
                {{ exporting ? "正在准备…" : "导出 PDF" }}
              </NButton>
            </div>
          </header>

          <div v-if="storageError" class="we-error-banner" role="alert">
            <span class="we-error-text">{{ storageError }}</span>
            <button type="button" class="we-error-close" @click="dismissError">关闭</button>
          </div>

          <div class="we-body">
            <div
              v-if="listOpen"
              class="we-list-backdrop"
              aria-hidden="true"
              @click="closeList"
            ></div>
            <DocumentList
              :documents="documents"
              :active-id="activeId"
              :open="listOpen"
              :disabled="busy"
              :importing="importing"
              @select="handleSelect"
              @create="handleCreate"
              @import="handleImport"
              @rename="handleRename"
              @delete="handleDelete"
            />

            <main ref="stageEl" class="we-main">
              <div v-show="activeDocument" class="we-stage">
                <DocxEditor
                  document="blank"
                  :fonts="fonts"
                  mode="edit"
                  :i18n="zhCN"
                  locale="zh-CN"
                  measurement-unit="cm"
                  :color-mode="colorMode"
                  :title="docName"
                  @ready="onReady"
                  @change="handleChange"
                  @save="handleEditorSave"
                  @open="pickImport"
                />
              </div>

              <div v-if="initializing" class="we-overlay">
                <p class="we-overlay-text">正在打开本地文档库…</p>
              </div>
              <div v-else-if="documents.length === 0" class="we-overlay we-empty">
                <h3 class="we-empty-title">还没有本地文档</h3>
                <p class="we-empty-desc">新建一份空白文档，或导入本地 .docx 开始编辑。</p>
                <div class="we-empty-actions">
                  <NButton type="primary" @click="handleCreate">新建空白</NButton>
                  <NButton @click="pickImport">导入 .docx</NButton>
                </div>
              </div>
            </main>
          </div>

          <input
            ref="pageFileInput"
            class="we-hidden-input"
            type="file"
            accept=".docx,application/vnd.openxmlformats-officedocument.wordprocessingml.document"
            @change="onPageFileChange"
          />
        </div>
      </NMessageProvider>
    </NDialogProvider>
  </NConfigProvider>
</template>

<style scoped>
.word-editor-page {
  --we-bg: #f4f7f6;
  --we-panel-bg: #f7faf9;
  --we-card-bg: #ffffff;
  --we-border: #d8e2df;
  --we-text-main: #24312e;
  --we-text-sub: #6b7a76;
  --we-hover-bg: #f0f5ee;
  --we-select-bg: #e3efe6;
  --we-accent: #2e7d74;
  --we-danger: #e5484d;

  position: relative;
  height: 100%;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: var(--we-bg);
  color: var(--we-text-main);
}

.word-editor-page.is-dark {
  --we-bg: #141816;
  --we-panel-bg: #181c19;
  --we-card-bg: #232b26;
  --we-border: #38453d;
  --we-text-main: #e8f0eb;
  --we-text-sub: #8e9e95;
  --we-hover-bg: #2c3630;
  --we-select-bg: #35453b;
  --we-accent: #5ea84d;
  --we-danger: #ff6b6b;
}

.we-header {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  min-height: 48px;
  padding: 7px 14px;
  border-bottom: 1px solid var(--we-border);
  background: var(--we-card-bg);
}

.we-header-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.we-title {
  flex: 0 1 auto;
  min-width: 0;
  max-width: 260px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
}

.we-docs-toggle {
  display: none;
}

.we-toolbar {
  flex: 0 1 auto;
}

.we-header-right {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 10px;
  flex: 0 0 auto;
}

.we-save-status {
  font-size: 11.5px;
  color: var(--we-text-sub);
  white-space: nowrap;
}

.we-save-status.is-dirty {
  color: #b7791f;
}

.we-save-status.is-error {
  color: var(--we-danger);
}

.we-error-banner {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 14px;
  border-bottom: 1px solid rgba(229, 72, 77, 0.35);
  background: rgba(229, 72, 77, 0.1);
  color: var(--we-text-main);
  font-size: 12px;
}

.we-error-text {
  flex: 1;
  min-width: 0;
  word-break: break-word;
}

.we-error-close {
  flex: 0 0 auto;
  padding: 2px 8px;
  border: 1px solid currentColor;
  border-radius: 4px;
  background: transparent;
  color: inherit;
  font-size: 11px;
  cursor: pointer;
}

.we-body {
  position: relative;
  flex: 1;
  min-height: 0;
  display: flex;
}

.we-list-backdrop {
  display: none;
}

.we-main {
  flex: 1;
  min-width: 0;
  min-height: 0;
  position: relative;
  isolation: isolate;
  display: flex;
  background: var(--we-bg);
}

.we-stage {
  flex: 1;
  min-width: 0;
  min-height: 0;
  position: relative;
  overflow: hidden;
}

.we-stage :deep(> *) {
  height: 100%;
}

.we-overlay {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 24px;
  background: var(--we-bg);
  text-align: center;
}

.we-overlay-text {
  margin: 0;
  font-size: 13px;
  color: var(--we-text-sub);
}

.we-empty-title {
  margin: 0;
  font-size: 17px;
  color: var(--we-text-main);
}

.we-empty-desc {
  margin: 0;
  font-size: 12.5px;
  color: var(--we-text-sub);
}

.we-empty-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
  margin-top: 6px;
}

.we-hidden-input {
  display: none;
}

@media (max-width: 1080px) {
  .we-title {
    max-width: 160px;
  }
}

@media (max-width: 860px) {
  .we-docs-toggle {
    display: inline-flex;
  }

  .we-list-backdrop {
    display: block;
    position: absolute;
    inset: 0;
    z-index: 4;
    background: rgba(15, 23, 20, 0.32);
  }
}

@media (max-width: 720px) {
  .we-header {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    grid-template-areas:
      "left right"
      "toolbar toolbar";
    gap: 6px 8px;
    padding: 6px 10px;
  }

  .we-header-left {
    grid-area: left;
    min-width: 0;
  }

  .we-toolbar {
    grid-area: toolbar;
    width: 100%;
  }

  .we-header-right {
    grid-area: right;
    margin-left: 0;
    gap: 6px;
  }

  .we-title {
    max-width: 160px;
  }
}

@media (max-width: 480px) {
  .we-header {
    gap: 6px;
    padding: 6px 8px;
  }

  .we-back-label {
    display: none;
  }

  .we-header-right {
    gap: 5px;
  }

  .we-save-status {
    font-size: 11px;
  }
}
</style>
