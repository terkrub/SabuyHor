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
