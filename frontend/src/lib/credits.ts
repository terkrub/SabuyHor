import { api } from './api'

export type CreditTxType = 'topup' | 'charge' | 'refund' | 'bonus' | 'expire'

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

/** Admin-configurable per-action credit charges (from service_config). */
export type ServiceRates = {
  billCharge: number // credits to create one room-month bill
  lineSendCharge: number // credits to send a bill via LINE
  lineSendVerifiedCharge: number // …when slip auto-verify is on for the apartment
}

export const credits = {
  async rates() {
    return api<ServiceRates>('/credits/rates')
  },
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
}
