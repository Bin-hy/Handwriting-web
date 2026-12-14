const STORAGE_KEY = "hw.licenseKey";

const ERROR_TEXT: Record<string, string> = {
  MISSING_KEY: "请先输入授权码",
  INVALID_KEY: "授权码格式无效",
  KEY_NOT_FOUND: "授权码不存在，请检查后重试",
  KEY_REVOKED: "授权码已被撤销",
  KEY_EXPIRED: "授权码已过期",
  KEY_EXHAUSTED: "授权码次数已用尽",
  KEY_BUSY: "授权码正在使用中，请稍后重试",
  DAILY_EXPORT_LIMIT: "今日导出次数已达上限",
  DAILY_PAGE_LIMIT: "今日导出页数已达上限",
  PAGE_LIMIT: "页数超出限制",
  RATE_LIMITED: "请求过于频繁，请稍后再试",
  IDEMPOTENCY_CONFLICT: "重复请求冲突，请稍后重试",
  ASSETS_NOT_FOUND: "部分字体或底图资源已失效，请重新选择",
  INVALID_FORMAT: "导出格式不受支持",
  INVALID_PARAMS_FORMAT: "参数格式无效",
  FILE_TOO_LARGE: "文件超过大小限制",
  INVALID_FILE: "文件格式无效",
  UNSUPPORTED_TYPE: "仅支持 PDF 或 DOCX 文件",
  NOT_FOUND: "任务不存在或已过期",
  NOT_READY: "任务尚未完成",
  CONVERT_FAILED: "文档转换失败，请检查文件是否损坏",
  CONVERT_TIMEOUT: "文档转换超时，请稍后重试",
  TOO_MANY_PAGES: "文档页数超出限制",
  PDFIUM_UNAVAILABLE: "服务端 PDF 渲染组件不可用",
  RENDER_FAILED: "渲染失败，请稍后重试",
  INTERNAL: "服务暂时不可用，请稍后重试",
};

export function getLicenseKey(): string {
  try {
    return (localStorage.getItem(STORAGE_KEY) ?? "").trim();
  } catch {
    return "";
  }
}

export function setLicenseKey(key: string): void {
  try {
    localStorage.setItem(STORAGE_KEY, key.trim());
  } catch {
    // localStorage 不可用时仅本次会话生效
  }
}

export function clearLicenseKey(): void {
  try {
    localStorage.removeItem(STORAGE_KEY);
  } catch {
    // ignore
  }
}

export function licenseErrorText(code?: string | null, fallback?: string): string {
  if (code && ERROR_TEXT[code]) return ERROR_TEXT[code];
  return fallback || "导出失败，请稍后重试";
}
