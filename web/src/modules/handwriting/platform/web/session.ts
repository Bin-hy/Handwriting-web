let sessionReady: Promise<void> | null = null;

/** 首次访问建立匿名会话 Cookie，用于绑定上传/导入/导出任务。 */
export function ensureSession(): Promise<void> {
  if (!sessionReady) {
    sessionReady = fetch("/api/session", {
      method: "POST",
      credentials: "include",
    }).then((res) => {
      if (!res.ok) throw new Error(`建立会话失败：HTTP ${res.status}`);
    });
  }
  return sessionReady;
}
