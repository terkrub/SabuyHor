import { api } from './api'

export type AdminMonthBucket = {
  year: number
  month: number
  toppedUp: number
  spent: number
  revenue: number
}

export type AdminTx = {
  id: string
  userId: string
  userName?: string
  userPhone?: string
  type: 'topup' | 'charge' | 'refund' | 'bonus' | 'expire'
  amount: number
  balanceAfter: number
  baht?: number
  reason?: string
  ref?: string
  createdAt: string
}

export type AdminOverview = {
  totalUsers: number
  newUsersThisMonth: number
  topupCreditsMonth: number
  revenueBahtMonth: number
  creditsSpentMonth: number
  monthly: AdminMonthBucket[]
  recentTopups: AdminTx[]
  topupConfigured: boolean
  generatedAt: string
}

export type AdminUser = {
  id: string
  fullName: string
  phone: string
  role: string
  /** Total spendable = paid + un-expired free. */
  credits: number
  paidCredits: number
  freeCredits: number
  /** Only present while there are un-expired free credits. */
  freeCreditsExpireAt?: string
  isAdmin: boolean
  createdAt: string
}

export type AdminUsersResponse = {
  users: AdminUser[]
  total: number
  page: number
  limit: number
}

export type AdminUserDetail = {
  user: AdminUser
  transactions: AdminTx[]
}

export type TopupPackage = { amount: number; bonusPct: number }

export type AdminConfig = {
  topup: {
    receivingPromptPayId: string
    receivingName: string
    receivingQrDataUrl?: string
    packages: TopupPackage[]
  }
  service: {
    billCharge: number
    lineSendCharge: number
    lineSendVerifiedCharge: number
    /** Sign-up bonus granted to a new account (the free wallet). */
    freeCredits: number
    /** Days the sign-up free credits stay valid (0 = never expires). */
    freeCreditsValidDays: number
  }
  slipVerifyOn: boolean
}

export const adminApi = {
  overview: () => api<AdminOverview>('/admin/overview'),

  users: (q: string, page: number, limit = 25) =>
    api<AdminUsersResponse>(
      `/admin/users?q=${encodeURIComponent(q)}&page=${page}&limit=${limit}`,
    ),

  user: (id: string) => api<AdminUserDetail>(`/admin/users/${id}`),

  adjustCredits: (id: string, amount: number, reason: string) =>
    api<{ credits: number }>(`/admin/users/${id}/credits`, {
      method: 'POST',
      body: JSON.stringify({ amount, reason }),
    }),

  config: () => api<AdminConfig>('/admin/config'),

  saveConfig: (payload: {
    topup: Omit<AdminConfig['topup'], never>
    service: AdminConfig['service']
  }) =>
    api<AdminConfig>('/admin/config', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
}

/** Credits a buyer receives for a package (1 THB = 1 credit + bonus). */
export function packageCredits(p: TopupPackage): number {
  return p.amount + Math.floor((p.amount * p.bonusPct) / 100)
}
