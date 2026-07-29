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
  /** Final-period utility charges (water/electric) from the handover meter reading. */
  lines: GeneratedBillLine[]
  subtotal: number
  deductionLines: DeductionLine[]
  deductionTotal: number
  /** max(0, deposit − final charges − deductions) — money returned to the tenant. */
  refundAmount: number
  /** max(0, final charges + deductions − deposit) — extra the tenant still owes. */
  dueAmount: number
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
  /** Handover readings keyed to the monthly template's meter items. */
  meterReadings?: MeterReading[]
  itemOverrides?: ItemOverride[]
  deductions: DeductionLine[]
  note?: string
}

export type MoveOutPrefillReading = {
  itemId: string
  /** The newest saved reading for the room — the settlement's baseline. */
  before: number
}

export const moveOutBillsApi = {
  /**
   * Baseline meter readings for the settlement: always the NEWEST SAVED
   * reading per utility, whether it was written by a monthly bill, a move-in
   * bill, or the save-without-billing walk-the-building flow.
   */
  async prefill(apartmentId: string, roomId: string): Promise<MoveOutPrefillReading[]> {
    const res = await api<{ readings: MoveOutPrefillReading[]; source: string }>(
      `/apartments/${apartmentId}/move-out-bills/prefill?roomId=${encodeURIComponent(roomId)}`,
    )
    return res.readings ?? []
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
}
