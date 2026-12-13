import { api } from '@/api/http'
import type { FontAsset, FontMetaInput, FontUploadTicket, ListResponse } from '@/types'

export interface FontListParams {
  q?: string
  status?: string
}

export function listFonts(params: FontListParams = {}) {
  const query = new URLSearchParams()
  if (params.q) query.set('q', params.q)
  if (params.status) query.set('status', params.status)
  const suffix = query.toString()
  return api<ListResponse<FontAsset>>(`/fonts${suffix ? `?${suffix}` : ''}`)
}

export function getFont(id: string) {
  return api<FontAsset>(`/fonts/${encodeURIComponent(id)}`)
}

export function createFont(input: FontMetaInput) {
  return api<FontAsset>('/fonts', { method: 'POST', body: JSON.stringify(input) })
}

export function updateFont(id: string, input: FontMetaInput) {
  return api<FontAsset>(`/fonts/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(input),
  })
}

export interface RequestUploadInput {
  kind: 'font' | 'preview'
  filename: string
  size: number
  sha256: string
}

export function requestFontUpload(id: string, input: RequestUploadInput) {
  return api<FontUploadTicket>(`/fonts/${encodeURIComponent(id)}/uploads`, {
    method: 'POST',
    body: JSON.stringify(input),
  })
}

export interface CompleteUploadInput {
  kind: 'font' | 'preview'
  key: string
  size: number
  sha256: string
}

export function completeFontUpload(id: string, input: CompleteUploadInput) {
  return api<FontAsset>(`/fonts/${encodeURIComponent(id)}/uploads/complete`, {
    method: 'POST',
    body: JSON.stringify(input),
  })
}

export function publishFont(id: string) {
  return api<FontAsset>(`/fonts/${encodeURIComponent(id)}/publish`, { method: 'POST' })
}

export function unpublishFont(id: string) {
  return api<FontAsset>(`/fonts/${encodeURIComponent(id)}/unpublish`, { method: 'POST' })
}

export function deleteFont(id: string) {
  return api<{ ok: boolean }>(`/fonts/${encodeURIComponent(id)}`, { method: 'DELETE' })
}
