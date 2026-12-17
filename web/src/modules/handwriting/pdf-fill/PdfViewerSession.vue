<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from "vue";
import {
  useActiveDocument,
  useDocumentManagerCapability,
} from "@embedpdf/plugin-document-manager/vue";
import { useDocumentState } from "@embedpdf/core/vue";
import PdfViewerStage from "./PdfViewerStage.vue";
import type { TextSelectionPayload } from "./PdfViewerStage.vue";
import { makePageBox } from "./coords";
import type { PdfFillPageBox } from "./types";
import { PdfFillError, mapPdfOpenError } from "./pickPdf";

const DOC_ID = "pdf-fill-doc";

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

const { provides: dmCap } = useDocumentManagerCapability();
const { activeDocument } = useActiveDocument();
const docState = useDocumentState(() => DOC_ID);

const stageRef = ref<InstanceType<typeof PdfViewerStage> | null>(null);
const opening = ref(false);
const docReady = ref(false);
const pagesMeta = ref<PdfFillPageBox[]>([]);
let openSeq = 0;

async function openBytes(bytes: ArrayBuffer, name: string) {
  const cap = dmCap.value;
  if (!cap) return;
  const seq = ++openSeq;
  docReady.value = false;
  opening.value = true;
  const t0 = performance.now();
  try {
    if (cap.isDocumentOpen(DOC_ID)) {
      await cap.closeDocument(DOC_ID).toPromise().catch(() => undefined);
    }
    if (seq !== openSeq) return;
    const res = await cap
      .openDocumentBuffer({
        buffer: bytes.slice(0),
        name,
        documentId: DOC_ID,
        autoActivate: true,
      })
      .toPromise();
    await res.task.toPromise();
    if (seq !== openSeq) return;
    const doc: any = activeDocument.value?.document ?? (cap as any).getDocument?.(DOC_ID);
    const rawPages: any[] = doc?.pages ?? docState.value?.document?.pages ?? [];
    const docRotation = Number((docState.value as any)?.rotation ?? 0);
    const pages: PdfFillPageBox[] = rawPages.map((p, index) => {
      const width = Number(p?.size?.width ?? 595);
      const height = Number(p?.size?.height ?? 842);
      const rotQuarter = Number(p?.rotation ?? 0) + docRotation;
      return makePageBox(index, width, height, rotQuarter * 90);
    });
    if (pages.length === 0) throw new PdfFillError("CORRUPT");
    const ms = Math.round(performance.now() - t0);
    pagesMeta.value = pages;
    docReady.value = true;
    emit("ready", { pages, pageCount: pages.length, openMs: ms });
  } catch (err) {
    if (seq !== openSeq) return;
    emit("failed", mapPdfOpenError(err));
  } finally {
    if (seq === openSeq) opening.value = false;
  }
}

watch(
  [dmCap, () => props.bytes, () => props.name],
  ([cap, bytes, name]) => {
    if (cap && bytes && name) void openBytes(bytes, name);
  },
  { immediate: true },
);

onBeforeUnmount(() => {
  openSeq++;
  const cap = dmCap.value;
  if (cap && cap.isDocumentOpen(DOC_ID)) {
    void cap.closeDocument(DOC_ID).toPromise().catch(() => undefined);
  }
});

function scrollToPage(n: number) {
  stageRef.value?.scrollToPage(n);
}
function prevPage() {
  stageRef.value?.prevPage();
}
function nextPage() {
  stageRef.value?.nextPage();
}
function zoomIn() {
  stageRef.value?.zoomIn();
}
function zoomOut() {
  stageRef.value?.zoomOut();
}
function fitWidth() {
  stageRef.value?.fitWidth();
}
function fitPage() {
  stageRef.value?.fitPage();
}
function renderPagePng(
  pageIndex: number,
  options: { scaleFactor: number; rotation: number; imageType: "image/png" },
): Promise<Blob> {
  if (!stageRef.value) return Promise.reject(new Error("查看器尚未就绪"));
  return stageRef.value.renderPagePng(pageIndex, options);
}
function getState() {
  return stageRef.value?.getState() ?? { currentPage: 1, totalPages: 0, zoomLevel: "fit-width", currentZoomLevel: 1 };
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
  <div class="pdf-session">
    <div v-if="!docReady" class="pdf-session-state">
      {{ opening ? "正在打开 PDF…" : "等待打开 PDF" }}
    </div>
    <PdfViewerStage
      v-else
      ref="stageRef"
      :document-id="DOC_ID"
      :pages="pagesMeta"
      @selection="emit('selection', $event)"
      @page-change="emit('page-change', $event)"
      @zoom-change="emit('zoom-change', $event)"
      @background-pointerdown="emit('background-pointerdown', $event)"
    >
      <template #page-overlay="slotProps">
        <slot name="page-overlay" v-bind="slotProps" />
      </template>
    </PdfViewerStage>
  </div>
</template>

<style scoped>
.pdf-session {
  position: relative;
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
}
.pdf-session-state {
  margin: auto;
  color: #4b5563;
  font-size: 14px;
}
</style>
