const DOCX_EXT = ".docx";

export function withDocxExt(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return "";
  return trimmed.toLowerCase().endsWith(DOCX_EXT) ? trimmed : `${trimmed}${DOCX_EXT}`;
}

function stripDocxExt(name: string): string {
  return name.toLowerCase().endsWith(DOCX_EXT) ? name.slice(0, -DOCX_EXT.length) : name;
}

export function uniqueDocumentName(raw: string, existingNames: readonly string[]): string {
  const normalized = withDocxExt(raw) || "未命名.docx";
  const taken = new Set(existingNames.map((name) => name.trim().toLowerCase()));
  if (!taken.has(normalized.toLowerCase())) return normalized;
  const base = stripDocxExt(normalized);
  for (let index = 2; ; index += 1) {
    const candidate = `${base} (${index}).docx`;
    if (!taken.has(candidate.toLowerCase())) return candidate;
  }
}

export function toPdfFileName(docName: string): string {
  const base = stripDocxExt(docName.trim()).trim();
  return `${base || "未命名"}.pdf`;
}

export function nextActiveIdAfterDelete(
  docs: readonly { id: string }[],
  deletedId: string,
): string | null {
  const index = docs.findIndex((doc) => doc.id === deletedId);
  if (index < 0) return null;
  return docs[index + 1]?.id ?? docs[index - 1]?.id ?? null;
}

export function toArrayBuffer(bytes: Uint8Array): ArrayBuffer {
  const copy = new Uint8Array(bytes.byteLength);
  copy.set(bytes);
  return copy.buffer;
}
