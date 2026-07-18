const TOKEN_KEY = 'sabaihor.token'
const USER_KEY = 'sabaihor.user'

export type StoredUser = {
  id: string
  fullName: string
  /** Account identity, canonical E.164 ("+66XXXXXXXXX"). */
  phone: string
  role: string
  /** Total spendable balance = paidCredits + un-expired freeCredits. */
  credits: number
  /** Credits bought via top-up (never expire). */
  paidCredits?: number
  /** Sign-up bonus credits still valid (0 once expired). */
  freeCredits?: number
  /** ISO date the free credits expire — only present while some remain. */
  freeCreditsExpireAt?: string
  /** True when this account is in the platform ADMIN_EMAILS allowlist —
   *  reveals the /admin back-office. */
  isAdmin?: boolean
}

export const authStorage = {
  getToken(): string | null {
    try {
      return localStorage.getItem(TOKEN_KEY)
    } catch {
      return null
    }
  },
  setToken(token: string) {
    try {
      localStorage.setItem(TOKEN_KEY, token)
    } catch {
      /* ignore */
    }
  },
  getUser(): StoredUser | null {
    try {
      const raw = localStorage.getItem(USER_KEY)
      return raw ? (JSON.parse(raw) as StoredUser) : null
    } catch {
      return null
    }
  },
  setUser(user: StoredUser) {
    try {
      localStorage.setItem(USER_KEY, JSON.stringify(user))
    } catch {
      /* ignore */
    }
  },
  clear() {
    try {
      localStorage.removeItem(TOKEN_KEY)
      localStorage.removeItem(USER_KEY)
    } catch {
      /* ignore */
    }
  },
}
