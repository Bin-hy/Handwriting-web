<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from "vue";
import PdfViewer from "./PdfViewer.vue";
import OverlayLayer, { type OverlayTool } from "./OverlayLayer.vue";
import type { TextSelectionPayload } from "./PdfViewerStage.vue";
import { usePdfFillSession } from "./usePdfFillSession";
import {
  DETECT_DPI,
  RASTER_DPI,
  estimateFontSizePt,
  type Rect,
} from "./coords";
import {
  detectHighlightSuggestions,
  applyHighlightSuggestions,
  type HighlightSuggestion,
} from "./highlightDetect";
import {
  PdfFillError,
  pdfFillErrorMessage,
  preflightPdfBytes,
  validatePdfFile,
  validatePageCount,
} from "./pickPdf";
import { rasterizePdfPages } from "./rasterize";
import { api } from "../api.web";
import type { PdfFillPageBox, PdfFillRegion, PdfFillRestoreInput } from "./types";
import type { PdfFillApplyPayload } from "./applyToStore";
import type { UiHandwritingRole } from "../types";

const props = defineProps<{
  /** 新打开：本地 PDF 文件 */
  file?: File | null;
  /** 重开：上次应用会话快照 */
  restore?: PdfFillRestoreInput | null;
}>();

const emit = defineEmits<{
  (e: "apply", payload: PdfFillApplyPayload): void;
  (e: "cancel"): void;
}>();

const session = usePdfFillSession();
const viewerRef = ref<InstanceType<typeof PdfViewer> | null>(null);
const textareaRef = ref<HTMLTextAreaElement | null>(null);

const phase = ref<"preparing" | "opening" | "ready" | "error" | "applying" | "done">("preparing");
const errorMessage = ref("");
const applyError = ref("");
const statusText = ref("");
const attempt = ref(0);
const fileName = ref("");
const bytes = shallowRef<ArrayBuffer | null>(null);
const pagesMeta = ref<PdfFillPageBox[]>([]);
const restoreInput = shallowRef<PdfFillRestoreInput | null>(null);

const tool = ref<OverlayTool>("box");
const selectedId = ref<string | null>(null);
const dirty = ref(false);
const detecting = ref(false);
const detectScope = ref<"current" | "all">("current");
const applyProgress = ref<{ done: number; total: number } | null>(null);
let abortController: AbortController | null = null;
let lastSelectionKey = "";

const pageInfo = reactive({
  currentPage: 1,
  totalPages: 0,
  zoomPercent: 100,
});
const currentPageIndex = computed(() => Math.max(0, pageInfo.currentPage - 1));

const selectedRegion = computed<PdfFillRegion | null>(
  () => session.regions.value.find((r) => r.id === selectedId.value) ?? null,
);
const suggestionCount = computed(
  () => session.regions.value.filter((r) => r.source === "highlight").length,
);

const HIGHLIGHT_LABEL: Record<string, string> = {
  yellow: "黄色",
  green: "绿色",
  cyan: "青色",
  magenta: "品红",
  pink: "粉色",
  red: "红色",
  blue: "蓝色",
};
const HIGHLIGHT_COLOR: Record<string, string> = {
  yellow: "#facc15",
  green: "#22c55e",
  cyan: "#22d3ee",
  magenta: "#e879f9",
  pink: "#f472b6",
  red: "#f87171",
  blue: "#60a5fa",
};

function highlightLabel(color: string | null | undefined): string {
  if (!color) return "无高亮";
  return HIGHLIGHT_LABEL[color] ?? color;
}

const roleOptions = computed(() => {
  const opts: UiHandwritingRole[] = session.roles.value.map((r) => ({
    id: r.roleId,
    name: `手写角色 ${r.roleId - 1}（${highlightLabel(r.highlight)}）`,
    fontPath: "",
    printed: false,
    highlight: r.highlight,
    fill: null,
  }));
  return [
    { id: 0, label: "主手写体（默认）" },
    { id: 1, label: "打印体（不手写）" },
    ...opts.map((r) => ({ id: r.id, label: r.name })),
  ];
});

function regionsForPage(pageIndex: number): PdfFillRegion[] {
  return session.regions.value.filter((r) => r.page === pageIndex);
}

function resetState() {
  phase.value = "preparing";
  errorMessage.value = "";
  applyError.value = "";
  statusText.value = "";
  pageInfo.currentPage = 1;
  pageInfo.totalPages = 0;
  pageInfo.zoomPercent = 100;
  selectedId.value = null;
  dirty.value = false;
  detecting.value = false;
  applyProgress.value = null;
  lastSelectionKey = "";
  abortController = null;
  pagesMeta.value = [];
  restoreInput.value = null;
  session.dispose();
}

async function prepare() {
  resetState();
  try {
    if (props.restore) {
      restoreInput.value = props.restore;
      fileName.value = props.restore.fileName;
      bytes.value = props.restore.fileBytes;
      phase.value = "opening";
      attempt.value++;
      return;
    }
    if (props.file) {
      const file = props.file;
      const fileErr = validatePdfFile(file);
      if (fileErr) throw fileErr;
      const buf = await file.arrayBuffer();
      const pre = preflightPdfBytes(buf);
      if (pre) throw pre;
      fileName.value = file.name;
      bytes.value = buf;
      phase.value = "opening";
      attempt.value++;
      return;
    }
    throw new PdfFillError("EMPTY", "未选择 PDF 文件");
  } catch (err) {
    phase.value = "error";
    errorMessage.value = pdfFillErrorMessage(err);
  }
}

watch(
  () => [props.file, props.restore] as const,
  () => {
    void prepare();
  },
  { immediate: true },
);

function retryOpen() {
  if (!bytes.value || phase.value !== "error") return;
  errorMessage.value = "";
  phase.value = "opening";
  attempt.value++;
}

function onViewerReady(payload: { pages: PdfFillPageBox[]; pageCount: number; openMs: number }) {
  if (phase.value !== "opening") return;
  if (!bytes.value) {
    phase.value = "error";
    errorMessage.value = "PDF 文件数据已失效";
    return;
  }
  try {
    const pageErr = validatePageCount(payload.pageCount);
    if (pageErr) throw pageErr;
    const restore = restoreInput.value;
    if (restore) {
      session.restoreSession(
        fileName.value,
        bytes.value.slice(0),
        payload.pages,
        restore.regions,
        restore.roles,
      );
    } else {
      session.openSession(fileName.value, bytes.value.slice(0), payload.pages);
    }
    pagesMeta.value = payload.pages;
    pageInfo.totalPages = payload.pageCount;
    phase.value = "ready";
    dirty.value = false;
    selectedId.value = null;
    statusText.value = `已打开 ${payload.pageCount} 页`;
  } catch (err) {
    phase.value = "error";
    errorMessage.value = pdfFillErrorMessage(err);
  }
}

function onViewerFailed(err: PdfFillError) {
  if (phase.value === "applying" || phase.value === "done") return;
  phase.value = "error";
  errorMessage.value = pdfFillErrorMessage(err);
}

function onPageChange(payload: { currentPage: number; totalPages: number }) {
  pageInfo.currentPage = payload.currentPage;
  pageInfo.totalPages = payload.totalPages || pagesMeta.value.length;
}

function onZoomChange(payload: { zoomLevel: number | string; currentZoomLevel: number }) {
  pageInfo.zoomPercent = Math.round((payload.currentZoomLevel ?? 1) * 100);
}

function requestCancel() {
  if (phase.value === "applying") {
    abortController?.abort();
    return;
  }
  if (dirty.value && !window.confirm("放弃当前未应用的修改并关闭编辑器？")) return;
  emit("cancel");
}

function jumpToPageInput(ev: Event) {
  const n = Number((ev.target as HTMLInputElement).value);
  if (!Number.isFinite(n) || n < 1) return;
  viewerRef.value?.scrollToPage(n);
  (ev.target as HTMLInputElement).value = String(pageInfo.currentPage);
}

function selectRegion(id: string | null) {
  selectedId.value = id;
}

function focusTextInput() {
  void nextTick(() => {
    textareaRef.value?.focus();
    textareaRef.value?.select();
  });
}

function onOverlayCreate(pageIndex: number, rect: Rect) {
  if (phase.value !== "ready") return;
  const region = session.addRegion({
    page: pageIndex,
    x: rect.x,
    y: rect.y,
    w: rect.w,
    h: rect.h,
    text: "",
    source: "manual",
  });
  selectedId.value = region.id;
  dirty.value = true;
  statusText.value = "已创建区域，请输入文字";
  focusTextInput();
}

function onOverlaySelect(id: string | null) {
  selectedId.value = id;
}

function onOverlayUpdate(id: string, patch: Partial<Pick<PdfFillRegion, "x" | "y" | "w" | "h">>) {
  if (session.updateRegion(id, patch)) dirty.value = true;
}

function onOverlayDelete(id: string) {
  if (session.removeRegion(id)) {
    dirty.value = true;
    if (selectedId.value === id) selectedId.value = null;
  }
}

function onOverlayEdit(id: string) {
  selectedId.value = id;
  focusTextInput();
}

function onTextSelection(payload: TextSelectionPayload | null) {
  if (tool.value !== "select" || phase.value !== "ready") return;
  if (!payload || !payload.text.trim()) {
    lastSelectionKey = "";
    return;
  }
  const key = `${payload.page}:${payload.rect.x.toFixed(2)},${payload.rect.y.toFixed(2)},${payload.rect.w.toFixed(2)},${payload.rect.h.toFixed(2)}:${payload.text}`;
  if (key === lastSelectionKey) return;
  lastSelectionKey = key;
  const lineCount = Math.max(1, payload.text.split("\n").length);
  const region = session.addRegion({
    page: payload.page,
    x: payload.rect.x,
    y: payload.rect.y,
    w: payload.rect.w,
    h: payload.rect.h,
    text: payload.text,
    source: "selection",
    fontSizePt: estimateFontSizePt(payload.rect.h, lineCount),
  });
  selectedId.value = region.id;
  dirty.value = true;
  statusText.value = `已按选区创建区域（${payload.text.length} 字）`;
}

function onBackgroundPointerDown() {
  if (tool.value === "select" && selectedId.value) selectedId.value = null;
}

function updateSelectedText(ev: Event) {
  const region = selectedRegion.value;
  if (!region) return;
  if (session.setRegionText(region.id, (ev.target as HTMLTextAreaElement).value)) dirty.value = true;
}

function updateSelectedFontSize(ev: Event) {
  const region = selectedRegion.value;
  if (!region) return;
  const v = Number((ev.target as HTMLInputElement).value);
  if (!Number.isFinite(v)) return;
  const clamped = Math.min(200, Math.max(4, Math.round(v * 2) / 2));
  if (session.setRegionFontSize(region.id, clamped)) dirty.value = true;
}

function updateSelectedRole(ev: Event) {
  const region = selectedRegion.value;
  if (!region) return;
  const roleId = Number((ev.target as HTMLSelectElement).value);
  if (!Number.isFinite(roleId)) return;
  if (session.setRegionRole(region.id, roleId)) dirty.value = true;
}

function deleteSelected() {
  const id = selectedId.value;
  if (!id) return;
  onOverlayDelete(id);
}

function duplicateSelected() {
  const region = selectedRegion.value;
  if (!region) return;
  const copy = session.addRegion({
    page: region.page,
    x: region.x + 6,
    y: region.y + 6,
    w: region.w,
    h: region.h,
    text: region.text,
    source: "manual",
    fontSizePt: region.fontSizePt,
    roleId: region.roleId,
    highlight: region.highlight ?? null,
    lineSpacing: region.lineSpacing,
  });
  selectedId.value = copy.id;
  dirty.value = true;
  statusText.value = "已复制区域";
}

function acceptSuggestions() {
  const n = session.acceptAllSuggestions();
  if (n > 0) {
    dirty.value = true;
    statusText.value = `已接受 ${n} 个高亮建议`;
  }
}

function clearSuggestions() {
  const n = session.clearSuggestions();
  if (n > 0) {
    dirty.value = true;
    statusText.value = `已清空 ${n} 个高亮建议`;
  }
}

async function renderPageImageData(pageIndex: number): Promise<ImageData> {
  const viewer = viewerRef.value;
  if (!viewer) throw new Error("查看器尚未就绪");
  const pageBox = pagesMeta.value[pageIndex];
  if (!pageBox) throw new Error("页码不存在");
  const blob = await viewer.renderPagePng(pageIndex, {
    scaleFactor: DETECT_DPI / 72,
    rotation: pageBox.rotation / 90,
    imageType: "image/png",
  });
  const bitmap = await createImageBitmap(blob);
  try {
    const canvas = new OffscreenCanvas(bitmap.width, bitmap.height);
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    if (!ctx) throw new Error("无法创建检测画布");
    ctx.drawImage(bitmap, 0, 0);
    return ctx.getImageData(0, 0, bitmap.width, bitmap.height);
  } finally {
    bitmap.close();
  }
}

async function runHighlightDetection() {
  if (phase.value !== "ready" || detecting.value) return;
  detecting.value = true;
  applyError.value = "";
  try {
    const targets =
      detectScope.value === "all"
        ? pagesMeta.value.map((p) => p.page)
        : [currentPageIndex.value];
    const perPage = new Map<number, HighlightSuggestion[]>();
    for (let i = 0; i < targets.length; i++) {
      const pageIndex = targets[i];
      statusText.value = `正在识别高亮（${i + 1}/${targets.length}）…`;
      await new Promise((r) => window.setTimeout(r, 0));
      const image = await renderPageImageData(pageIndex);
      const suggestions = detectHighlightSuggestions(image, pageIndex, DETECT_DPI);
      perPage.set(pageIndex, suggestions);
    }
    let total = 0;
    for (const [pageIndex, suggestions] of perPage) {
      if (suggestions.length === 0) continue;
      applyHighlightSuggestions(session, pageIndex, suggestions);
      total += suggestions.length;
    }
    if (total === 0) {
      statusText.value = "未检测到高亮区域，可直接手动画框或拖选文字";
    } else {
      dirty.value = true;
      statusText.value = `已生成 ${total} 个高亮建议（可全部接受或清空）`;
    }
  } catch (err) {
    applyError.value = `高亮识别失败：${pdfFillErrorMessage(err)}`;
    statusText.value = "高亮识别失败";
  } finally {
    detecting.value = false;
  }
}

async function applyResult() {
  if (phase.value !== "ready") return;
  const regions = session.regions.value;
  const nonEmpty = regions.filter((r) => r.text.trim() !== "");
  if (regions.length > 0 && nonEmpty.length === 0) {
    if (!window.confirm("所有区域都未填写文字，将作为纯底图应用，是否继续？")) return;
  }
  const viewer = viewerRef.value;
  if (!viewer) {
    applyError.value = "查看器尚未就绪，无法生成底图";
    return;
  }
  applyError.value = "";
  phase.value = "applying";
  const abort = new AbortController();
  abortController = abort;
  applyProgress.value = { done: 0, total: session.pages.value.length };
  try {
    const rasterPages = await rasterizePdfPages({
      pages: session.pages.value,
      renderPage: (pageIndex, options) => viewer.renderPagePng(pageIndex, options),
      registerPage: (data, name) => api.registerBackgroundPage(data, name),
      cleanupPage: (path) => api.releaseLocalFile(path),
      maskRegions: nonEmpty.map((r) => ({ page: r.page, x: r.x, y: r.y, w: r.w, h: r.h })),
      dpi: RASTER_DPI,
      signal: abort.signal,
      onProgress: (done, total) => {
        applyProgress.value = { done, total };
      },
    });
    const payload: PdfFillApplyPayload = {
      fileName: fileName.value,
      fileBytes: bytes.value ?? new ArrayBuffer(0),
      pages: session.pages.value.map((p) => ({ ...p })),
      regions: regions.map((r) => ({ ...r })),
      roles: session.roles.value.map((r) => ({ ...r })),
      pagePaths: rasterPages.map((p) => p.path),
      dpi: RASTER_DPI,
    };
    phase.value = "done";
    emit("apply", payload);
  } catch (err) {
    if (err instanceof PdfFillError && err.code === "CANCELLED") {
      statusText.value = "已取消应用，未修改主站内容";
    } else {
      const msg = pdfFillErrorMessage(err);
      applyError.value = `应用失败：${msg}`;
      statusText.value = `应用失败：${msg}`;
    }
    phase.value = "ready";
  } finally {
    applyProgress.value = null;
    abortController = null;
  }
}

function cancelApply() {
  abortController?.abort();
}

function onKeyDown(ev: KeyboardEvent) {
  const target = ev.target as HTMLElement | null;
  const tag = target?.tagName?.toLowerCase() ?? "";
  const typing = tag === "input" || tag === "textarea" || tag === "select" || !!target?.isContentEditable;
  if (ev.key === "Escape") {
    if (typing) return;
    ev.preventDefault();
    if (selectedId.value) {
      selectedId.value = null;
    } else {
      requestCancel();
    }
    return;
  }
  if ((ev.key === "Delete" || ev.key === "Backspace") && !typing) {
    if (selectedId.value) {
      ev.preventDefault();
      deleteSelected();
    }
  }
}

onMounted(() => {
  window.addEventListener("keydown", onKeyDown);
});

onBeforeUnmount(() => {
  window.removeEventListener("keydown", onKeyDown);
  abortController?.abort();
  session.dispose();
});

const pageNumbers = computed(() => Array.from({ length: Math.max(1, pageInfo.totalPages) }, (_, i) => i + 1));
</script>

<template>
  <div class="pdf-fill-editor" :class="{ busy: phase === 'applying' || phase === 'done' }">
    <header class="pfe-bar">
      <div class="pfe-title">
        <strong>PDF 填空</strong>
        <span v-if="fileName" class="pfe-file" :title="fileName">{{ fileName }}</span>
      </div>
      <div class="pfe-tools">
        <button
          class="pfe-btn"
          :class="{ active: tool === 'select' }"
          :disabled="phase !== 'ready'"
          title="点击区域、拖选文字（无文本层时可手动画框）"
          @click="tool = 'select'"
        >选择 / 选字</button>
        <button
          class="pfe-btn"
          :class="{ active: tool === 'box' }"
          :disabled="phase !== 'ready'"
          title="在页面上拖拽拉出矩形区域"
          @click="tool = 'box'"
        >框选区域</button>
        <span class="pfe-sep" />
        <select v-model="detectScope" class="pfe-select" :disabled="phase !== 'ready' || detecting">
          <option value="current">当前页</option>
          <option value="all">全部页</option>
        </select>
        <button
          class="pfe-btn"
          :disabled="phase !== 'ready' || detecting"
          data-testid="detect-highlight"
          @click="runHighlightDetection"
        >{{ detecting ? "识别中…" : "识别高亮（建议）" }}</button>
        <button class="pfe-btn" :disabled="phase !== 'ready' || suggestionCount === 0" @click="acceptSuggestions">
          接受建议{{ suggestionCount ? `（${suggestionCount}）` : "" }}
        </button>
        <button class="pfe-btn" :disabled="phase !== 'ready' || suggestionCount === 0" @click="clearSuggestions">
          清空建议
        </button>
      </div>
      <div class="pfe-actions">
        <button class="pfe-btn" :disabled="phase === 'applying' || phase === 'done'" @click="requestCancel">取消</button>
        <button
          class="pfe-btn primary"
          data-testid="apply-pdf-fill"
          :disabled="phase !== 'ready'"
          @click="applyResult"
        >应用</button>
      </div>
    </header>

    <div class="pfe-body">
      <div class="pfe-main">
        <div
          v-if="phase === 'preparing' || phase === 'opening'"
          class="pfe-state overlay"
        >
          <div class="pfe-state-title">正在加载 PDF…</div>
          <div class="pfe-state-sub">首次打开需加载 PDF 引擎，请稍候</div>
        </div>
        <div v-else-if="phase === 'error'" class="pfe-state error" data-testid="editor-error">
          <div class="pfe-state-title">无法打开 PDF</div>
          <div class="pfe-state-sub">{{ errorMessage }}</div>
          <div class="pfe-state-actions">
            <button v-if="bytes" class="pfe-btn" @click="retryOpen">重试</button>
            <button class="pfe-btn" @click="requestCancel">关闭</button>
          </div>
        </div>
        <PdfViewer
          v-if="phase === 'opening' || phase === 'ready' || phase === 'applying' || phase === 'done'"
          :key="attempt"
          ref="viewerRef"
          :bytes="bytes"
          :name="fileName"
          @ready="onViewerReady"
          @failed="onViewerFailed"
          @page-change="onPageChange"
          @zoom-change="onZoomChange"
          @selection="onTextSelection"
          @background-pointerdown="onBackgroundPointerDown"
        >
          <template #page-overlay="{ pageIndex, pageBox }">
            <OverlayLayer
              :page-index="pageIndex"
              :page-box="pageBox"
              :regions="regionsForPage(pageIndex)"
              :selected-id="selectedId"
              :tool="tool"
              @create="onOverlayCreate(pageIndex, $event)"
              @select="onOverlaySelect"
              @update="onOverlayUpdate"
              @delete="onOverlayDelete"
              @edit="onOverlayEdit"
            />
          </template>
        </PdfViewer>

        <div v-if="phase === 'ready' || phase === 'opening' || phase === 'applying'" class="pfe-nav">
          <button class="pfe-btn" :disabled="pageInfo.currentPage <= 1" @click="viewerRef?.prevPage()">上一页</button>
          <span class="pfe-page-info">{{ pageInfo.currentPage }} / {{ pageInfo.totalPages || pagesMeta.length }}</span>
          <button class="pfe-btn" :disabled="pageInfo.currentPage >= (pageInfo.totalPages || pagesMeta.length)" @click="viewerRef?.nextPage()">下一页</button>
          <select class="pfe-select" :value="pageInfo.currentPage" @change="jumpToPageInput">
            <option v-for="n in pageNumbers" :key="n" :value="n">第 {{ n }} 页</option>
          </select>
          <span class="pfe-sep" />
          <button class="pfe-btn" data-testid="zoom-out" :disabled="phase !== 'ready'" @click="viewerRef?.zoomOut()">－</button>
          <span class="pfe-zoom">{{ pageInfo.zoomPercent }}%</span>
          <button class="pfe-btn" data-testid="zoom-in" :disabled="phase !== 'ready'" @click="viewerRef?.zoomIn()">＋</button>
          <button class="pfe-btn" :disabled="phase !== 'ready'" @click="viewerRef?.fitWidth()">适应宽度</button>
          <button class="pfe-btn" :disabled="phase !== 'ready'" @click="viewerRef?.fitPage()">适应页面</button>
        </div>

        <div v-if="applyProgress" class="pfe-progress" data-testid="apply-progress">
          <div class="pfe-progress-card">
            <div class="pfe-progress-title">正在生成页面底图 {{ applyProgress.done }} / {{ applyProgress.total }}</div>
            <div class="pfe-progress-bar"><span :style="{ width: `${applyProgress.total ? (applyProgress.done / applyProgress.total) * 100 : 0}%` }" /></div>
            <button class="pfe-btn" @click="cancelApply">取消应用</button>
          </div>
        </div>
      </div>

      <aside class="pfe-side">
        <div v-if="applyError" class="pfe-error" data-testid="apply-error">
          <span>{{ applyError }}</span>
          <button class="pfe-link" @click="applyError = ''">关闭</button>
        </div>
        <div class="pfe-side-block">
          <div class="pfe-side-title">区域（{{ session.regions.value.length }}）</div>
          <div v-if="session.regions.value.length === 0" class="pfe-empty">
            在页面上拖框，或切换到「选择 / 选字」拖选文字；也可用「识别高亮（建议）」
          </div>
          <div v-else class="pfe-region-list">
            <div
              v-for="r in session.regions.value"
              :key="r.id"
              class="pfe-region-item"
              :class="{ selected: r.id === selectedId, suggestion: r.source === 'highlight' }"
              @click="selectRegion(r.id); viewerRef?.scrollToPage(r.page + 1)"
            >
              <span class="pfe-region-page">P{{ r.page + 1 }}</span>
              <span class="pfe-region-text">{{ r.text || "（未填写文字）" }}</span>
              <span v-if="r.roleId === 1" class="pfe-tag">打印</span>
              <span v-else-if="r.highlight" class="pfe-swatch" :style="{ background: HIGHLIGHT_COLOR[r.highlight] || '#94a3b8' }" :title="highlightLabel(r.highlight)" />
              <button class="pfe-x" title="删除区域" @click.stop="onOverlayDelete(r.id)">×</button>
            </div>
          </div>
        </div>

        <div v-if="selectedRegion" class="pfe-side-block pfe-editor-block">
          <div class="pfe-side-title">当前区域（第 {{ selectedRegion.page + 1 }} 页）</div>
          <label class="pfe-field">
            <span>文字（支持多行）</span>
            <textarea
              ref="textareaRef"
              data-testid="region-text"
              rows="4"
              :value="selectedRegion.text"
              placeholder="输入该区域要手写/打印的文字…"
              @input="updateSelectedText"
            />
          </label>
          <div class="pfe-row">
            <label class="pfe-field small">
              <span>字号 (pt)</span>
              <input
                data-testid="region-font-size"
                type="number"
                min="4"
                max="200"
                step="0.5"
                :value="selectedRegion.fontSizePt"
                @change="updateSelectedFontSize"
              />
            </label>
            <label class="pfe-field grow">
              <span>角色</span>
              <select :value="selectedRegion.roleId" data-testid="region-role" @change="updateSelectedRole">
                <option v-for="opt in roleOptions" :key="opt.id" :value="opt.id">{{ opt.label }}</option>
              </select>
            </label>
          </div>
          <div class="pfe-row">
            <button class="pfe-btn" @click="duplicateSelected">复制</button>
            <button class="pfe-btn danger" @click="deleteSelected">删除</button>
          </div>
        </div>

        <div class="pfe-side-block">
          <div class="pfe-side-title">角色草稿（{{ session.roles.value.length }}）</div>
          <div v-if="session.roles.value.length === 0" class="pfe-empty">
            高亮建议会按颜色自动生成手写角色；也可在区域「角色」中选择打印体或主手写体
          </div>
          <div v-else class="pfe-role-list">
            <div v-for="r in session.roles.value" :key="r.roleId" class="pfe-role-item">
              <span class="pfe-swatch" :style="{ background: HIGHLIGHT_COLOR[r.highlight || ''] || '#94a3b8' }" />
              <span>手写角色 {{ r.roleId - 1 }}（{{ highlightLabel(r.highlight) }}）</span>
            </div>
          </div>
        </div>

        <div class="pfe-status" data-testid="editor-status">{{ statusText }}</div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.pdf-fill-editor {
  position: fixed;
  inset: 0;
  z-index: 2000;
  display: flex;
  flex-direction: column;
  background: #f8fafc;
  color: #0f172a;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
  font-size: 13px;
}
.pfe-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 12px;
  background: #ffffff;
  border-bottom: 1px solid #e2e8f0;
  flex-wrap: wrap;
}
.pfe-title {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 120px;
}
.pfe-file {
  max-width: 200px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #64748b;
  font-size: 12px;
}
.pfe-tools {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: 1;
  flex-wrap: wrap;
}
.pfe-actions {
  display: flex;
  gap: 6px;
}
.pfe-btn {
  padding: 4px 10px;
  font-size: 12px;
  border: 1px solid #cbd5e1;
  background: #fff;
  color: #1e293b;
  border-radius: 5px;
  cursor: pointer;
  line-height: 1.5;
}
.pfe-btn:hover:not(:disabled) {
  background: #f1f5f9;
}
.pfe-btn.active {
  border-color: #2e7d74;
  background: #e6f4f2;
  color: #1f5f58;
  font-weight: 600;
}
.pfe-btn.primary {
  border-color: #2e7d74;
  background: #2e7d74;
  color: #fff;
}
.pfe-btn.primary:hover:not(:disabled) {
  background: #256a62;
}
.pfe-btn.danger {
  border-color: #fca5a5;
  color: #b91c1c;
}
.pfe-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.pfe-select {
  padding: 4px 6px;
  font-size: 12px;
  border: 1px solid #cbd5e1;
  border-radius: 5px;
  background: #fff;
}
.pfe-sep {
  width: 1px;
  height: 18px;
  background: #e2e8f0;
  margin: 0 2px;
}
.pfe-body {
  display: flex;
  flex: 1;
  min-height: 0;
}
.pfe-main {
  position: relative;
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
  min-height: 0;
  background: #e5e7eb;
}
.pfe-state {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: #475569;
}
.pfe-state.error {
  color: #b91c1c;
}
.pfe-state.overlay {
  position: absolute;
  inset: 0;
  z-index: 10;
  background: #f8fafc;
}
.pfe-state-title {
  font-size: 16px;
  font-weight: 600;
}
.pfe-state-sub {
  max-width: 480px;
  text-align: center;
  line-height: 1.6;
}
.pfe-state-actions {
  display: flex;
  gap: 8px;
  margin-top: 6px;
}
.pfe-nav {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  background: #ffffff;
  border-top: 1px solid #e2e8f0;
  flex-wrap: wrap;
}
.pfe-page-info,
.pfe-zoom {
  font-size: 12px;
  color: #475569;
  min-width: 48px;
  text-align: center;
}
.pfe-side {
  width: 300px;
  flex-shrink: 0;
  background: #ffffff;
  border-left: 1px solid #e2e8f0;
  overflow-y: auto;
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.pfe-side-block {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.pfe-side-title {
  font-weight: 600;
  font-size: 12px;
  color: #334155;
}
.pfe-empty {
  font-size: 12px;
  color: #94a3b8;
  line-height: 1.6;
}
.pfe-region-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 220px;
  overflow-y: auto;
}
.pfe-region-item {
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 4px 6px;
  border: 1px solid #e2e8f0;
  border-radius: 5px;
  cursor: pointer;
  background: #fff;
}
.pfe-region-item:hover {
  background: #f8fafc;
}
.pfe-region-item.selected {
  border-color: #dc2626;
  background: #fef2f2;
}
.pfe-region-item.suggestion {
  border-left: 3px solid #d97706;
}
.pfe-region-page {
  font-size: 10px;
  color: #64748b;
  flex-shrink: 0;
}
.pfe-region-text {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12px;
}
.pfe-tag {
  font-size: 10px;
  color: #475569;
  background: #f1f5f9;
  border-radius: 3px;
  padding: 0 3px;
}
.pfe-swatch {
  display: inline-block;
  width: 10px;
  height: 10px;
  border-radius: 2px;
  border: 1px solid rgba(15, 23, 42, 0.2);
  flex-shrink: 0;
}
.pfe-x {
  border: none;
  background: transparent;
  color: #94a3b8;
  cursor: pointer;
  font-size: 14px;
  line-height: 1;
  padding: 0 2px;
}
.pfe-x:hover {
  color: #dc2626;
}
.pfe-editor-block {
  padding: 8px;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  background: #f8fafc;
}
.pfe-field {
  display: flex;
  flex-direction: column;
  gap: 3px;
  font-size: 12px;
  color: #475569;
}
.pfe-field.small {
  width: 84px;
  flex-shrink: 0;
}
.pfe-field.grow {
  flex: 1;
}
.pfe-field input,
.pfe-field select,
.pfe-field textarea {
  font-size: 12px;
  padding: 4px 6px;
  border: 1px solid #cbd5e1;
  border-radius: 5px;
  background: #fff;
  color: #0f172a;
  font-family: inherit;
  box-sizing: border-box;
  width: 100%;
}
.pfe-field textarea {
  resize: vertical;
  min-height: 60px;
  line-height: 1.5;
}
.pfe-row {
  display: flex;
  gap: 6px;
  align-items: flex-end;
  margin-top: 4px;
}
.pfe-role-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 12px;
}
.pfe-role-item {
  display: flex;
  align-items: center;
  gap: 6px;
}
.pfe-status {
  font-size: 12px;
  color: #475569;
  border-top: 1px dashed #e2e8f0;
  padding-top: 8px;
  line-height: 1.5;
  word-break: break-word;
}
.pfe-error {
  display: flex;
  justify-content: space-between;
  gap: 6px;
  padding: 6px 8px;
  border-radius: 5px;
  background: #fef2f2;
  border: 1px solid #fecaca;
  color: #b91c1c;
  font-size: 12px;
  line-height: 1.5;
}
.pfe-link {
  border: none;
  background: none;
  color: #2563eb;
  cursor: pointer;
  font-size: 12px;
}
.pfe-progress {
  position: absolute;
  inset: 0;
  z-index: 20;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(15, 23, 42, 0.35);
}
.pfe-progress-card {
  width: 320px;
  background: #fff;
  border-radius: 8px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  box-shadow: 0 8px 24px rgba(15, 23, 42, 0.25);
}
.pfe-progress-title {
  font-size: 13px;
  font-weight: 600;
}
.pfe-progress-bar {
  height: 8px;
  background: #e2e8f0;
  border-radius: 4px;
  overflow: hidden;
}
.pfe-progress-bar span {
  display: block;
  height: 100%;
  background: #2e7d74;
  transition: width 0.15s ease;
}
.pdf-fill-editor.busy .pfe-side,
.pdf-fill-editor.busy .pfe-nav,
.pdf-fill-editor.busy .pfe-bar {
  pointer-events: none;
}
</style>
