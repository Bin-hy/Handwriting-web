export class ApiError extends Error {
  code: string
  status: number
  constructor(code: string, message: string, status: number) {
    super(message)
    this.code = code
    this.status = status
  }
}

let csrfToken = sessionStorage.getItem('csrf') || ''
let reauthToken = ''

const API_BASE = (import.meta.env.VITE_API_BASE || '/admin/api/v1').replace(/\/$/, '')

export function setCsrf(token: string) {
  csrfToken = token
  sessionStorage.setItem('csrf', token)
}

export function setReauth(token: string) {
  reauthToken = token
}

export function clearReauth() {
  reauthToken = ''
}

function buildHeaders(method: string, body: BodyInit | null | undefined) {
  const headers = new Headers()
  if (body && !(body instanceof FormData)) {
    headers.set('Content-Type', 'application/json')
  }
  if (method !== 'GET' && method !== 'HEAD' && csrfToken) {
    headers.set('X-CSRF-Token', csrfToken)
  }
  if (reauthToken) {
    headers.set('X-Reauth-Token', reauthToken)
  }
  return headers
}

async function parseError(res: Response) {
  try {
    const data = await res.json()
    return new ApiError(data.code || 'ERROR', data.message || res.statusText, res.status)
  } catch {
    return new ApiError('ERROR', res.statusText || '请求失败', res.status)
  }
}

export async function api<T>(path: string, options: RequestInit = {}): Promise<T> {
  const method = (options.method || 'GET').toUpperCase()
  const res = await fetch(`${API_BASE}${path}`, {
    ...options,
    method,
    headers: buildHeaders(method, options.body),
    credentials: 'include',
  })
  if (res.status === 401 && !path.startsWith('/auth/login')) {
    window.dispatchEvent(new CustomEvent('auth:logout'))
    throw await parseError(res)
  }
  if (!res.ok) {
    throw await parseError(res)
  }
  if (res.status === 204) {
    return undefined as T
  }
  return (await res.json()) as T
}

export async function download(path: string, filename: string) {
  const res = await fetch(`${API_BASE}${path}`, {
    method: 'POST',
    headers: buildHeaders('POST', null),
    credentials: 'include',
  })
  if (!res.ok) {
    throw await parseError(res)
  }
  const blob = await res.blob()
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

export function errorMessage(err: unknown) {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error) return err.message
  return '请求失败'
}
