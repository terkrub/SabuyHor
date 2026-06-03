// Owner-side slip-test API. Mirrors the SlipDryRunResult struct returned
// by the backend `/apartments/{id}/slip-test` endpoint — runs the full
// EasySlip → receiver-verify → bill-match pipeline against an uploaded
// image without persisting anything or marking bills paid.

import { api } from './api'

export type SlipParty = {
  bank: { id: string; name: string; short: string }
  account: {
    name: { th: string; en: string }
    bank: { type: string; account: string }
    proxy: { type: string; account: string }
  }
}

export type SlipDryRunMatchedBill = {
  id: string
  billNumber: string
  month: number
  year: number
  grandTotal: number
  status: string
}

export type SlipDryRunBillMatch = {
  roomChecked: boolean
  /** "single" | "cumulative" | "none" */
  strategy: string
  matchedBills: SlipDryRunMatchedBill[]
  unmatchedReason?: string
}

export type SlipDryRunResult = {
  qrFound: boolean
  qrPayload?: string

  easySlipOk: boolean
  easySlipCode?: string
  easySlipError?: string

  amount?: number
  transRef?: string
  date?: string
  sender?: SlipParty
  receiver?: SlipParty

  receiverVerification: {
    configured: boolean
    valid: boolean
    matched?: string
    reason: string
  }

  billMatch: SlipDryRunBillMatch
}

export type SlipTestInput = {
  imageDataUrl: string
  /** Optional — when omitted, bill matching is skipped. */
  roomId?: string
}

export const slipTestApi = {
  /** Run the verification dry-run for an uploaded slip image. */
  async test(apartmentId: string, input: SlipTestInput): Promise<SlipDryRunResult> {
    const res = await api<{ result: SlipDryRunResult }>(
      `/apartments/${apartmentId}/slip-test`,
      { method: 'POST', body: JSON.stringify(input) },
    )
    return res.result
  },
}
