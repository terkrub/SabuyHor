import { api } from './api'
import { authStorage, type StoredUser } from './authStorage'

type AuthResponse = {
  token: string
  user: StoredUser
}

export async function login(email: string, password: string) {
  const data = await api<AuthResponse>('/auth/login', {
    method: 'POST',
    body: JSON.stringify({ email, password }),
  })
  authStorage.setToken(data.token)
  authStorage.setUser(data.user)
  return data.user
}

export async function register(params: {
  fullName: string
  email: string
  password: string
}) {
  const data = await api<AuthResponse>('/auth/register', {
    method: 'POST',
    body: JSON.stringify(params),
  })
  authStorage.setToken(data.token)
  authStorage.setUser(data.user)
  return data.user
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
