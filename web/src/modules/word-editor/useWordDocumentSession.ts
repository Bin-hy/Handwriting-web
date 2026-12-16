import { computed, nextTick, ref, type ComputedRef, type Ref } from "vue";
import { blankDocumentBytes } from "@docx-editor.dev/core/editor";
import type { Editor } from "@docx-editor.dev/core/contracts/editor";
import { createAutosaveController, type AutosaveSnapshot, type SaveStatus } from "./autosave";
import {
  nextActiveIdAfterDelete,
  toArrayBuffer,
  uniqueDocumentName,
  withDocxExt,
} from "./documentRules";
import {
  createWordDocument,
  deleteWordDocument,
  getLastActiveDocumentId,
  getWordDocument,
  listWordDocuments,
  renameWordDocument,
  saveWordDocument,
  setLastActiveDocumentId,
  type WordDocumentMeta,
  type WordDocumentRecord,
} from "./storage";

export interface WordDocumentSession {
  documents: Ref<WordDocumentMeta[]>;
  activeId: Ref<string | null>;
  activeDocument: ComputedRef<WordDocumentMeta | null>;
  editorReady: Ref<boolean>;
  loadingDocument: Ref<boolean>;
  importing: Ref<boolean>;
  saveStatus: Ref<SaveStatus>;
  storageError: Ref<string | null>;

  attachEditor(editor: Editor): void;
  onEditorChange(change: { source?: string } | undefined): void;

  init(): Promise<void>;
  newBlankDocument(): Promise<void>;
  importDocxFile(file: File): Promise<void>;
  openDocument(id: string): Promise<void>;
  renameDocument(id: string, name: string): Promise<boolean>;
  deleteDocument(id: string): Promise<void>;
  downloadActive(): Promise<void>;
  flushSave(): Promise<void>;
  dispose(): void;
}

function errorText(err: unknown, fallback: string): string {
  if (err instanceof Error && err.message) return err.message;
  return fallback;
}

function sortDocuments(list: readonly WordDocumentMeta[]): WordDocumentMeta[] {
  return [...list].sort(
    (a, b) =>
      b.updatedAt - a.updatedAt ||
      b.createdAt - a.createdAt ||
      a.name.localeCompare(b.name),
  );
}

export function useWordDocumentSession(): WordDocumentSession {
  const documents = ref<WordDocumentMeta[]>([]);
  const activeId = ref<string | null>(null);
  const activeDocument = computed<WordDocumentMeta | null>(
    () => documents.value.find((doc) => doc.id === activeId.value) ?? null,
  );
  const editorReady = ref(false);
  const loadingDocument = ref(false);
  const importing = ref(false);
  const storageError = ref<string | null>(null);

  let editor: Editor | null = null;
  let activeBytes: ArrayBuffer | null = null;
  let pendingInitialLoad: WordDocumentRecord | null = null;
  let initPromise: Promise<void> | null = null;

  function reportError(err: unknown, prefix: string): void {
    storageError.value = `${prefix}：${errorText(err, "未知错误")}`;
  }

  function updateDocumentMeta(meta: WordDocumentMeta): void {
    const index = documents.value.findIndex((doc) => doc.id === meta.id);
    if (index < 0) return;
    const next = documents.value.slice();
    next[index] = meta;
    documents.value = next;
  }

  const autosave = createAutosaveController({
    getSnapshot: async (): Promise<AutosaveSnapshot | null> => {
      const currentEditor = editor;
      const id = activeId.value;
      if (!currentEditor || !id) return null;
      const bytes = await currentEditor.save();
      return { docId: id, bytes };
    },
    writeSnapshot: async (snapshot: AutosaveSnapshot): Promise<void> => {
      try {
        const meta = await saveWordDocument(snapshot.docId, snapshot.bytes);
        if (snapshot.docId === activeId.value) activeBytes = snapshot.bytes;
        updateDocumentMeta(meta);
        if (storageError.value) storageError.value = null;
      } catch (err) {
        storageError.value = errorText(err, "保存本地文档失败");
        throw err;
      }
    },
  });
  const saveStatus = autosave.status;

  async function loadIntoEditor(bytes: ArrayBuffer): Promise<void> {
    const currentEditor = editor;
    if (!currentEditor) throw new Error("编辑器尚未就绪");
    loadingDocument.value = true;
    try {
      currentEditor.load(bytes);
      const snapshot = currentEditor.snapshot();
      if (snapshot.openFailure) {
        throw new Error(`无法打开文档（${snapshot.openFailure.reason}）`);
      }
      if (snapshot.parseError) {
        throw new Error("无法打开文档：文件解析失败");
      }
      await nextTick();
    } finally {
      loadingDocument.value = false;
    }
  }

  async function loadRecordIntoEditor(record: WordDocumentRecord): Promise<void> {
    const previousBytes = activeBytes;
    const previousId = activeId.value;
    try {
      await loadIntoEditor(record.bytes);
    } catch (err) {
      if (previousBytes && previousId) {
        try {
          await loadIntoEditor(previousBytes);
        } catch {
          // 回滚失败时保留错误提示
        }
      }
      throw err;
    }
    activeBytes = record.bytes;
    activeId.value = record.id;
    setLastActiveDocumentId(record.id);
  }

  function attachEditor(nextEditor: Editor): void {
    editor = nextEditor;
    editorReady.value = true;
    if (pendingInitialLoad) {
      const record = pendingInitialLoad;
      pendingInitialLoad = null;
      void loadIntoEditor(record.bytes).catch((err) => {
        reportError(err, "加载文档失败");
      });
    }
  }

  function onEditorChange(change: { source?: string } | undefined): void {
    if (loadingDocument.value) return;
    if (change?.source) return;
    if (!activeId.value) return;
    autosave.markDirty();
  }

  async function doInit(): Promise<void> {
    try {
      let metas = sortDocuments(await listWordDocuments());
      let targetId: string;
      if (metas.length > 0) {
        const lastId = getLastActiveDocumentId();
        targetId = lastId && metas.some((meta) => meta.id === lastId) ? lastId : metas[0].id;
      } else {
        const bytes = toArrayBuffer(blankDocumentBytes());
        const created = await createWordDocument({
          name: uniqueDocumentName("未命名.docx", []),
          bytes,
        });
        metas = [created];
        targetId = created.id;
      }

      documents.value = metas;
      activeId.value = targetId;
      setLastActiveDocumentId(targetId);

      const record = await getWordDocument(targetId);
      if (!record) {
        activeId.value = null;
        storageError.value = "读取本地文档内容失败：未找到文档数据";
        return;
      }
      activeBytes = record.bytes;
      if (editor) {
        try {
          await loadIntoEditor(record.bytes);
        } catch (err) {
          reportError(err, "加载文档失败");
        }
      } else {
        pendingInitialLoad = record;
      }
    } catch (err) {
      reportError(err, "读取本地文档库失败");
    }
  }

  function init(): Promise<void> {
    if (!initPromise) initPromise = doInit();
    return initPromise;
  }

  async function newBlankDocument(): Promise<void> {
    const bytes = toArrayBuffer(blankDocumentBytes());
    let meta: WordDocumentMeta;
    try {
      await autosave.flush();
      if (saveStatus.value.state === "error") return;
      const name = uniqueDocumentName(
        "未命名.docx",
        documents.value.map((doc) => doc.name),
      );
      meta = await createWordDocument({ name, bytes });
    } catch (err) {
      reportError(err, "新建空白文档失败");
      return;
    }

    autosave.invalidate();
    try {
      await loadIntoEditor(bytes);
    } catch (err) {
      try {
        await deleteWordDocument(meta.id);
      } catch {
        // 回滚删除失败时保留原始错误提示
      }
      if (activeBytes) {
        try {
          await loadIntoEditor(activeBytes);
        } catch {
          // 回滚失败时保留错误提示
        }
      }
      reportError(err, "新建空白文档失败");
      return;
    }

    activeBytes = bytes;
    activeId.value = meta.id;
    setLastActiveDocumentId(meta.id);
    documents.value = sortDocuments([...documents.value, meta]);
    storageError.value = null;
  }

  async function importDocxFile(file: File): Promise<void> {
    if (importing.value) return;
    importing.value = true;
    const previousBytes = activeBytes;
    let created: WordDocumentMeta | null = null;
    try {
      let bytes: ArrayBuffer;
      try {
        bytes = await file.arrayBuffer();
      } catch (err) {
        reportError(err, "读取导入文件失败");
        return;
      }

      await autosave.flush();
      if (saveStatus.value.state === "error") return;

      const rawName = file.name?.trim() || "未命名.docx";
      const name = uniqueDocumentName(
        rawName,
        documents.value.map((doc) => doc.name),
      );
      try {
        created = await createWordDocument({ name, bytes });
      } catch (err) {
        reportError(err, "导入 .docx 失败");
        return;
      }

      autosave.invalidate();
      try {
        await loadIntoEditor(bytes);
      } catch (err) {
        const failedId = created.id;
        created = null;
        try {
          await deleteWordDocument(failedId);
        } catch {
          // 回滚删除失败时保留原始错误提示
        }
        if (previousBytes) {
          try {
            await loadIntoEditor(previousBytes);
          } catch {
            // 回滚失败时保留错误提示
          }
        }
        reportError(err, "导入 .docx 失败");
        return;
      }

      const imported = created;
      created = null;
      activeBytes = bytes;
      activeId.value = imported.id;
      setLastActiveDocumentId(imported.id);
      documents.value = sortDocuments([...documents.value, imported]);
      storageError.value = null;
    } catch (err) {
      if (created) {
        const leftover = created;
        created = null;
        try {
          await deleteWordDocument(leftover.id);
        } catch {
          // 忽略回滚失败
        }
      }
      reportError(err, "导入 .docx 失败");
    } finally {
      importing.value = false;
    }
  }

  async function openDocument(id: string): Promise<void> {
    if (id === activeId.value) return;
    if (loadingDocument.value || importing.value) return;

    await autosave.flush();
    if (saveStatus.value.state === "error") return;

    autosave.invalidate();
    let record: WordDocumentRecord | null;
    try {
      record = await getWordDocument(id);
    } catch (err) {
      reportError(err, "打开文档失败");
      return;
    }
    if (!record) {
      storageError.value = "打开文档失败：未找到该本地文档";
      return;
    }

    try {
      await loadRecordIntoEditor(record);
    } catch (err) {
      reportError(err, "打开文档失败");
      return;
    }
    updateDocumentMeta({
      id: record.id,
      name: record.name,
      createdAt: record.createdAt,
      updatedAt: record.updatedAt,
      byteLength: record.byteLength,
    });
    storageError.value = null;
  }

  async function renameDocument(id: string, name: string): Promise<boolean> {
    const target = documents.value.find((doc) => doc.id === id);
    if (!target) return false;
    const normalized = withDocxExt(name);
    if (!normalized) return false;
    const duplicate = documents.value.some(
      (doc) => doc.id !== id && doc.name.trim().toLowerCase() === normalized.toLowerCase(),
    );
    if (duplicate) return false;
    if (normalized === target.name) return true;
    try {
      const updated = await renameWordDocument(id, normalized);
      documents.value = sortDocuments(
        documents.value.map((doc) => (doc.id === id ? updated : doc)),
      );
      return true;
    } catch (err) {
      reportError(err, "重命名失败");
      return false;
    }
  }

  async function deleteDocument(id: string): Promise<void> {
    if (!documents.value.some((doc) => doc.id === id)) return;
    const deletingActive = activeId.value === id;
    if (deletingActive) {
      autosave.invalidate();
      await autosave.flush();
    }

    const previousList = documents.value;
    try {
      await deleteWordDocument(id);
    } catch (err) {
      reportError(err, "删除文档失败");
      return;
    }

    const nextId = nextActiveIdAfterDelete(previousList, id);
    documents.value = previousList.filter((doc) => doc.id !== id);
    if (!deletingActive) return;

    activeId.value = null;
    activeBytes = null;
    setLastActiveDocumentId(null);
    if (!nextId) return;

    let record: WordDocumentRecord | null;
    try {
      record = await getWordDocument(nextId);
    } catch (err) {
      reportError(err, "打开相邻文档失败");
      return;
    }
    if (!record) {
      storageError.value = "打开相邻文档失败：未找到文档数据";
      return;
    }
    try {
      await loadRecordIntoEditor(record);
      storageError.value = null;
    } catch (err) {
      reportError(err, "打开相邻文档失败");
    }
  }

  async function downloadActive(): Promise<void> {
    const meta = activeDocument.value;
    const currentEditor = editor;
    if (!meta || !currentEditor) return;
    try {
      const bytes = await currentEditor.save();
      const blob = new Blob([bytes], {
        type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
      });
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = withDocxExt(meta.name);
      link.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      reportError(err, "下载 DOCX 失败");
    }
  }

  function flushSave(): Promise<void> {
    return autosave.flush();
  }

  function dispose(): void {
    autosave.invalidate();
    pendingInitialLoad = null;
    editor = null;
    editorReady.value = false;
  }

  return {
    documents,
    activeId,
    activeDocument,
    editorReady,
    loadingDocument,
    importing,
    saveStatus,
    storageError,
    attachEditor,
    onEditorChange,
    init,
    newBlankDocument,
    importDocxFile,
    openDocument,
    renameDocument,
    deleteDocument,
    downloadActive,
    flushSave,
    dispose,
  };
}
