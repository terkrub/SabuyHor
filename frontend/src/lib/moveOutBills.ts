// Move-out settlement bills ("บิลย้ายออก / คืนเงินประกัน").
//
// Creating one COMPLETES a move-out on the backend: the deposit settlement is
// recorded (deductions vs refund), then the room's tenant data is cleared and
// the old tenant's LINE binding is swept — the same semantics as the manual
// "ล้างข้อมูลผู้เช่า" flow, but with a durable financial record.

import { api } from './api'
import {
  type BillStatus,
  type GeneratedBillLine,
  type ItemOverride,
  type MeterReading,
} from './billTemplate'
import { type DeductionLine, type MoveInBillTemplateSnapshot } from './moveInTemplate'

export type MoveOutBill = {
  id: string
  ownerId: string
  apartmentId: string
  roomId: string
  roomNumber: string
  tenantName: string
  tenantPhone?: string
  billDate: string
  billNumber: string
  moveInDate: string
  moveOutDate: string
  /** Deposit held at settlement time. */
  deposit: number
  /** Key/keycard deposit: count × per-key fee, returned with the deposit. */
  keyCount: number
  keyFee: number
  keyDeposit: number
  /** Owner-added return lines beyond the deposits (e.g. prepaid rent). */
  extraRefunds?: DeductionLine[]
  extraRefundTotal?: number
  /** Final-period utility charges (water/electric) from the handover meter reading. */
  lines: GeneratedBillLine[]
  subtotal: number
  deductionLines: DeductionLine[]
  deductionTotal: number
  /** max(0, deposits + extra refunds − final charges − deductions). */
  refundAmount: number
  /** The clamped inverse — what the tenant still owes. */
  dueAmount: number
  /** Tenant's LINE identity snapshotted at issuance (room link is swept). */
  lineUserId?: string
  status: BillStatus
  note?: string
  financeEntryId?: string
  templateSnapshot: MoveInBillTemplateSnapshot
  createdAt: string
  updatedAt: string
}

export type CreateMoveOutBillInput = {
  roomId: string
  billDate?: string
  moveOutDate?: string
  deposit: number
  keyCount?: number
  keyFee?: number
  /** Handover readings keyed to the monthly template's meter items. */
  meterReadings?: MeterReading[]
  itemOverrides?: ItemOverride[]
  deductions: DeductionLine[]
  /** Owner-added return lines (same row shape as deductions). */
  extraRefunds?: DeductionLine[]
  note?: string
}

export type MoveOutPrefill = {
  readings: MoveOutPrefillReading[]
  /** Per-key deposit fee from the apartment's most recent move-out bill. */
  keyFee: number
}

// ─── Server-side draft (auto-save) ──────────────────────────────────────────
// Saved to Mongo, not localStorage: iOS Safari kills tabs and evicts local
// storage, while a server draft survives and follows the owner across devices.

export type MoveOutDraftMeterLine = {
  itemId: string
  label: string
  before: number
  after?: number | null
  unitPrice: number
  minCharge?: number
  include: boolean
}

export type MoveOutDraft = {
  roomId: string
  moveOutDate?: string
  deposit: number
  keyCount: number
  keyFee: number
  meterLines: MoveOutDraftMeterLine[]
  deductions: DeductionLine[]
  extraRefunds: DeductionLine[]
  note?: string
  updatedAt?: string
}

export type MoveOutPrefillReading = {
  itemId: string
  /** The newest saved reading for the room — the settlement's baseline. */
  before: number
}

export const moveOutBillsApi = {
  /**
   * Settlement prefill: per-utility baseline = the NEWEST SAVED reading
   * (from a monthly bill, move-in bill, or save-without-billing meter save),
   * plus the apartment's going per-key deposit fee (last move-out's value).
   */
  async prefill(apartmentId: string, roomId: string): Promise<MoveOutPrefill> {
    const res = await api<{ readings: MoveOutPrefillReading[]; keyFee?: number; source: string }>(
      `/apartments/${apartmentId}/move-out-bills/prefill?roomId=${encodeURIComponent(roomId)}`,
    )
    return { readings: res.readings ?? [], keyFee: res.keyFee ?? 0 }
  },
  async create(apartmentId: string, input: CreateMoveOutBillInput): Promise<MoveOutBill> {
    const res = await api<{ bill: MoveOutBill }>(
      `/apartments/${apartmentId}/move-out-bills`,
      { method: 'POST', body: JSON.stringify(input) },
    )
    return res.bill
  },
  async list(apartmentId: string): Promise<MoveOutBill[]> {
    const res = await api<{ bills: MoveOutBill[] }>(
      `/apartments/${apartmentId}/move-out-bills`,
    )
    return res.bills ?? []
  },
  async updateStatus(id: string, status: BillStatus): Promise<MoveOutBill> {
    const res = await api<{ bill: MoveOutBill }>(
      `/move-out-bills/${id}/status`,
      { method: 'PATCH', body: JSON.stringify({ status }) },
    )
    return res.bill
  },
  async getDraft(apartmentId: string, roomId: string): Promise<MoveOutDraft | null> {
    const res = await api<{ draft: MoveOutDraft | null }>(
      `/apartments/${apartmentId}/move-out-bills/draft?roomId=${encodeURIComponent(roomId)}`,
    )
    return res.draft ?? null
  },
  async saveDraft(apartmentId: string, draft: MoveOutDraft): Promise<void> {
    await api(`/apartments/${apartmentId}/move-out-bills/draft`, {
      method: 'PUT',
      body: JSON.stringify(draft),
    })
  },
  async deleteDraft(apartmentId: string, roomId: string): Promise<void> {
    await api(`/apartments/${apartmentId}/move-out-bills/draft?roomId=${encodeURIComponent(roomId)}`, {
      method: 'DELETE',
    })
  },
}
