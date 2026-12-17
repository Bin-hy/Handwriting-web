<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import type { PdfFillPageBox, PdfFillRegion } from "./types";
import { normalizeRegionRect, type Rect } from "./coords";

export type OverlayTool = "select" | "box";
type HandleDir = "nw" | "n" | "ne" | "e" | "se" | "s" | "sw" | "w";

const props = defineProps<{
  pageIndex: number;
  pageBox: PdfFillPageBox;
  regions: PdfFillRegion[];
  selectedId: string | null;
  tool: OverlayTool;
}>();

const emit = defineEmits<{
  (e: "create", rect: Rect): void;
  (e: "select", id: string | null): void;
  (e: "update", id: string, patch: Partial<Pick<PdfFillRegion, "x" | "y" | "w" | "h">>): void;
  (e: "delete", id: string): void;
  (e: "edit", id: string): void;
}>();

const rootEl = ref<HTMLDivElement | null>(null);
const HANDLES: HandleDir[] = ["nw", "n", "ne", "e", "se", "s", "sw", "w"];

interface MoveInteraction {
  kind: "move";
  id: string;
  startX: number;
  startY: number;
  initial: Rect;
  moved: boolean;
}
interface ResizeInteraction {
  kind: "resize";
  id: string;
  handle: HandleDir;
  startX: number;
  startY: number;
  initial: Rect;
  moved: boolean;
}
type Interaction = MoveInteraction | ResizeInteraction;

const interaction = ref<Interaction | null>(null);
const drawStart = ref<{ x: number; y: number } | null>(null);
const drawCurrent = ref<{ x: number; y: number } | null>(null);

function toPdfPoint(ev: PointerEvent): { x: number; y: number } {
  const el = rootEl.value;
  if (!el) return { x: 0, y: 0 };
  const r = el.getBoundingClientRect();
  if (r.width <= 0 || r.height <= 0) return { x: 0, y: 0 };
  return {
    x: ((ev.clientX - r.left) / r.width) * props.pageBox.widthPt,
    y: ((ev.clientY - r.top) / r.height) * props.pageBox.heightPt,
  };
}

function clampRect(rect: Rect): Rect {
  return normalizeRegionRect(rect, props.pageBox);
}

function rectFromPoints(a: { x: number; y: number }, b: { x: number; y: number }): Rect {
  return clampRect({ x: a.x, y: a.y, w: b.x - a.x, h: b.y - a.y });
}

/** 当前显示用矩形：拖拽/缩放中显示草稿，否则用 prop。 */
function displayRect(region: PdfFillRegion): Rect {
  const act = interaction.value;
  if (act && act.id === region.id) return computeInteractionRect(act, lastMove.value);
  return { x: region.x, y: region.y, w: region.w, h: region.h };
}

const lastMove = ref<{ x: number; y: number }>({ x: 0, y: 0 });

function computeInteractionRect(act: Interaction, ptr: { x: number; y: number }): Rect {
  const dx = ptr.x - act.startX;
  const dy = ptr.y - act.startY;
  const r0 = act.initial;
  if (act.kind === "move") {
    const x = Math.min(Math.max(0, r0.x + dx), Math.max(0, props.pageBox.widthPt - r0.w));
    const y = Math.min(Math.max(0, r0.y + dy), Math.max(0, props.pageBox.heightPt - r0.h));
    return { x, y, w: r0.w, h: r0.h };
  }
  let x = r0.x;
  let y = r0.y;
  let w = r0.w;
  let h = r0.h;
  if (act.handle.includes("e")) w = r0.w + dx;
  if (act.handle.includes("s")) h = r0.h + dy;
  if (act.handle.includes("w")) {
    x = r0.x + dx;
    w = r0.w - dx;
  }
  if (act.handle.includes("n")) {
    y = r0.y + dy;
    h = r0.h - dy;
  }
  // 负宽高归一并裁剪
  if (w < 0) {
    x += w;
    w = -w;
  }
  if (h < 0) {
    y += h;
    h = -h;
  }
  return clampRect({ x, y, w, h });
}

function rectStyle(rect: Rect) {
  const w = props.pageBox.widthPt || 1;
  const h = props.pageBox.heightPt || 1;
  return {
    left: `${(rect.x / w) * 100}%`,
    top: `${(rect.y / h) * 100}%`,
    width: `${(rect.w / w) * 100}%`,
    height: `${(rect.h / h) * 100}%`,
  };
}

const drawDraft = computed<Rect | null>(() => {
  if (!drawStart.value || !drawCurrent.value) return null;
  return rectFromPoints(drawStart.value, drawCurrent.value);
});

function onRegionPointerDown(ev: PointerEvent, region: PdfFillRegion) {
  if (ev.button !== 0) return;
  if (props.tool === "box") return;
  emit("select", region.id);
  interaction.value = {
    kind: "move",
    id: region.id,
    startX: toPdfPoint(ev).x,
    startY: toPdfPoint(ev).y,
    initial: { x: region.x, y: region.y, w: region.w, h: region.h },
    moved: false,
  };
  lastMove.value = { x: interaction.value.startX, y: interaction.value.startY };
  ev.preventDefault();
}

function onHandlePointerDown(ev: PointerEvent, region: PdfFillRegion, handle: HandleDir) {
  if (ev.button !== 0) return;
  const pt = toPdfPoint(ev);
  interaction.value = {
    kind: "resize",
    id: region.id,
    handle,
    startX: pt.x,
    startY: pt.y,
    initial: { x: region.x, y: region.y, w: region.w, h: region.h },
    moved: false,
  };
  lastMove.value = pt;
  ev.preventDefault();
  ev.stopPropagation();
}

function onDrawPointerDown(ev: PointerEvent) {
  if (props.tool !== "box" || ev.button !== 0) return;
  const pt = toPdfPoint(ev);
  drawStart.value = pt;
  drawCurrent.value = pt;
  emit("select", null);
  ev.preventDefault();
  ev.stopPropagation();
}

function onWindowPointerMove(ev: PointerEvent) {
  const pt = toPdfPoint(ev);
  if (interaction.value) {
    const act = interaction.value;
    lastMove.value = pt;
    if (Math.abs(pt.x - act.startX) > 0.5 || Math.abs(pt.y - act.startY) > 0.5) act.moved = true;
    return;
  }
  if (drawStart.value) {
    drawCurrent.value = pt;
  }
}

function onWindowPointerUp(ev: PointerEvent) {
  if (interaction.value) {
    const act = interaction.value;
    const finalRect = computeInteractionRect(act, toPdfPoint(ev));
    interaction.value = null;
    if (act.moved) emit("update", act.id, finalRect);
    emit("select", act.id);
    ev.preventDefault();
    return;
  }
  if (drawStart.value) {
    const start = drawStart.value;
    const end = toPdfPoint(ev);
    const rect = rectFromPoints(start, end);
    drawStart.value = null;
    drawCurrent.value = null;
    if (rect.w >= 4 && rect.h >= 4) emit("create", rect);
  }
}

function onWindowKeyDown(ev: KeyboardEvent) {
  if (ev.key === "Escape") {
    interaction.value = null;
    drawStart.value = null;
    drawCurrent.value = null;
  }
}

onMounted(() => {
  window.addEventListener("pointermove", onWindowPointerMove);
  window.addEventListener("pointerup", onWindowPointerUp);
  window.addEventListener("keydown", onWindowKeyDown);
});

onBeforeUnmount(() => {
  window.removeEventListener("pointermove", onWindowPointerMove);
  window.removeEventListener("pointerup", onWindowPointerUp);
  window.removeEventListener("keydown", onWindowKeyDown);
});

defineExpose({ emitDelete: (id: string) => emit("delete", id) });
</script>

<template>
  <div
    ref="rootEl"
    class="pdf-overlay"
    :class="[`tool-${tool}`]"
    @pointerdown="tool === 'select' && emit('select', null)"
  >
    <div
      v-for="region in regions"
      :key="region.id"
      class="pdf-region"
      :class="{
        selected: region.id === selectedId,
        suggestion: region.source === 'highlight',
        selection: region.source === 'selection',
        printed: region.roleId === 1,
      }"
      :style="rectStyle(displayRect(region))"
      :data-region-id="region.id"
      @pointerdown.stop="onRegionPointerDown($event, region)"
      @dblclick.stop="emit('edit', region.id)"
    >
      <span v-if="region.source === 'highlight'" class="region-badge">建议</span>
      <span v-else-if="region.source === 'selection'" class="region-badge">选字</span>
      <span v-if="region.text" class="region-text">{{ region.text }}</span>
    </div>

    <template v-for="region in regions.filter((r) => r.id === selectedId)" :key="`handles-${region.id}`">
      <div
        v-for="h in HANDLES"
        :key="h"
        class="pdf-handle"
        :class="`handle-${h}`"
        :style="rectStyle(displayRect(region))"
        @pointerdown.stop="onHandlePointerDown($event, region, h)"
      >
        <span :class="`grip grip-${h}`" />
      </div>
    </template>

    <div v-if="drawDraft" class="pdf-draft" :style="rectStyle(drawDraft)" />
    <div v-if="tool === 'box'" class="pdf-draw-layer" @pointerdown="onDrawPointerDown" />
  </div>
</template>

<style scoped>
.pdf-overlay {
  position: absolute;
  inset: 0;
  pointer-events: none;
  user-select: none;
  touch-action: none;
  z-index: 3;
}
.pdf-draw-layer {
  position: absolute;
  inset: 0;
  pointer-events: auto;
  cursor: crosshair;
  z-index: 5;
}
.pdf-region {
  position: absolute;
  box-sizing: border-box;
  border: 1.5px dashed #2563eb;
  background: rgba(37, 99, 235, 0.08);
  pointer-events: auto;
  cursor: move;
  z-index: 3;
}
.pdf-region.selection {
  border-color: #0891b2;
  background: rgba(8, 145, 178, 0.1);
}
.pdf-region.suggestion {
  border-color: #d97706;
  border-style: dotted;
  background: rgba(217, 119, 6, 0.08);
}
.pdf-region.printed {
  border-color: #64748b;
  background: rgba(100, 116, 139, 0.08);
}
.pdf-region.selected {
  border-style: solid;
  border-color: #dc2626;
  background: rgba(220, 38, 38, 0.1);
  box-shadow: 0 0 0 1px rgba(220, 38, 38, 0.35);
  z-index: 4;
}
.region-badge {
  position: absolute;
  left: 0;
  top: 0;
  transform: translateY(-100%);
  padding: 0 4px;
  font-size: 10px;
  line-height: 14px;
  color: #fff;
  background: #d97706;
  border-radius: 2px 2px 0 0;
  white-space: nowrap;
}
.pdf-region.selection .region-badge {
  background: #0891b2;
}
.region-text {
  position: absolute;
  left: 2px;
  top: 2px;
  font-size: 10px;
  line-height: 1.2;
  color: #1e293b;
  background: rgba(255, 255, 255, 0.75);
  padding: 0 2px;
  max-width: calc(100% - 4px);
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  pointer-events: none;
}
.pdf-handle {
  position: absolute;
  pointer-events: none;
  z-index: 6;
}
.grip {
  position: absolute;
  width: 10px;
  height: 10px;
  margin: -5px 0 0 -5px;
  background: #fff;
  border: 1.5px solid #dc2626;
  border-radius: 2px;
  pointer-events: auto;
  box-sizing: border-box;
}
.grip-nw { left: 0; top: 0; cursor: nwse-resize; }
.grip-n { left: 50%; top: 0; cursor: ns-resize; }
.grip-ne { left: 100%; top: 0; cursor: nesw-resize; }
.grip-e { left: 100%; top: 50%; cursor: ew-resize; }
.grip-se { left: 100%; top: 100%; cursor: nwse-resize; }
.grip-s { left: 50%; top: 100%; cursor: ns-resize; }
.grip-sw { left: 0; top: 100%; cursor: nesw-resize; }
.grip-w { left: 0; top: 50%; cursor: ew-resize; }
.pdf-draft {
  position: absolute;
  box-sizing: border-box;
  border: 1.5px dashed #dc2626;
  background: rgba(220, 38, 38, 0.08);
  pointer-events: none;
  z-index: 6;
}
</style>
