const DB_NAME = "handwrite-word-editor";
const DB_VERSION = 1;
const META_STORE = "documents";
const CONTENT_STORE = "contents";
const LAST_ACTIVE_KEY = "handwritesim_word_editor_last_active";

export interface WordDocumentMeta {
  id: string;
  name: string;
  createdAt: number;
  updatedAt: number;
  byteLength: number;
}

export interface WordDocumentRecord extends WordDocumentMeta {
  bytes: ArrayBuffer;
}

export type WordStorageErrorCode =
  | "unavailable"
  | "openFailed"
  | "readFailed"
  | "writeFailed"
  | "quota"
  | "unknown";

export class WordStorageError extends Error {
  readonly code: WordStorageErrorCode;

  constructor(code: WordStorageErrorCode, message: string) {
    super(message);
    this.name = "WordStorageError";
    this.code = code;
  }
}

function messageFor(code: WordStorageErrorCode): string {
  switch (code) {
    case "unavailable":
      return "当前浏览器环境不支持本地存储，无法保存文档";
    case "openFailed":
      return "打开本地文档库失败";
    case "readFailed":
      return "读取本地文档失败";
    case "writeFailed":
      return "保存本地文档失败";
    case "quota":
      return "本地存储空间不足，请清理浏览器存储后重试";
    case "unknown":
      return "本地存储操作失败";
  }
}

function toWordError(err: unknown, fallbackCode: WordStorageErrorCode): WordStorageError {
  if (err instanceof WordStorageError) return err;
  const name = typeof err === "object" && err !== null && "name" in err ? String((err as { name?: unknown }).name) : "";
  if (name === "QuotaExceededError") {
    return new WordStorageError("quota", messageFor("quota"));
  }
  return new WordStorageError(fallbackCode, messageFor(fallbackCode));
}

interface ContentRecord {
  id: string;
  bytes: ArrayBuffer;
}

let dbPromise: Promise<IDBDatabase> | null = null;

function openDatabase(): Promise<IDBDatabase> {
  if (dbPromise) return dbPromise;
  if (typeof indexedDB === "undefined") {
    return Promise.reject(new WordStorageError("unavailable", messageFor("unavailable")));
  }
  const promise = new Promise<IDBDatabase>((resolve, reject) => {
    let settled = false;
    let request: IDBOpenDBRequest;
    try {
      request = indexedDB.open(DB_NAME, DB_VERSION);
    } catch (err) {
      reject(toWordError(err, "openFailed"));
      return;
    }
    request.onupgradeneeded = () => {
      const db = request.result;
      if (!db.objectStoreNames.contains(META_STORE)) {
        db.createObjectStore(META_STORE, { keyPath: "id" });
      }
      if (!db.objectStoreNames.contains(CONTENT_STORE)) {
        db.createObjectStore(CONTENT_STORE, { keyPath: "id" });
      }
    };
    request.onsuccess = () => {
      const db = request.result;
      settled = true;
      db.onversionchange = () => {
        db.close();
        dbPromise = null;
      };
      db.onclose = () => {
        dbPromise = null;
      };
      resolve(db);
    };
    request.onerror = () => {
      if (settled) return;
      settled = true;
      reject(toWordError(request.error, "openFailed"));
    };
    request.onblocked = () => {
      if (settled) return;
      settled = true;
      reject(new WordStorageError("openFailed", "本地文档库被其他页面占用，请关闭其他标签页后重试"));
    };
  });
  dbPromise = promise;
  promise.catch(() => {
    if (dbPromise === promise) dbPromise = null;
  });
  return promise;
}

function requestToPromise<T>(
  request: IDBRequest<T>,
  fallbackCode: WordStorageErrorCode,
): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(toWordError(request.error, fallbackCode));
  });
}

function transactionDone(
  tx: IDBTransaction,
  fallbackCode: WordStorageErrorCode,
): Promise<void> {
  return new Promise<void>((resolve, reject) => {
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(toWordError(tx.error, fallbackCode));
    tx.onabort = () => reject(toWordError(tx.error, fallbackCode));
  });
}

async function runTransaction<T>(
  mode: IDBTransactionMode,
  storeNames: string[],
  fallbackCode: WordStorageErrorCode,
  work: (tx: IDBTransaction) => Promise<T>,
): Promise<T> {
  const db = await openDatabase();
  let tx: IDBTransaction;
  try {
    tx = db.transaction(storeNames, mode);
  } catch (err) {
    throw toWordError(err, fallbackCode === "readFailed" ? "readFailed" : "writeFailed");
  }
  try {
    const result = await work(tx);
    await transactionDone(tx, fallbackCode);
    return result;
  } catch (err) {
    try {
      tx.abort();
    } catch {
      // 事务已结束时忽略
    }
    throw toWordError(err, fallbackCode);
  }
}

function normalizeMeta(meta: WordDocumentMeta): WordDocumentMeta {
  return {
    id: meta.id,
    name: meta.name,
    createdAt: meta.createdAt,
    updatedAt: meta.updatedAt,
    byteLength: meta.byteLength,
  };
}

export function listWordDocuments(): Promise<WordDocumentMeta[]> {
  return runTransaction("readonly", [META_STORE], "readFailed", async (tx) => {
    const request = tx.objectStore(META_STORE).getAll() as IDBRequest<WordDocumentMeta[]>;
    const metas = await requestToPromise(request, "readFailed");
    return metas.map(normalizeMeta);
  });
}

export function getWordDocument(id: string): Promise<WordDocumentRecord | null> {
  return runTransaction("readonly", [META_STORE, CONTENT_STORE], "readFailed", async (tx) => {
    const metaRequest = tx.objectStore(META_STORE).get(id) as IDBRequest<WordDocumentMeta | undefined>;
    const contentRequest = tx.objectStore(CONTENT_STORE).get(id) as IDBRequest<ContentRecord | undefined>;
    const [meta, content] = await Promise.all([
      requestToPromise(metaRequest, "readFailed"),
      requestToPromise(contentRequest, "readFailed"),
    ]);
    if (!meta || !content) return null;
    return { ...normalizeMeta(meta), bytes: content.bytes };
  });
}

export function createWordDocument(input: {
  name: string;
  bytes: ArrayBuffer;
}): Promise<WordDocumentMeta> {
  return runTransaction("readwrite", [META_STORE, CONTENT_STORE], "writeFailed", async (tx) => {
    const now = Date.now();
    const meta: WordDocumentMeta = {
      id: crypto.randomUUID(),
      name: input.name,
      createdAt: now,
      updatedAt: now,
      byteLength: input.bytes.byteLength,
    };
    const content: ContentRecord = { id: meta.id, bytes: input.bytes };
    const metaRequest = tx.objectStore(META_STORE).put(meta);
    const contentRequest = tx.objectStore(CONTENT_STORE).put(content);
    await Promise.all([
      requestToPromise(metaRequest, "writeFailed"),
      requestToPromise(contentRequest, "writeFailed"),
    ]);
    return normalizeMeta(meta);
  });
}

export function saveWordDocument(id: string, bytes: ArrayBuffer): Promise<WordDocumentMeta> {
  return runTransaction("readwrite", [META_STORE, CONTENT_STORE], "writeFailed", async (tx) => {
    const metaStore = tx.objectStore(META_STORE);
    const existing = await requestToPromise(
      metaStore.get(id) as IDBRequest<WordDocumentMeta | undefined>,
      "writeFailed",
    );
    if (!existing) {
      throw new WordStorageError("writeFailed", "文档不存在，无法保存");
    }
    const updated: WordDocumentMeta = {
      ...normalizeMeta(existing),
      updatedAt: Date.now(),
      byteLength: bytes.byteLength,
    };
    const content: ContentRecord = { id, bytes };
    const contentRequest = tx.objectStore(CONTENT_STORE).put(content);
    const metaRequest = metaStore.put(updated);
    await Promise.all([
      requestToPromise(contentRequest, "writeFailed"),
      requestToPromise(metaRequest, "writeFailed"),
    ]);
    return normalizeMeta(updated);
  });
}

export function renameWordDocument(id: string, name: string): Promise<WordDocumentMeta> {
  return runTransaction("readwrite", [META_STORE], "writeFailed", async (tx) => {
    const store = tx.objectStore(META_STORE);
    const existing = await requestToPromise(
      store.get(id) as IDBRequest<WordDocumentMeta | undefined>,
      "writeFailed",
    );
    if (!existing) {
      throw new WordStorageError("writeFailed", "文档不存在，无法重命名");
    }
    const updated: WordDocumentMeta = {
      ...normalizeMeta(existing),
      name,
      updatedAt: Date.now(),
    };
    const request = store.put(updated);
    await requestToPromise(request, "writeFailed");
    return normalizeMeta(updated);
  });
}

export function deleteWordDocument(id: string): Promise<void> {
  return runTransaction("readwrite", [META_STORE, CONTENT_STORE], "writeFailed", async (tx) => {
    const metaRequest = tx.objectStore(META_STORE).delete(id);
    const contentRequest = tx.objectStore(CONTENT_STORE).delete(id);
    await Promise.all([
      requestToPromise(metaRequest, "writeFailed"),
      requestToPromise(contentRequest, "writeFailed"),
    ]);
  });
}

export function getLastActiveDocumentId(): string | null {
  try {
    return localStorage.getItem(LAST_ACTIVE_KEY);
  } catch {
    return null;
  }
}

export function setLastActiveDocumentId(id: string | null): void {
  try {
    if (id) localStorage.setItem(LAST_ACTIVE_KEY, id);
    else localStorage.removeItem(LAST_ACTIVE_KEY);
  } catch {
    // localStorage 不可用时静默降级
  }
}
