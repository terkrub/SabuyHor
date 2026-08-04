import { authStorage } from './authStorage'

const API_BASE: string = (
  (import.meta as unknown as { env?: Record<string, string> }).env
    ?.VITE_API_BASE ?? '/api'
)

export type ApiError = {
  status: number
  code?: string
  message: string
}

export async function api<T>(
  path: string,
  init: RequestInit = {},
): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  const token = authStorage.getToken()
  if (token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${token}`)
  }

  const res = await fetch(`${API_BASE}${path}`, { ...init, headers })

  const isJson = res.headers
    .get('Content-Type')
    ?.toLowerCase()
    .includes('application/json')

  const data = isJson ? await res.json().catch(() => null) : null

  if (!res.ok) {
    const err: ApiError = {
      status: res.status,
      code: data?.code,
      message:
        data?.error ??
        data?.message ??
        (res.status === 0 ? 'เชื่อมต่อเซิร์ฟเวอร์ไม่ได้' : 'เกิดข้อผิดพลาด'),
    }
    throw err
  }

  return (data as T) ?? (undefined as unknown as T)
}

/** Fetch a binary endpoint (e.g. a stored slip image) with the bearer token
 *  and return it as a Blob. Use URL.createObjectURL on the result for <img>. */
/** Multipart upload — the browser sets the boundary Content-Type itself,
 *  so unlike api() this must NOT force application/json. */
export async function apiUpload<T>(path: string, form: FormData): Promise<T> {
  const headers = new Headers()
  const token = authStorage.getToken()
  if (token) headers.set('Authorization', `Bearer ${token}`)
  const res = await fetch(`${API_BASE}${path}`, { method: 'POST', body: form, headers })
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const err: ApiError = {
      status: res.status,
      code: data?.code,
      message: data?.error ?? data?.message ?? `HTTP ${res.status}`,
    }
    throw err
  }
  return data as T
}

export async function apiBlob(path: string): Promise<Blob> {
  const headers = new Headers()
  const token = authStorage.getToken()
  if (token) headers.set('Authorization', `Bearer ${token}`)
  const res = await fetch(`${API_BASE}${path}`, { headers })
  if (!res.ok) {
    const err: ApiError = { status: res.status, message: 'โหลดรูปภาพไม่สำเร็จ' }
    throw err
  }
  return res.blob()
}
