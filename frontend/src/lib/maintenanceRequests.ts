// Tenant-initiated maintenance / repair requests captured by the LINE AI
// assistant (with optional photos). Owners work the status here.

import { api, apiBlob } from './api'

export type MaintenanceStatus =
  | 'pending'
  | 'in_progress'
  | 'done'
  | 'rejected'
  | 'cancelled'

export type MaintenanceStatusFilter = MaintenanceStatus | 'all'

export type MaintenanceRequest = {
  id: string
  ownerId: string
  apartmentId: string
  roomId: string
  roomNumber: string
  tenantName: string
  tenantPhone?: string
  lineUserId: string
  source: string // "line_ai" | "manual"
  /** Short AI-inferred bucket (e.g. "ไฟฟ้า", "แอร์"). */
  category?: string
  description: string
  /** Number of attached photos (camera badge in the inbox). */
  imageCount: number
  status: MaintenanceStatus
  ownerNote?: string
  doneAt?: string
  createdAt: string
  updatedAt: string
}

export type MaintenanceImageMeta = {
  id: string
  mimeType: string
  createdAt: string
}

/** Owner transitions: in_progress, done, or rejected. */
export type UpdateMaintenanceStatusInput = {
  status: 'in_progress' | 'done' | 'rejected'
  ownerNote?: string
}

export const maintenanceRequestsApi = {
  async list(
    apartmentId: string,
    statusFilter?: MaintenanceStatusFilter,
  ): Promise<MaintenanceRequest[]> {
    const q =
      statusFilter && statusFilter !== 'all' ? `?status=${statusFilter}` : ''
    const res = await api<{ items: MaintenanceRequest[] }>(
      `/apartments/${apartmentId}/maintenance-requests${q}`,
    )
    return res.items ?? []
  },

  async updateStatus(
    id: string,
    input: UpdateMaintenanceStatusInput,
  ): Promise<MaintenanceRequest> {
    const res = await api<{ request: MaintenanceRequest }>(
      `/maintenance-requests/${id}/status`,
      { method: 'PATCH', body: JSON.stringify(input) },
    )
    return res.request
  },

  /** List a request's photo metadata (ids); fetch bytes via fetchImage. */
  async listImages(id: string): Promise<MaintenanceImageMeta[]> {
    const res = await api<{ images: MaintenanceImageMeta[] }>(
      `/maintenance-requests/${id}/images`,
    )
    return res.images ?? []
  },

  /** Fetch a single photo as a Blob (bearer-authed) for an object URL. */
  fetchImage(requestId: string, attId: string): Promise<Blob> {
    return apiBlob(`/maintenance-requests/${requestId}/images/${attId}`)
  },
}
