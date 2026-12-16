<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import { NAutoComplete, NButton, NSelect } from "naive-ui";
import type { EditorFontOption } from "./editorFonts";
import type { HandwritingSelectionState } from "./useHandwritingFormatting";

const props = withDefaults(
  defineProps<{
    options: EditorFontOption[];
    state: HandwritingSelectionState;
    disabled?: boolean;
    uploading?: boolean;
  }>(),
  { disabled: false, uploading: false },
);

const emit = defineEmits<{
  (e: "applyFont", family: string): void;
  (e: "applyFontSize", pt: number): void;
  (e: "toggleBold"): void;
  (e: "upload", file: File): void;
  (e: "invalidSize", message: string): void;
}>();

const UPLOAD_VALUE = "__upload_local_font__";
const SIZE_PRESETS = ["10.5", "12", "14", "16", "18", "22", "24", "26", "28", "36"];

const controlsDisabled = computed(() => props.disabled || !props.state.hasSelection);
const uploadInput = ref<HTMLInputElement | null>(null);

type FontSelectOption =
  | { label: string; value: string }
  | {
      type: "group";
      label: string;
      key: string;
      children: Array<{ label: string; value: string }>;
    };

const fontSelectOptions = computed<FontSelectOption[]>(() => {
  const asset = props.options
    .filter((option) => option.group === "asset")
    .map((option) => ({ label: option.label, value: option.family }));
  const session = props.options
    .filter((option) => option.group === "session")
    .map((option) => ({ label: option.label, value: option.family }));
  const result: FontSelectOption[] = [];
  const current = props.state.fontFamily;
  if (
    props.state.hasSelection &&
    !props.state.fontMixed &&
    current &&
    !props.options.some((option) => option.family.toLowerCase() === current.toLowerCase())
  ) {
    result.push({ label: `${current}（当前）`, value: current });
  }
  if (asset.length > 0) {
    result.push({ type: "group", label: "素材库", key: "asset", children: asset });
  }
  if (session.length > 0) {
    result.push({ type: "group", label: "本机字体", key: "session", children: session });
  }
  result.push({ label: "上传本地字体…", value: UPLOAD_VALUE });
  return result;
});

const fontValue = computed<string | null>(() => {
  if (!props.state.hasSelection || props.state.fontMixed) return null;
  return props.state.fontFamily;
});

const fontPlaceholder = computed(() => {
  if (!props.state.hasSelection) return "选择字体";
  if (props.state.fontMixed) return "多种字体";
  return "选择字体";
});

function onFontSelect(value: string): void {
  if (value === UPLOAD_VALUE) {
    triggerUpload();
    return;
  }
  emit("applyFont", value);
}

function triggerUpload(): void {
  if (props.disabled || props.uploading) return;
  uploadInput.value?.click();
}

function onUploadChange(event: Event): void {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  emit("upload", file);
}

function formatSize(pt: number): string {
  const rounded = Math.round(pt * 2) / 2;
  const text = Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1);
  return `${text} pt`;
}

function parseSize(raw: string): number | null {
  const text = raw.trim().replace(/\s*pt$/i, "").trim();
  if (!text) return null;
  const value = Number(text);
  if (!Number.isFinite(value) || value < 1 || value > 1638) return null;
  return Math.round(value * 2) / 2;
}

const sizePresetOptions = SIZE_PRESETS.map((value) => ({
  label: `${value} pt`,
  value: `${value} pt`,
}));

const sizeInput = ref("");
const sizeFocused = ref(false);

function syncSizeText(): void {
  if (
    props.state.hasSelection &&
    !props.state.sizeMixed &&
    props.state.fontSizePt !== null
  ) {
    sizeInput.value = formatSize(props.state.fontSizePt);
  } else {
    sizeInput.value = "";
  }
}

watch(
  () => [props.state.hasSelection, props.state.sizeMixed, props.state.fontSizePt],
  () => syncSizeText(),
  { immediate: true },
);

const sizePlaceholder = computed(() => {
  if (!props.state.hasSelection) return "字号";
  if (props.state.sizeMixed) return "多种字号";
  return "字号";
});

function onSizeUpdate(value: string | null): void {
  sizeInput.value = value ?? "";
}

function commitSize(raw = sizeInput.value): void {
  if (controlsDisabled.value) return;
  const pt = parseSize(raw);
  if (pt === null) {
    emit("invalidSize", "请输入 1–1638 之间的字号数值");
    syncSizeText();
    return;
  }
  const unified = props.state.fontSizePt;
  if (
    !props.state.sizeMixed &&
    unified !== null &&
    Math.abs(unified - pt) < 0.001
  ) {
    syncSizeText();
    return;
  }
  emit("applyFontSize", pt);
  void nextTick(() => {
    syncSizeText();
  });
}

function onSizeSelect(value: string | null): void {
  if (value === null) return;
  sizeInput.value = value;
  commitSize(value);
}

function onSizeFocus(): void {
  sizeFocused.value = true;
}

function onSizeEnter(event: KeyboardEvent): void {
  const target = event.target as HTMLInputElement | null;
  commitSize(target?.value ?? sizeInput.value);
}

function onSizeBlur(): void {
  sizeFocused.value = false;
  commitSize();
}

const boldTitle = computed(() => {
  if (!props.state.hasSelection) return "加粗（请先选中文字）";
  if (props.state.boldMixed) return "加粗：部分文字加粗";
  return props.state.bold ? "加粗：已开启" : "加粗：未开启";
});

const boldPressed = computed(() => {
  if (!props.state.hasSelection) return "false";
  if (props.state.boldMixed) return "mixed";
  return props.state.bold ? "true" : "false";
});
</script>

<template>
  <div class="hw-toolbar" role="group" aria-label="手写字体">
    <span class="hw-control hw-font" title="手写字体" @mousedown.capture.prevent>
      <NSelect
        size="small"
        :value="fontValue"
        :options="fontSelectOptions"
        :placeholder="fontPlaceholder"
        :disabled="controlsDisabled || uploading"
        filterable
        :consistent-menu-width="false"
        style="width: 168px"
        @update:value="onFontSelect"
      />
    </span>
    <span
      class="hw-control hw-size"
      title="字号（pt）"
      @keydown.enter.capture.prevent.stop="onSizeEnter"
    >
      <NAutoComplete
        size="small"
        :value="sizeInput"
        :options="sizePresetOptions"
        :placeholder="sizePlaceholder"
        :disabled="controlsDisabled"
        :input-props="{ 'aria-label': '字号' }"
        style="width: 92px"
        @update:value="onSizeUpdate"
        @select="onSizeSelect"
        @focus="onSizeFocus"
        @blur="onSizeBlur"
      />
    </span>
    <span
      class="hw-control hw-bold-wrap"
      title="加粗"
      @mousedown.capture.prevent
    >
      <NButton
        size="small"
        class="hw-bold"
        :class="{
          'is-on': state.hasSelection && state.bold === true,
          'is-mixed': state.hasSelection && state.boldMixed,
        }"
        :disabled="controlsDisabled"
        :type="state.hasSelection && state.bold === true ? 'primary' : 'default'"
        :secondary="!(state.hasSelection && state.bold === true)"
        :aria-label="boldTitle"
        :aria-pressed="boldPressed"
        @click="emit('toggleBold')"
      >
        <span class="hw-bold-glyph">B</span>
      </NButton>
    </span>
    <span v-if="uploading" class="hw-status">上传中…</span>
    <span v-else-if="!state.hasSelection" class="hw-hint">先在文档中选中文字</span>
    <input
      ref="uploadInput"
      class="hw-upload-input"
      type="file"
      accept=".ttf,.ttc,.otf"
      tabindex="-1"
      @change="onUploadChange"
    />
  </div>
</template>

<style scoped>
.hw-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  min-width: 0;
}

.hw-control {
  display: inline-flex;
  align-items: center;
  flex: 0 0 auto;
}

.hw-bold-glyph {
  font-weight: 800;
  font-size: 13px;
  line-height: 1;
}

.hw-bold.is-on {
  font-weight: 800;
}

.hw-bold.is-mixed {
  border-style: dashed !important;
  position: relative;
}

.hw-bold.is-mixed::after {
  content: "";
  position: absolute;
  right: 3px;
  top: 2px;
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--we-accent, #18a058);
}

.hw-hint,
.hw-status {
  font-size: 11.5px;
  color: var(--we-text-sub, #667085);
  white-space: nowrap;
}

.hw-upload-input {
  display: none;
}

@media (max-width: 1180px) {
  .hw-hint {
    display: none;
  }

  .hw-font :deep(.n-select) {
    width: 140px !important;
  }
}

@media (max-width: 720px) {
  .hw-toolbar {
    width: 100%;
  }

  .hw-font {
    flex: 1 1 120px;
    min-width: 0;
  }

  .hw-font :deep(.n-select) {
    width: 100% !important;
  }
}
</style>
