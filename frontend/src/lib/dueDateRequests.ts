import { api } from './api'

export type DueDateRequestStatus = 'pending' | 'approved' | 'rejected' | 'cancelled'

export type DueDateChangeRequest = {
  id: string
  apartmentId: string
  roomId: string
  roomNumber: string
  tenantName: string
  tenantPhone?: string
  lineUserId: string
  source: string
  billId: string
  billNumber: string
  billMonth: number
  billYear: number
  currentDueDate: string
  requestedDate: string
  reason?: string
  status: DueDateRequestStatus
  ownerNote?: string
  decidedAt?: string
  createdAt: string
}

export type DueDateStatusFilter = 'pending' | 'approved' | 'rejected' | 'cancelled' | 'all'

export const dueDateRequestsApi = {
  async list(
    apartmentId: string,
    status?: DueDateStatusFilter,
  ): Promise<DueDateChangeRequest[]> {
    const q = status && status !== 'all' ? `?status=${status}` : ''
    const data = await api<{ items: DueDateChangeRequest[] }>(
      `/apartments/${apartmentId}/due-date-requests${q}`,
    )
    return data.items ?? []
  },

  /** Approve (rewrites the bill's due date) or reject; both notify the tenant. */
  decide(
    id: string,
    status: 'approved' | 'rejected',
    ownerNote?: string,
  ): Promise<{ request: DueDateChangeRequest }> {
    return api(`/due-date-requests/${id}/status`, {
      method: 'PATCH',
      body: JSON.stringify({ status, ownerNote: ownerNote ?? '' }),
    })
  },
}
