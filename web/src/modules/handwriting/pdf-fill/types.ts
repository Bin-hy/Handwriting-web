/** PDF 填空编辑器（PDF Edit）会话类型。坐标真源：显示归一化 PDF 点（72 DPI，左上原点，y 向下，已应用页面旋转）。 */

/** 页面显示框：宽高为应用页面旋转后的显示尺寸（PDF 点）。 */
export interface PdfFillPageBox {
  /** 0 基页码 */
  page: number;
  widthPt: number;
  heightPt: number;
  /** 页面显示方向（已考虑页面自带 /Rotate） */
  rotation: 0 | 90 | 180 | 270;
}

/** 区域来源：手动框选 / 文本选择 / 高亮建议。 */
export type PdfFillRegionSource = "manual" | "selection" | "highlight";

export interface PdfFillRegion {
  id: string;
  /** 0 基页码 */
  page: number;
  /** PDF 点，显示归一化坐标 */
  x: number;
  y: number;
  w: number;
  h: number;
  text: string;
  /** 0=主手写体（未指定）；1=打印体；>=2 手写角色 */
  roleId: number;
  /** 区域字号（PDF 点） */
  fontSizePt: number;
  /** 可选行距（像素？PDF 点；缺省沿用全局） */
  lineSpacing?: number;
  source: PdfFillRegionSource;
  /** 建议来源色（yellow/green/cyan/...）；无高亮为 null */
  highlight?: string | null;
}

export interface PdfFillRoleDraft {
  /** >= 2 */
  roleId: number;
  /** 高亮颜色名（如 yellow）；无高亮为 null */
  highlight: string | null;
}

export interface PdfFillSession {
  fileName: string;
  /** PDF 原始字节：仅保留在当前页面内存，用于重开与重新栅格化 */
  fileBytes: ArrayBuffer;
  pageCount: number;
  pages: PdfFillPageBox[];
  /** 区域列表（PDF 点坐标），会话真源 */
  regions: PdfFillRegion[];
  /** 角色色映射草稿（roleId >= 2 的高亮角色） */
  roles: PdfFillRoleDraft[];
}

/** 会话内页对象（不含运行期字节），便于纯函数计算。 */
export type PdfFillPages = Pick<PdfFillSession, "pages">;

/** 重开编辑器时的回填数据（来自上次应用快照，区域为 PDF 点）。 */
export interface PdfFillRestoreInput {
  fileName: string;
  fileBytes: ArrayBuffer;
  pages: PdfFillPageBox[];
  regions: PdfFillRegion[];
  roles: PdfFillRoleDraft[];
}
