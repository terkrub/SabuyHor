import { api, apiBlob } from './api'

export type SlipReviewStatus =
  | 'verified_paid'
  /** Money was credited but didn't cover the bill in full — the bill stays open
   *  with a residual, so this needs an owner decision (chase or waive). */
  | 'partial_credit'
  | 'verified_unmatched'
  | 'verified_wrong_receiver'
  | 'failed_final'
  | 'manually_approved'
  | 'dismissed'
  /** Cleared out of the queue by the owner without judging the payment —
   *  they had already settled it by hand. The tenant is not notified. */
  | 'closed'
  | 'duplicate'

/** A room's pending bill, offered as an approve-picker option. Shape mirrors
 *  the backend's SlipDryRunMatchedBill. */
export type SlipPendingBill = {
  id: string
  billNumber: string
  month: number
  year: number
  grandTotal: number
  status: string
  penaltyAmount?: number
  expectedTotal?: number
}

export type SlipReviewItem = {
  id: string
  apartmentId: string
  roomId: string
  lineUserId: string
  status: SlipReviewStatus
  amount?: number
  transRef?: string
  receiverName?: string
  verifyReason?: string
  /** Surplus refundable to the tenant when the slip exceeded everything owed. */
  overpaidAmount?: number
  lastError?: string
  paidBillIds?: string[]
  decidedAt?: string
  decisionNote?: string
  createdAt: string
  hasImage: boolean
  roomNumber: string
  tenantName: string
  pendingBills: SlipPendingBill[]
}

export type SlipReviewFilter = 'pending' | 'resolved' | 'all'

export const slipReviewApi = {
  /** List slips needing review (or resolved) for an apartment. */
  async list(
    apartmentId: string,
    status: SlipReviewFilter = 'pending',
  ): Promise<SlipReviewItem[]> {
    const data = await api<{ items: SlipReviewItem[] }>(
      `/apartments/${apartmentId}/slip-reviews?status=${status}`,
    )
    return data.items ?? []
  },

  /** Fetch the stored slip image (auth-protected) as a Blob → object URL. */
  fetchImage(apartmentId: string, id: string): Promise<Blob> {
    return apiBlob(`/apartments/${apartmentId}/slip-reviews/${id}/image`)
  },

  /** Approve — mark the chosen bill(s) paid and notify the tenant. */
  approve(id: string, billIds: string[]): Promise<{ slip: SlipReviewItem }> {
    return api(`/slip-reviews/${id}/approve`, {
      method: 'POST',
      body: JSON.stringify({ billIds }),
    })
  },

  /** Reject — dismiss the slip (no bills touched) and notify the tenant. */
  reject(id: string, note?: string): Promise<{ slip: SlipReviewItem }> {
    return api(`/slip-reviews/${id}/reject`, {
      method: 'POST',
      body: JSON.stringify({ note: note ?? '' }),
    })
  },

  /** Close — clear an already-handled slip out of the queue. No bills are
   *  touched and, unlike reject, the tenant is NOT messaged: the payment was
   *  settled some other way, so telling them to re-send would be wrong. */
  close(id: string, note?: string): Promise<{ slip: SlipReviewItem }> {
    return api(`/slip-reviews/${id}/close`, {
      method: 'POST',
      body: JSON.stringify({ note: note ?? '' }),
    })
  },
}
