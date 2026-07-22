// Move-out settlement bills ("บิลย้ายออก / คืนเงินประกัน").
//
// Creating one COMPLETES a move-out on the backend: the deposit settlement is
// recorded (deductions vs refund), then the room's tenant data is cleared and
// the old tenant's LINE binding is swept — the same semantics as the manual
// "ล้างข้อมูลผู้เช่า" flow, but with a durable financial record.

import { api } from './api'
import { type BillStatus } from './billTemplate'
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
  deductionLines: DeductionLine[]
  deductionTotal: number
  /** max(0, deposit − deductions) — money returned to the tenant. */
  refundAmount: number
  /** max(0, deductions − deposit) — extra the tenant still owes. */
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
  deductions: DeductionLine[]
  note?: string
}

export const moveOutBillsApi = {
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
