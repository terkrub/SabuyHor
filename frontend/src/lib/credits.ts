import { api } from './api'

export type CreditTxType = 'topup' | 'charge' | 'refund' | 'bonus'

export type CreditTransaction = {
  id: string
  userId: string
  type: CreditTxType
  amount: number
  balanceAfter: number
  reason?: string
  createdAt: string
}

export type TopupPackage = {
  amount: number // THB paid
  bonusPct: number // % bonus credits
  credits: number // total credits received
}

export type TopupOptions = {
  packages: TopupPackage[]
  receivingPromptPayId: string
  receivingName: string
  receivingQrDataUrl?: string
  /** False when EasySlip or the receiving account isn't configured yet. */
  available: boolean
}

export type TopupResult = {
  credits: number // new balance
  added: number // credits granted (base + bonus)
  amount: number // THB paid
  bonus: number // bonus credits
}

export const credits = {
  async balance() {
    const data = await api<{ credits: number }>('/credits')
    return data.credits
  },
  async topupOptions() {
    return api<TopupOptions>('/credits/topup-options')
  },
  async submitTopupSlip(amount: number, imageDataUrl: string) {
    return api<TopupResult>('/credits/topup-slip', {
      method: 'POST',
      body: JSON.stringify({ amount, imageDataUrl }),
    })
  },
  async history(limit = 50) {
    const data = await api<{ items: CreditTransaction[] }>(
      `/credits/transactions?limit=${limit}`,
    )
    return data.items ?? []
  },
  async topup(amount: number, reason?: string) {
    const data = await api<{ credits: number }>('/credits/topup', {
      method: 'POST',
      body: JSON.stringify({ amount, reason }),
    })
    return data.credits
  },
}
