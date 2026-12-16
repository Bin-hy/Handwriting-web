import type { AssetManifest } from "../../../generated";
import type { DocxImportOutput, UiParams, UiRegion } from "../types";

export interface RenderWarning {
  message: string;
  [key: string]: unknown;
}

export interface PreviewPage {
  url: string;
  width: number;
  height: number;
}

export interface PreviewResult {
  pages: PreviewPage[];
  warnings: RenderWarning[];
}

export type ExportStage = "queued" | "rendering" | "packaging" | "done" | "failed";

export interface ExportProgress {
  id: string;
  stage: ExportStage;
  percent: number;
  message?: string;
}

export interface ExportHandle {
  id: string;
  done: Promise<void>;
}

export interface ImportOptions {
  extractRegions: boolean;
  mode: "extract" | "keep";
}

export interface DocumentImportResult {
  pages: string[];
  regions: UiRegion[];
  docFontFamily?: string | null;
}

export interface ImportHandle {
  id: string;
  done: Promise<DocumentImportResult>;
}

export interface AssetFile {
  name: string;
  url: string;
  path?: string;
  bytes?: Uint8Array;
}

export interface LoadedPreset {
  name: string;
  path: string;
  params: UiParams;
}

export interface PlatformApi {
  listAssets(): Promise<AssetManifest>;
  renderPreview(params: UiParams): Promise<PreviewResult>;
  exportPdf(params: UiParams): Promise<ExportHandle>;
  exportPngZip(params: UiParams): Promise<ExportHandle>;
  importDocx(fontSize: number): Promise<DocxImportOutput | null>;
  importDocument(opts: ImportOptions): Promise<ImportHandle | null>;
  pickFont(): Promise<AssetFile | null>;
  pickBackground(): Promise<AssetFile | null>;
  loadPreset(): Promise<LoadedPreset | null>;
  savePreset(params: UiParams, name: string): Promise<boolean>;
  onExportProgress(cb: (progress: ExportProgress) => void): () => void;
}
