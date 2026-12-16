<script setup lang="ts">
//! Word 样式编辑器弹层（eigenpal/docx-editor，仅使用 Apache-2.0 包）。
//!
//! 只启用随包分发的字体（packagedFonts + cjkFonts），不引入 googleFonts / 商业 Pro 包，
//! 不产生第三方请求；编辑结果保存为 DOCX 后走现有 importDocxBytes → parseDocx 手写管线，
//! 或直接下载 .docx。

import { computed, ref, watch } from "vue";
import { NButton, useDialog, useMessage } from "naive-ui";
import { blankDocumentBytes } from "@docx-editor.dev/core/editor";
import type { Editor } from "@docx-editor.dev/core/contracts/editor";
import { zhCN } from "@docx-editor.dev/i18n";
import { DocxEditor, type DocxEditorRef } from "@docx-editor.dev/vue";
import "@docx-editor.dev/vue/styles.css";
import { importDocxBytes, store } from "../store";
import {
  addSessionFontFromFile,
  SessionFontError,
} from "../platform/web/localFonts";
import HandwritingToolbar from "./wordEditor/HandwritingToolbar.vue";
import { useEditorHandwritingFonts } from "./wordEditor/editorFonts";
import {
  useHandwritingFormatting,
  type HandwritingCommandResult,
} from "./wordEditor/useHandwritingFormatting";

const emit = defineEmits<{ (e: "close"): void }>();

const dialog = useDialog();
const message = useMessage();
const editorRef = ref<DocxEditorRef | null>(null);
const editorInstance = ref<Editor | null>(null);
const fileInput = ref<HTMLInputElement | null>(null);

const fontState = useEditorHandwritingFonts((family) => {
  message.warning(`字体「${family}」加载失败，已回退显示`);
});
const { fonts, options: fontOptions } = fontState;
const { state: selectionState, refresh: refreshSelection, applyFont, applyFontSize, toggleBold } =
  useHandwritingFormatting(editorInstance);

const docName = ref("未命名文档.docx");
const dirty = ref(false);
const busy = ref(false);
const ready = ref(false);
const uploading = ref(false);

watch(fontState.assetError, (error) => {
  if (error) message.warning(`素材库字体清单加载失败，仅显示本机字体：${error}`);
});

function onReady(editor: Editor): void {
  editorInstance.value = editor;
  ready.value = true;
  refreshSelection();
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

const colorMode = computed<"light" | "dark" | "system">(() => {
  if (store.themePreference === "dark") return "dark";
  if (store.themePreference === "light") return "light";
  return "system";
});

function onChange(change: { source?: string } | undefined): void {
  // 初始加载 / 字体刷新也会触发 change（带 source），只有用户编辑（无 source）才算未保存修改
  if (change?.source) return;
  dirty.value = true;
}

function withDocxExt(name: string): string {
  const trimmed = name.trim() || "未命名文档";
  return trimmed.toLowerCase().endsWith(".docx") ? trimmed : `${trimmed}.docx`;
}

function pickOpen(): void {
  fileInput.value?.click();
}

function confirmDiscard(): Promise<boolean> {
  if (!dirty.value) return Promise.resolve(true);
  return new Promise((resolve) => {
    let settled = false;
    const finish = (value: boolean) => {
      if (settled) return;
      settled = true;
      resolve(value);
    };
    dialog.warning({
      title: "放弃未保存的修改？",
      content: "当前修改尚未用于手写或下载。继续会丢弃本次编辑。",
      positiveText: "放弃修改",
      negativeText: "继续编辑",
      onPositiveClick: () => finish(true),
      onNegativeClick: () => finish(false),
      onClose: () => finish(false),
      onMaskClick: () => finish(false),
    });
  });
}

async function onFileChange(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  if (!(await confirmDiscard())) return;
  try {
    const bytes = new Uint8Array(await file.arrayBuffer());
    editorRef.value?.load(bytes);
    docName.value = withDocxExt(file.name);
    dirty.value = false;
  } catch (err) {
    dialog.error({ title: "打开失败", content: String(err), positiveText: "知道了" });
  }
}

async function newBlank(): Promise<void> {
  if (!(await confirmDiscard())) return;
  editorRef.value?.load(blankDocumentBytes());
  docName.value = "未命名文档.docx";
  dirty.value = false;
}

async function saveBytes(): Promise<Uint8Array | null> {
  const buf = await editorRef.value?.save();
  return buf ? new Uint8Array(buf) : null;
}

async function apply(): Promise<void> {
  if (busy.value) return;
  busy.value = true;
  try {
    const bytes = await saveBytes();
    if (!bytes) return;
    const ok = await importDocxBytes(bytes, docName.value);
    if (ok) {
      dirty.value = false;
      emit("close");
    } else if (store.status.startsWith("导入 docx 失败")) {
      dialog.error({
        title: "导入手写失败",
        content: store.status.replace(/^导入 docx 失败：/, ""),
        positiveText: "知道了",
      });
    }
  } catch (err) {
    dialog.error({ title: "导入手写失败", content: String(err), positiveText: "知道了" });
  } finally {
    busy.value = false;
  }
}

async function download(): Promise<void> {
  if (busy.value) return;
  busy.value = true;
  try {
    const bytes = await saveBytes();
    if (!bytes) return;
    const blob = new Blob([bytes.slice().buffer], {
      type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = withDocxExt(docName.value);
    link.click();
    URL.revokeObjectURL(url);
  } catch (err) {
    dialog.error({ title: "保存失败", content: String(err), positiveText: "知道了" });
  } finally {
    busy.value = false;
  }
}

async function requestClose(): Promise<void> {
  if (busy.value) return;
  if (await confirmDiscard()) emit("close");
}
</script>

<template>
  <Teleport to="body">
    <div class="word-editor-overlay" role="dialog" aria-modal="true" aria-label="Word 编辑器">
      <div class="word-editor-bar">
        <strong class="word-editor-name" :title="docName">{{ docName }}</strong>
        <HandwritingToolbar
          class="word-editor-tools"
          :options="fontOptions"
          :state="selectionState"
          :disabled="busy || !ready"
          :uploading="uploading"
          @apply-font="onApplyFont"
          @apply-font-size="onApplyFontSize"
          @toggle-bold="onToggleBold"
          @upload="onUpload"
          @invalid-size="onInvalidSize"
        />
        <span class="word-editor-hint">编辑完成后点「用于手写」导入手写稿，或下载 .docx</span>
        <div class="word-editor-actions">
          <NButton size="small" :disabled="busy || !ready" @click="pickOpen">打开 .docx</NButton>
          <NButton size="small" quaternary :disabled="busy || !ready" @click="newBlank">
            新建空白
          </NButton>
          <span class="word-editor-divider" />
          <NButton size="small" secondary :disabled="busy || !ready" @click="download">
            下载 DOCX
          </NButton>
          <NButton
            size="small"
            type="primary"
            :loading="busy"
            :disabled="!ready"
            @click="apply"
          >
            用于手写
          </NButton>
          <NButton size="small" quaternary @click="requestClose">关闭</NButton>
        </div>
      </div>
      <div class="word-editor-stage">
        <DocxEditor
          ref="editorRef"
          document="blank"
          :fonts="fonts"
          mode="edit"
          :i18n="zhCN"
          locale="zh-CN"
          measurement-unit="cm"
          :color-mode="colorMode"
          :title="docName"
          @ready="onReady"
          @change="onChange"
          @save="apply"
          @open="pickOpen"
        />
      </div>
      <input
        ref="fileInput"
        class="word-editor-file"
        type="file"
        accept=".docx,application/vnd.openxmlformats-officedocument.wordprocessingml.document"
        @change="onFileChange"
      />
    </div>
  </Teleport>
</template>

<style scoped>
.word-editor-overlay {
  position: fixed;
  inset: 0;
  z-index: 1400;
  display: flex;
  flex-direction: column;
  background: var(--card-bg, #fff);
}

.word-editor-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  row-gap: 6px;
  gap: 10px;
  min-height: 44px;
  padding: 6px 14px;
  border-bottom: 1px solid var(--border, #e2e6e4);
  background: var(--card-bg, #fff);
  color: var(--text-main, #1f2933);
}

.word-editor-name {
  flex: 0 1 auto;
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
}

.word-editor-tools {
  flex: 0 1 auto;
}

.word-editor-hint {
  flex: 1 1 100px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11.5px;
  color: var(--text-sub, #667085);
}

.word-editor-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: 0 0 auto;
  margin-left: auto;
}

.word-editor-divider {
  width: 1px;
  height: 18px;
  margin: 0 2px;
  background: var(--border, #e2e6e4);
}

.word-editor-stage {
  flex: 1 1 auto;
  min-height: 0;
  position: relative;
  overflow: hidden;
}

.word-editor-stage :deep(> *) {
  height: 100%;
}

.word-editor-file {
  display: none;
}

@media (max-width: 1180px) {
  .word-editor-hint {
    display: none;
  }
}
</style>
