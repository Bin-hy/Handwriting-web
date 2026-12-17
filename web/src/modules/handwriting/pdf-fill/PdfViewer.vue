<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { createPluginRegistration } from "@embedpdf/core";
import { EmbedPDF } from "@embedpdf/core/vue";
import { usePdfiumEngine } from "@embedpdf/engines/vue";
import { DocumentManagerPluginPackage } from "@embedpdf/plugin-document-manager/vue";
import { InteractionManagerPluginPackage } from "@embedpdf/plugin-interaction-manager/vue";
import { RenderPluginPackage } from "@embedpdf/plugin-render/vue";
import { ScrollPluginPackage } from "@embedpdf/plugin-scroll/vue";
import { SelectionPluginPackage } from "@embedpdf/plugin-selection/vue";
import { ViewportPluginPackage } from "@embedpdf/plugin-viewport/vue";
import { ZoomPluginPackage } from "@embedpdf/plugin-zoom/vue";
import pdfiumWasmUrl from "@embedpdf/pdfium/pdfium.wasm?url";
import PdfViewerSession from "./PdfViewerSession.vue";
import type { TextSelectionPayload } from "./PdfViewerStage.vue";
import type { PdfFillPageBox } from "./types";
import { PdfFillError } from "./pickPdf";

const props = defineProps<{
  bytes: ArrayBuffer | null;
  name: string;
}>();

const emit = defineEmits<{
  (e: "ready", payload: { pages: PdfFillPageBox[]; pageCount: number; openMs: number }): void;
  (e: "failed", error: PdfFillError): void;
  (e: "selection", payload: TextSelectionPayload | null): void;
  (e: "page-change", payload: { currentPage: number; totalPages: number }): void;
  (e: "zoom-change", payload: { zoomLevel: number | string; currentZoomLevel: number }): void;
  (e: "background-pointerdown", payload: { page: number }): void;
}>();

const plugins = [
  createPluginRegistration(DocumentManagerPluginPackage),
  createPluginRegistration(ViewportPluginPackage, { viewportGap: 16 }),
  createPluginRegistration(ScrollPluginPackage),
  createPluginRegistration(RenderPluginPackage, { defaultImageType: "image/png" }),
  createPluginRegistration(ZoomPluginPackage, { defaultZoomLevel: "fit-width" as never }),
  createPluginRegistration(InteractionManagerPluginPackage),
  createPluginRegistration(SelectionPluginPackage),
];

// 自托管 WASM：必须传绝对 URL（Worker 内无法 fetch 根相对路径）；禁止字体 CDN 回退
const { engine, isLoading, error } = usePdfiumEngine({
  wasmUrl: new URL(pdfiumWasmUrl, window.location.href).href,
  worker: true,
  fontFallback: null,
});

const engineErrorText = computed(() => {
  if (!error.value) return "";
  return error.value instanceof Error ? error.value.message : String(error.value);
});

watch(
  engineErrorText,
  (msg) => {
    if (msg) emit("failed", new PdfFillError("RENDER_FAILED", `PDF 引擎加载失败：${msg}`));
  },
  { immediate: true },
);

const sessionRef = ref<InstanceType<typeof PdfViewerSession> | null>(null);

function scrollToPage(n: number) {
  sessionRef.value?.scrollToPage(n);
}
function prevPage() {
  sessionRef.value?.prevPage();
}
function nextPage() {
  sessionRef.value?.nextPage();
}
function zoomIn() {
  sessionRef.value?.zoomIn();
}
function zoomOut() {
  sessionRef.value?.zoomOut();
}
function fitWidth() {
  sessionRef.value?.fitWidth();
}
function fitPage() {
  sessionRef.value?.fitPage();
}
function renderPagePng(
  pageIndex: number,
  options: { scaleFactor: number; rotation: number; imageType: "image/png" },
): Promise<Blob> {
  if (!sessionRef.value) return Promise.reject(new Error("查看器尚未就绪"));
  return sessionRef.value.renderPagePng(pageIndex, options);
}
function getState() {
  return (
    sessionRef.value?.getState() ?? {
      currentPage: 1,
      totalPages: 0,
      zoomLevel: "fit-width",
      currentZoomLevel: 1,
    }
  );
}

defineExpose({ scrollToPage, prevPage, nextPage, zoomIn, zoomOut, fitWidth, fitPage, renderPagePng, getState });
</script>

<template>
  <div class="pdf-viewer-root">
    <div v-if="isLoading" class="pdf-viewer-state">PDF 引擎加载中…</div>
    <div v-else-if="engineErrorText" class="pdf-viewer-state error">
      PDF 引擎加载失败：{{ engineErrorText }}
    </div>
    <EmbedPDF
      v-else-if="engine"
      :engine="engine"
      :plugins="plugins"
      :config="{ logger: undefined }"
    >
      <PdfViewerSession
        ref="sessionRef"
        :bytes="props.bytes"
        :name="props.name"
        @ready="emit('ready', $event)"
        @failed="emit('failed', $event)"
        @selection="emit('selection', $event)"
        @page-change="emit('page-change', $event)"
        @zoom-change="emit('zoom-change', $event)"
        @background-pointerdown="emit('background-pointerdown', $event)"
      >
        <template #page-overlay="slotProps">
          <slot name="page-overlay" v-bind="slotProps" />
        </template>
      </PdfViewerSession>
    </EmbedPDF>
  </div>
</template>

<style scoped>
.pdf-viewer-root {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  background: #e5e7eb;
}
.pdf-viewer-state {
  margin: auto;
  color: #4b5563;
  font-size: 14px;
  padding: 24px;
  text-align: center;
}
.pdf-viewer-state.error {
  color: #b91c1c;
}
</style>
