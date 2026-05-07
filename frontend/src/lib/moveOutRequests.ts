// Tenant-initiated move-out requests captured by the LINE AI assistant.
// Owners review and approve/reject from the dashboard.

import { api } from './api'

export type MoveOutRequestStatus = 'pending' | 'approved' | 'rejected' | 'cancelled'

export type MoveOutRequest = {
  id: string
  ownerId: string
  apartmentId: string
  roomId: string
  roomNumber: string
  tenantName: string
  tenantPhone?: string
  lineUserId: string
  source: string // "line_ai" | "manual"
  /** Tenant-proposed move-out date in ISO YYYY-MM-DD (Gregorian). */
  requestedDate: string
  reason?: string
  status: MoveOutRequestStatus
  ownerNote?: string
  decidedAt?: string
  createdAt: string
  updatedAt: string
}

export type UpdateMoveOutRequestStatusInput = {
  status: 'approved' | 'rejected'
  ownerNote?: string
}

export const moveOutRequestsApi = {
  /** List requests for an apartment, optionally filtered by status. */
  async list(
    apartmentId: string,
    statusFilter?: MoveOutRequestStatus | 'all',
  ): Promise<MoveOutRequest[]> {
    const q = statusFilter && statusFilter !== 'all' ? `?status=${statusFilter}` : ''
    const res = await api<{ items: MoveOutRequest[] }>(
      `/apartments/${apartmentId}/move-out-requests${q}`,
    )
    return res.items ?? []
  },

  /** Approve or reject a single request. Approving syncs room.move_out_at. */
  async updateStatus(
    id: string,
    input: UpdateMoveOutRequestStatusInput,
  ): Promise<MoveOutRequest> {
    const res = await api<{ request: MoveOutRequest }>(
      `/move-out-requests/${id}/status`,
      { method: 'PATCH', body: JSON.stringify(input) },
    )
    return res.request
  },
}

/** Format an ISO date as Thai Buddhist (e.g. "5 มิ.ย. 2569"). */
export function formatThaiDate(iso?: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  const thaiShort = [
    'ม.ค.', 'ก.พ.', 'มี.ค.', 'เม.ย.', 'พ.ค.', 'มิ.ย.',
    'ก.ค.', 'ส.ค.', 'ก.ย.', 'ต.ค.', 'พ.ย.', 'ธ.ค.',
  ]
  return `${d.getDate()} ${thaiShort[d.getMonth()]} ${d.getFullYear() + 543}`
}
