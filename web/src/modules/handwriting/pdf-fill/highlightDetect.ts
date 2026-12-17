/**
 * 高亮建议识别（前端）：移植自 handwrite-sim core `doc_render.rs`
 * 的 is_highlight_pixel / classify_highlight_color / detect_highlight_boxes / merge_close_boxes，
 * 并追加防跨色合并守卫（避免相邻多色表格单元格被吞并，见 poc.md §6）。
 * 输入为固定 200 DPI 检测画布的像素数据（ImageData 形状），输出为显示归一化 PDF 点建议框。
 */
import { DETECT_DPI, pixelsRectToPdfRect } from "./coords";
import type { PdfFillRegion } from "./types";
import type { PdfFillSessionApi } from "./usePdfFillSession";

export interface HighlightBox {
  x: number;
  y: number;
  w: number;
  h: number;
  highlight: string;
}

export interface HighlightSuggestion extends HighlightBox {
  page: number;
  /** source 固定为 highlight */
  source: "highlight";
}

export interface PixelSource {
  width: number;
  height: number;
  data: Uint8ClampedArray | Uint8Array;
}

/** 判定像素是否属于高亮底色（与 Rust core 完全一致）。 */
export function isHighlightPixel(r: number, g: number, b: number): boolean {
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const diff = max - min;
  if (diff < 30) return false;
  if (max < 90) return false;
  return diff / max >= 0.2;
}

/** 高亮 RGB 平均色 → 标准颜色名（与 Rust core 完全一致）。 */
export function classifyHighlightColor(r: number, g: number, b: number): string {
  if (r > 160 && g > 160 && b < 140) return "yellow";
  if (g > 150 && b > 150 && r < 150) return "cyan";
  if (r > 180 && b > 140 && g < 170) {
    return g < 100 && b > 180 ? "magenta" : "pink";
  }
  if (g > r && g > b) return "green";
  if (b > r && b > g) return g > 140 ? "cyan" : "blue";
  if (r > g && r > b) return b > 100 ? "pink" : "red";
  return "yellow";
}

/** 原始连通域检测（未合并）。 */
export function detectRawHighlightBoxes(img: PixelSource): HighlightBox[] {
  const { width, height, data } = img;
  if (width <= 0 || height <= 0) return [];
  const visited = new Uint8Array(width * height);
  const boxes: HighlightBox[] = [];
  const queue = new Int32Array(width * height);

  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const start = y * width + x;
      if (visited[start]) continue;
      const sp = start * 4;
      const sr0 = data[sp];
      const sg0 = data[sp + 1];
      const sb0 = data[sp + 2];
      if (!isHighlightPixel(sr0, sg0, sb0)) continue;
      visited[start] = 1;
      let head = 0;
      let tail = 0;
      queue[tail++] = start;
      let minX = x;
      let maxX = x;
      let minY = y;
      let maxY = y;
      let count = 0;
      let sumR = sr0;
      let sumG = sg0;
      let sumB = sb0;
      while (head < tail) {
        const idx = queue[head++];
        const cx = idx % width;
        const cy = (idx - cx) / width;
        count++;
        if (cx < minX) minX = cx;
        if (cx > maxX) maxX = cx;
        if (cy < minY) minY = cy;
        if (cy > maxY) maxY = cy;
        for (let dy = -1; dy <= 1; dy++) {
          const ny = cy + dy;
          if (ny < 0 || ny >= height) continue;
          for (let dx = -1; dx <= 1; dx++) {
            if (dx === 0 && dy === 0) continue;
            const nx = cx + dx;
            if (nx < 0 || nx >= width) continue;
            const ni = ny * width + nx;
            if (visited[ni]) continue;
            const np = ni * 4;
            const r = data[np];
            const g = data[np + 1];
            const b = data[np + 2];
            if (!isHighlightPixel(r, g, b)) continue;
            visited[ni] = 1;
            queue[tail++] = ni;
            sumR += r;
            sumG += g;
            sumB += b;
          }
        }
      }
      const bw = maxX - minX + 1;
      const bh = maxY - minY + 1;
      if (bw >= 15 && bh >= 8 && count >= 30) {
        const highlight = classifyHighlightColor(
          Math.floor(sumR / count),
          Math.floor(sumG / count),
          Math.floor(sumB / count),
        );
        boxes.push({ x: minX, y: minY, w: bw, h: bh, highlight });
      }
    }
  }
  return boxes;
}

function intersects(a: HighlightBox, b: HighlightBox): boolean {
  return (
    a.x <= b.x + b.w - 1 &&
    b.x <= a.x + a.w - 1 &&
    a.y <= b.y + b.h - 1 &&
    b.y <= a.y + a.h - 1
  );
}

function shouldMergeBoxes(a: HighlightBox, b: HighlightBox): boolean {
  if (a.highlight !== b.highlight) return false;
  if (intersects(a, b)) return true;
  // 同行相邻：水平间隙 <= 20px，垂直重叠 >= 较小高度 40%
  const overlapY = Math.min(a.y + a.h - 1, b.y + b.h - 1) - Math.max(a.y, b.y) + 1;
  const minH = Math.min(a.h, b.h);
  if (overlapY > 0 && overlapY >= Math.floor((minH * 2) / 5)) {
    const gapX =
      a.x + a.w - 1 < b.x ? b.x - (a.x + a.w - 1) : a.x - (b.x + b.w - 1);
    if (gapX <= 20) return true;
  }
  // 多行段落垂直连续：水平重叠 >= 较小宽度 40%，垂直间隙 <= 较小高度 1.5 倍
  const overlapX = Math.min(a.x + a.w - 1, b.x + b.w - 1) - Math.max(a.x, b.x) + 1;
  const minW = Math.min(a.w, b.w);
  if (overlapX > 0 && overlapX >= Math.floor((minW * 2) / 5)) {
    const gapY =
      a.y + a.h - 1 < b.y ? b.y - (a.y + a.h - 1) : a.y - (b.y + b.h - 1);
    if (gapY <= Math.floor((minH * 3) / 2)) return true;
  }
  return false;
}

function unionBoxes(a: HighlightBox, b: HighlightBox): HighlightBox {
  const x = Math.min(a.x, b.x);
  const y = Math.min(a.y, b.y);
  return {
    x,
    y,
    w: Math.max(a.x + a.w, b.x + b.w) - x,
    h: Math.max(a.y + a.h, b.y + b.h) - y,
    highlight: a.highlight,
  };
}

/**
 * 合并相邻/重叠高亮框（迭代合并，直至稳定）。
 * 追加守卫：并集若与其它不同颜色的框相交，则不合并，避免跨色吞并。
 */
export function mergeCloseHighlightBoxes(boxes: HighlightBox[]): HighlightBox[] {
  if (boxes.length <= 1) return boxes.slice();
  let list = boxes.map((b) => ({ ...b }));
  let changed = true;
  while (changed) {
    changed = false;
    const next: HighlightBox[] = [];
    const merged = new Array<boolean>(list.length).fill(false);
    for (let i = 0; i < list.length; i++) {
      if (merged[i]) continue;
      let current = { ...list[i] };
      for (let j = i + 1; j < list.length; j++) {
        if (merged[j]) continue;
        if (!shouldMergeBoxes(current, list[j])) continue;
        const union = unionBoxes(current, list[j]);
        let blocked = false;
        for (let k = 0; k < list.length; k++) {
          if (k === i || k === j || merged[k]) continue;
          const other = list[k];
          if (other.highlight !== current.highlight && intersects(other, union)) {
            blocked = true;
            break;
          }
        }
        if (blocked) continue;
        current = union;
        merged[j] = true;
        changed = true;
      }
      next.push(current);
    }
    list = next;
  }
  return list;
}

/** 在检测画布像素数据上执行完整检测（像素坐标）。 */
export function detectHighlightBoxesPixels(img: PixelSource): HighlightBox[] {
  return mergeCloseHighlightBoxes(detectRawHighlightBoxes(img));
}

/**
 * 在 200 DPI 检测画布上检测高亮，输出显示归一化 PDF 点建议框。
 * 坐标换算：px × 72 / dpi。
 */
export function detectHighlightSuggestions(
  img: PixelSource,
  page: number,
  dpi: number = DETECT_DPI,
): HighlightSuggestion[] {
  return detectHighlightBoxesPixels(img).map((box) => {
    const pt = pixelsRectToPdfRect(box, dpi);
    return {
      page,
      x: Math.round(pt.x * 100) / 100,
      y: Math.round(pt.y * 100) / 100,
      w: Math.round(pt.w * 100) / 100,
      h: Math.round(pt.h * 100) / 100,
      highlight: box.highlight,
      source: "highlight" as const,
    };
  });
}

/**
 * 将某页建议框合并到会话：
 * - 先移除该页旧的 highlight 建议（不触碰手动/选择区域）；
 * - 再按颜色归并角色（session.addRegion 自动处理）追加新建议。
 * 返回新增的建议区域。
 */
export function applyHighlightSuggestions(
  session: PdfFillSessionApi,
  page: number,
  suggestions: HighlightSuggestion[],
): PdfFillRegion[] {
  const kept = session.regions.value.filter((r) => !(r.page === page && r.source === "highlight"));
  if (kept.length !== session.regions.value.length) session.regions.value = kept;
  return suggestions.map((s) =>
    session.addRegion({
      page: s.page,
      x: s.x,
      y: s.y,
      w: s.w,
      h: s.h,
      text: "",
      source: "highlight",
      highlight: s.highlight,
    }),
  );
}
