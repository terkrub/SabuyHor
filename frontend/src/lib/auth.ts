import { api } from './api'
import { authStorage, type StoredUser } from './authStorage'

type AuthResponse = {
  token: string
  user: StoredUser
}

/** Login with phone + password (no OTP). */
export async function login(phone: string, password: string) {
  const data = await api<AuthResponse>('/auth/login', {
    method: 'POST',
    body: JSON.stringify({ phone, password }),
  })
  authStorage.setToken(data.token)
  authStorage.setUser(data.user)
  return data.user
}

export type OtpRequestResult = {
  /** Canonical phone the OTP was sent to (E.164), echoed by the server. */
  phone?: string
  /** Seconds the OTP stays valid (for the countdown). */
  expiresIn: number
  message?: string
}

/** Step 1 of registration: validate + send an OTP. No account yet. */
export async function registerRequest(params: {
  fullName: string
  phone: string
  password: string
}) {
  return api<OtpRequestResult>('/auth/register/request', {
    method: 'POST',
    body: JSON.stringify(params),
  })
}

/** Step 2 of registration: confirm the OTP → creates the account + logs in. */
export async function registerVerify(params: { phone: string; code: string }) {
  const data = await api<AuthResponse>('/auth/register/verify', {
    method: 'POST',
    body: JSON.stringify(params),
  })
  authStorage.setToken(data.token)
  authStorage.setUser(data.user)
  return data.user
}

/** Forgot-password step 1: send a reset OTP. Response is generic (anti-enumeration). */
export async function passwordResetRequest(phone: string) {
  return api<OtpRequestResult>('/auth/password/request', {
    method: 'POST',
    body: JSON.stringify({ phone }),
  })
}

/** Forgot-password step 2: confirm OTP + set the new password. */
export async function passwordReset(params: {
  phone: string
  code: string
  newPassword: string
}) {
  return api<{ message: string }>('/auth/password/reset', {
    method: 'POST',
    body: JSON.stringify(params),
  })
}

export function logout() {
  authStorage.clear()
}

export function currentUser() {
  return authStorage.getUser()
}

// Refresh the cached profile from /auth/me so credits stay in sync.
export async function refreshProfile() {
  const user = await api<StoredUser>('/auth/me')
  authStorage.setUser(user)
  return user
}
