<script setup lang="ts">
import { onBeforeUnmount, onMounted, watch } from "vue";
import { useScroll } from "@embedpdf/plugin-scroll/vue";
import { Scroller } from "@embedpdf/plugin-scroll/vue";
import { useZoom } from "@embedpdf/plugin-zoom/vue";
import { useRenderCapability } from "@embedpdf/plugin-render/vue";
import { useDocumentState } from "@embedpdf/core/vue";
import { SelectionLayer, useSelectionCapability } from "@embedpdf/plugin-selection/vue";
import { Viewport } from "@embedpdf/plugin-viewport/vue";
import {
  GlobalPointerProvider,
  PagePointerProvider,
} from "@embedpdf/plugin-interaction-manager/vue";
import PdfPageCanvas from "./PdfPageCanvas.vue";
import type { PdfFillPageBox } from "./types";
import type { Rect } from "./coords";

export interface TextSelectionPayload {
  page: number;
  rect: Rect;
  text: string;
  segmentCount: number;
}

const props = defineProps<{
  documentId: string;
  pages: PdfFillPageBox[];
}>();

const emit = defineEmits<{
  (e: "selection", payload: TextSelectionPayload | null): void;
  (e: "page-change", payload: { currentPage: number; totalPages: number }): void;
  (e: "zoom-change", payload: { zoomLevel: number | string; currentZoomLevel: number }): void;
  (e: "background-pointerdown", payload: { page: number }): void;
}>();

const { provides: renderCap } = useRenderCapability();
const { provides: selectionCap } = useSelectionCapability();
const docState = useDocumentState(() => props.documentId);
const { state: scrollState, provides: scrollScope } = useScroll(() => props.documentId);
const { state: zoomState, provides: zoomScope } = useZoom(() => props.documentId);

let unsubSelection: (() => void) | null = null;
let selTimer: number | null = null;
let selToken = 0;

function effectiveRotation(pageIndex: number): number {
  const page = docState.value?.document?.pages.find((p) => p.index === pageIndex);
  return ((page?.rotation ?? 0) + (docState.value?.rotation ?? 0)) % 4;
}

function boxForPage(pageIndex: number): PdfFillPageBox {
  return (
    props.pages.find((p) => p.page === pageIndex) ?? {
      page: pageIndex,
      widthPt: 595,
      heightPt: 842,
      rotation: 0,
    }
  );
}

function refreshSelection() {
  const cap = selectionCap.value;
  if (!cap) return;
  const formatted = cap.getFormattedSelection(props.documentId) as Array<{
    pageIndex: number;
    rect: { origin: { x: number; y: number }; size: { width: number; height: number } };
    segmentRects?: unknown[];
  }>;
  if (!formatted || formatted.length === 0) {
    selToken++;
    emit("selection", null);
    return;
  }
  const first = formatted[0];
  const rect: Rect = {
    x: first.rect.origin.x,
    y: first.rect.origin.y,
    w: first.rect.size.width,
    h: first.rect.size.height,
  };
  const myToken = ++selToken;
  void cap
    .getSelectedText(props.documentId)
    .toPromise()
    .then((lines: string[]) => {
      if (myToken !== selToken) return;
      const text = lines.join("\n").trim();
      if (!text) {
        emit("selection", null);
        return;
      }
      emit("selection", {
        page: first.pageIndex,
        rect,
        text,
        segmentCount: formatted.length,
      });
    })
    .catch(() => {
      if (myToken === selToken) emit("selection", null);
    });
}

function onSelectionChange() {
  const cap = selectionCap.value;
  const formatted = cap?.getFormattedSelection(props.documentId) ?? [];
  if (!formatted.length) {
    if (selTimer !== null) window.clearTimeout(selTimer);
    selTimer = null;
    refreshSelection();
    return;
  }
  if (selTimer !== null) window.clearTimeout(selTimer);
  selTimer = window.setTimeout(() => {
    selTimer = null;
    refreshSelection();
  }, 180);
}

onMounted(() => {
  const cap = selectionCap.value;
  if (cap) {
    cap.enableForMode("pointerMode", { enableSelection: true }, props.documentId);
    unsubSelection = cap.onSelectionChange((evt: { documentId?: string }) => {
      if (evt.documentId === props.documentId) onSelectionChange();
    });
  }
});

onBeforeUnmount(() => {
  unsubSelection?.();
  if (selTimer !== null) window.clearTimeout(selTimer);
});

watch(
  () => [scrollState.value?.currentPage, scrollState.value?.totalPages] as const,
  ([currentPage, totalPages]) => {
    emit("page-change", { currentPage: currentPage ?? 1, totalPages: totalPages ?? 0 });
  },
  { immediate: true },
);

watch(
  () => [zoomState.value?.zoomLevel, zoomState.value?.currentZoomLevel] as const,
  ([zoomLevel, currentZoomLevel]) => {
    emit("zoom-change", {
      zoomLevel: zoomLevel ?? "fit-width",
      currentZoomLevel: currentZoomLevel ?? 1,
    });
  },
  { immediate: true },
);

function scrollToPage(pageNumber: number) {
  const total = scrollState.value?.totalPages ?? 0;
  const n = Math.min(Math.max(1, Math.round(pageNumber)), Math.max(1, total));
  scrollScope.value?.scrollToPage({ pageNumber: n, behavior: "auto" } as never);
}
function prevPage() {
  scrollScope.value?.scrollToPreviousPage();
}
function nextPage() {
  scrollScope.value?.scrollToNextPage();
}
function zoomIn() {
  zoomScope.value?.zoomIn();
}
function zoomOut() {
  zoomScope.value?.zoomOut();
}
function fitWidth() {
  zoomScope.value?.requestZoom("fit-width" as never);
}
function fitPage() {
  zoomScope.value?.requestZoom("fit-page" as never);
}
/** Ctrl/⌘ + 滚轮缩放（浏览器手势也可用）：走 EmbedPDF zoom 能力，保持锚点与滚动位置一致。 */
function onWheelZoom(ev: WheelEvent) {
  if (!ev.ctrlKey && !ev.metaKey) return;
  const cap = zoomScope.value;
  if (!cap) return;
  ev.preventDefault();
  // 缩放级别为比例值（1 = 100%），单次滚轮约 0.15 比例，避免跳变
  const delta = Math.max(-0.4, Math.min(0.4, -ev.deltaY * 0.0015));
  if (Math.abs(delta) < 0.01) return;
  cap.requestZoomBy(delta);
}

/** 用渲染内核输出指定页 PNG（供栅格化注册底图）。 */
function renderPagePng(
  pageIndex: number,
  options: { scaleFactor: number; rotation: number; imageType: "image/png" },
): Promise<Blob> {
  const cap = renderCap.value;
  if (!cap) return Promise.reject(new Error("渲染能力未就绪"));
  return cap
    .forDocument(props.documentId)
    .renderPage({ pageIndex, options: options as never })
    .toPromise() as Promise<Blob>;
}

function getState() {
  return {
    currentPage: scrollState.value?.currentPage ?? 1,
    totalPages: scrollState.value?.totalPages ?? 0,
    zoomLevel: zoomState.value?.zoomLevel ?? "fit-width",
    currentZoomLevel: zoomState.value?.currentZoomLevel ?? 1,
  };
}

defineExpose({
  scrollToPage,
  prevPage,
  nextPage,
  zoomIn,
  zoomOut,
  fitWidth,
  fitPage,
  renderPagePng,
  getState,
});
</script>

<template>
  <div class="pdf-stage" @wheel="onWheelZoom">
    <GlobalPointerProvider :document-id="documentId" class="pdf-global-pointer">
      <Viewport :document-id="documentId" class="pdf-viewport">
        <Scroller :document-id="documentId">
          <template #default="{ page }">
            <PagePointerProvider
              :document-id="documentId"
              :page-index="page.pageIndex"
              :rotation="effectiveRotation(page.pageIndex)"
              :style="{ width: `${page.rotatedWidth}px`, height: `${page.rotatedHeight}px` }"
            >
              <div
                class="pdf-page-box"
                @pointerdown="emit('background-pointerdown', { page: page.pageIndex })"
              >
                <PdfPageCanvas
                  :document-id="documentId"
                  :page-index="page.pageIndex"
                  :rotation="effectiveRotation(page.pageIndex)"
                />
                <SelectionLayer :document-id="documentId" :page-index="page.pageIndex" />
                <slot
                  name="page-overlay"
                  :page-index="page.pageIndex"
                  :page-box="boxForPage(page.pageIndex)"
                />
              </div>
            </PagePointerProvider>
          </template>
        </Scroller>
      </Viewport>
    </GlobalPointerProvider>
  </div>
</template>

<style scoped>
.pdf-stage {
  flex: 1;
  min-height: 0;
  background: #e5e7eb;
}
.pdf-global-pointer {
  height: 100%;
}
.pdf-viewport {
  height: 100%;
}
.pdf-page-box {
  position: relative;
  width: 100%;
  height: 100%;
  background: #fff;
  box-shadow: 0 1px 4px rgba(15, 23, 42, 0.18);
}
</style>
