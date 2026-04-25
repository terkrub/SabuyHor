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

export const credits = {
  async balance() {
    const data = await api<{ credits: number }>('/credits')
    return data.credits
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
