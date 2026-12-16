import type { AutoFitResult, DocxImportOutput, UiParams } from "../../types";

export interface WorkerPage {
  png: ArrayBuffer;
  width: number;
  height: number;
}

export type WorkerRequest =
  | { id: number; type: "putAsset"; uri: string; bytes: ArrayBuffer }
  | { id: number; type: "clearAssets" }
  | { id: number; type: "pageCount"; params: UiParams; seed: number }
  | { id: number; type: "renderPreview"; params: UiParams; seed: number }
  | { id: number; type: "renderPage"; params: UiParams; page: number; seed: number }
  | { id: number; type: "exportPdf"; params: UiParams; seed: number }
  | { id: number; type: "parseDocx"; bytes: ArrayBuffer; fontSize: number }
  | {
      id: number;
      type: "autoFit";
      fontUri: string;
      backgroundUri: string;
      options: { textHasMixedWidth: boolean; miswriteRate: number };
    };

export type WorkerResponse =
  | {
      id: number;
      ok: true;
      pageCount?: number;
      pages?: WorkerPage[];
      png?: ArrayBuffer;
      pdf?: ArrayBuffer;
      docx?: DocxImportOutput;
      autoFit?: AutoFitResult;
    }
  | { id: number; type: "progress"; current: number; total: number }
  | { id: number; ok: false; error: { code: string; message: string } };
