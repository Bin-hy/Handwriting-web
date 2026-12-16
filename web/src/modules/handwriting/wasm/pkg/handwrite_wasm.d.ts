/* tslint:disable */
/* eslint-disable */

export class Renderer {
    free(): void;
    [Symbol.dispose](): void;
    /**
     * 标定字体与底稿并解算布局，返回 `AutoFitOutput` JSON。
     * `options_json`：`{ textHasMixedWidth, miswriteRate }`。
     */
    auto_fit(font_uri: string, background_uri: string, options_json: string): string;
    clear_assets(): void;
    /**
     * 逐页渲染并组装 300 DPI PDF 字节；每页完成后回调 `on_progress(currentPage, totalPages)`。
     */
    export_pdf(params_json: string, seed: bigint, on_progress: Function): Uint8Array;
    constructor();
    /**
     * 页面总数（用于分页控件）。
     */
    page_count(params_json: string, seed: bigint): number;
    /**
     * 本地解析 docx 段落，返回 `DocxImportOutput` JSON。
     */
    parse_docx(bytes: Uint8Array | number[], font_size: number): string;
    /**
     * 注册资源字节：字体用 `asset://font/<id>`，背景用 `asset://image/<id>`。
     */
    put_asset(uri: string, bytes: Uint8Array | number[]): void;
    /**
     * 渲染单页，返回 PNG 字节。`page` 从 0 开始。
     */
    render_page(params_json: string, page: number, seed: bigint): Uint8Array;
    /**
     * 渲染所有页，返回 `{ pageCount, pages: [{ png: Uint8Array, width, height }] }`。
     */
    render_preview(params_json: string, seed: bigint): any;
}

export type InitInput = RequestInfo | URL | Response | BufferSource | WebAssembly.Module;

export interface InitOutput {
    readonly memory: WebAssembly.Memory;
    readonly __wbg_renderer_free: (a: number, b: number) => void;
    readonly renderer_auto_fit: (a: number, b: number, c: number, d: number, e: number, f: number, g: number, h: number) => void;
    readonly renderer_clear_assets: (a: number) => void;
    readonly renderer_export_pdf: (a: number, b: number, c: number, d: number, e: bigint, f: any) => void;
    readonly renderer_new: () => number;
    readonly renderer_page_count: (a: number, b: number, c: number, d: number, e: bigint) => void;
    readonly renderer_parse_docx: (a: number, b: number, c: number, d: number, e: number) => void;
    readonly renderer_put_asset: (a: number, b: number, c: number, d: number, e: number) => void;
    readonly renderer_render_page: (a: number, b: number, c: number, d: number, e: number, f: bigint) => void;
    readonly renderer_render_preview: (a: number, b: number, c: number, d: number, e: bigint) => void;
    readonly __wbindgen_export: (a: number, b: number) => number;
    readonly __wbindgen_export2: (a: number, b: number, c: number, d: number) => number;
    readonly __wbindgen_export3: (a: number, b: number, c: number) => void;
    readonly __wbindgen_export4: (a: number) => void;
    readonly __wbindgen_export5: () => number;
    readonly __wbindgen_externrefs: WebAssembly.Table;
    readonly __wbindgen_add_to_stack_pointer: (a: number) => number;
    readonly __wbindgen_export6: (a: number) => void;
    readonly __wbindgen_start: () => void;
}

export type SyncInitInput = BufferSource | WebAssembly.Module;

/**
 * Instantiates the given `module`, which can either be bytes or
 * a precompiled `WebAssembly.Module`.
 *
 * @param {{ module: SyncInitInput }} module - Passing `SyncInitInput` directly is deprecated.
 *
 * @returns {InitOutput}
 */
export function initSync(module: { module: SyncInitInput } | SyncInitInput): InitOutput;

/**
 * If `module_or_path` is {RequestInfo} or {URL}, makes a request and
 * for everything else, calls `WebAssembly.instantiate` directly.
 *
 * @param {{ module_or_path: InitInput | Promise<InitInput> }} module_or_path - Passing `InitInput` directly is deprecated.
 *
 * @returns {Promise<InitOutput>}
 */
export default function __wbg_init (module_or_path?: { module_or_path: InitInput | Promise<InitInput> } | InitInput | Promise<InitInput>): Promise<InitOutput>;
