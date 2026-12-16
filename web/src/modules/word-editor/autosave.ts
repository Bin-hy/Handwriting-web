import { ref, type Ref } from "vue";

export type SaveStatus =
  | { state: "idle" }
  | { state: "dirty" }
  | { state: "saving" }
  | { state: "saved"; at: number }
  | { state: "error"; message: string };

export interface AutosaveSnapshot {
  bytes: ArrayBuffer;
  docId: string;
}

export interface AutosaveController {
  readonly status: Ref<SaveStatus>;
  markDirty(): void;
  requestSave(): Promise<void>;
  flush(): Promise<void>;
  invalidate(): void;
}

export interface AutosaveOptions {
  getSnapshot: () => Promise<AutosaveSnapshot | null>;
  writeSnapshot: (snapshot: AutosaveSnapshot) => Promise<void>;
  debounceMs?: number;
}

function errorMessage(err: unknown): string {
  if (err instanceof Error && err.message) return err.message;
  return String(err);
}

export function createAutosaveController(options: AutosaveOptions): AutosaveController {
  const debounceMs = options.debounceMs ?? 600;
  const status = ref<SaveStatus>({ state: "idle" }) as Ref<SaveStatus>;

  let timer: ReturnType<typeof setTimeout> | null = null;
  let revision = 0;
  let savedRevision = 0;
  let generation = 0;
  let activeRun: Promise<void> | null = null;
  let queuedRun: Promise<void> | null = null;

  function clearTimer(): void {
    if (timer !== null) {
      clearTimeout(timer);
      timer = null;
    }
  }

  async function runLoop(): Promise<void> {
    while (revision > savedRevision) {
      const runGeneration = generation;
      const targetRevision = revision;
      status.value = { state: "saving" };

      let snapshot: AutosaveSnapshot | null;
      try {
        snapshot = await options.getSnapshot();
      } catch (err) {
        if (runGeneration === generation) {
          status.value = { state: "error", message: errorMessage(err) };
        }
        break;
      }
      if (runGeneration !== generation) continue;

      if (!snapshot) {
        savedRevision = targetRevision;
        if (revision === targetRevision && status.value.state === "saving") {
          status.value = { state: "idle" };
        }
        continue;
      }

      try {
        await options.writeSnapshot(snapshot);
      } catch (err) {
        if (runGeneration === generation) {
          status.value = { state: "error", message: errorMessage(err) };
        }
        break;
      }
      if (runGeneration !== generation) continue;

      savedRevision = targetRevision;
      if (revision === targetRevision) {
        status.value = { state: "saved", at: Date.now() };
      }
    }
  }

  function startRun(): Promise<void> {
    if (activeRun) {
      if (!queuedRun) {
        queuedRun = activeRun.then(() => {
          queuedRun = null;
          return startRun();
        });
      }
      return queuedRun;
    }
    activeRun = runLoop().finally(() => {
      activeRun = null;
    });
    return activeRun;
  }

  function markDirty(): void {
    revision += 1;
    status.value = { state: "dirty" };
    clearTimer();
    timer = setTimeout(() => {
      timer = null;
      void startRun();
    }, debounceMs);
  }

  function requestSave(): Promise<void> {
    clearTimer();
    return startRun();
  }

  async function flush(): Promise<void> {
    clearTimer();
    if (activeRun || revision > savedRevision) {
      await startRun();
    }
  }

  function invalidate(): void {
    generation += 1;
    clearTimer();
    savedRevision = revision;
    status.value = { state: "idle" };
  }

  return { status, markDirty, requestSave, flush, invalidate };
}
