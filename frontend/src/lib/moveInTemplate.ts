// Per-apartment move-in bill template + records ("บิลแรกเข้า").
//
// Reuses BillItem from billTemplate.ts so the line-level math (meter readings,
// quantity overrides, minimum charge) stays consistent with the monthly bill.
// Adds a parallel `deductionItems` list for the "หัก" section, plus support
// for linking back to a Reservation so the deposit auto-credits.

import { api } from './api'
import {
  type BillItem,
  type GeneratedBillLine,
  type MeterReading,
  type ItemOverride,
  type BillStatus,
} from './billTemplate'

export type MoveInTemplate = {
  title: string
  businessName: string
  address: string
  contactLine: string
  logoDataUrl: string
  /** Logo max-height (px) on the printed bill. 0 = use default 64. */
  logoSize: number
  bankAccountName: string
  bankAccountNumber: string
  bankName: string
  qrDataUrl: string
  qrCaption: string
  notice: string
  items: BillItem[]
  deductionItems: BillItem[]
}

const STORAGE_PREFIX = 'sabaihor.moveInTemplate.'

export const DEFAULT_MOVE_IN_TEMPLATE: MoveInTemplate = {
  title: 'บิลแรกเข้า',
  businessName: '',
  address: '',
  contactLine: '',
  logoDataUrl: '',
  logoSize: 64,
  bankAccountName: '',
  bankAccountNumber: '',
  bankName: '',
  qrDataUrl: '',
  qrCaption: '',
  notice: '',
  items: [
    { id: 'rent', label: 'ค่าเช่าห้อง', hasMeter: false, unitPrice: 3500, defaultQty: 1 },
    { id: 'deposit', label: 'เงินประกัน', hasMeter: false, unitPrice: 3500, defaultQty: 1 },
    { id: 'keycard', label: 'ค่าคีย์การ์ด', hasMeter: false, unitPrice: 150, defaultQty: 0 },
  ],
  deductionItems: [
    { id: 'reservation_credit', label: 'ค่าจองห้อง', hasMeter: false, unitPrice: 0, defaultQty: 1 },
  ],
}

function storageKey(apartmentId: string) {
  return `${STORAGE_PREFIX}${apartmentId}`
}

function mergeWithDefaults(
  partial: Partial<MoveInTemplate> | null | undefined,
  seed?: Partial<MoveInTemplate>,
): MoveInTemplate {
  return {
    ...DEFAULT_MOVE_IN_TEMPLATE,
    ...(seed ?? {}),
    ...(partial ?? {}),
    items:
      partial?.items && partial.items.length > 0
        ? partial.items.map((it) => ({ ...it, id: it.id || newMoveInItemId() }))
        : DEFAULT_MOVE_IN_TEMPLATE.items,
    deductionItems:
      partial?.deductionItems && partial.deductionItems.length > 0
        ? partial.deductionItems.map((it) => ({ ...it, id: it.id || newMoveInItemId() }))
        : DEFAULT_MOVE_IN_TEMPLATE.deductionItems,
  }
}

export function loadMoveInTemplate(
  apartmentId: string,
  seed?: Partial<MoveInTemplate>,
): MoveInTemplate {
  if (!apartmentId) return mergeWithDefaults(null, seed)
  try {
    const raw = window.localStorage.getItem(storageKey(apartmentId))
    if (raw) return mergeWithDefaults(JSON.parse(raw) as Partial<MoveInTemplate>, seed)
  } catch {
    /* fall through */
  }
  return mergeWithDefaults(null, seed)
}

export function saveMoveInTemplate(apartmentId: string, tpl: MoveInTemplate) {
  if (!apartmentId) return
  try {
    window.localStorage.setItem(storageKey(apartmentId), JSON.stringify(tpl))
  } catch {
    /* non-fatal */
  }
}

export function newMoveInItemId(): string {
  return Math.random().toString(36).slice(2, 9)
}

// ─── Backend types ──────────────────────────────────────────────────────────

type ServerMoveInTemplate = {
  id?: string
  ownerId?: string
  apartmentId?: string
  title: string
  businessName: string
  address: string
  contactLine: string
  logoDataUrl: string
  logoSize?: number
  bankAccountName: string
  bankAccountNumber: string
  bankName: string
  qrDataUrl: string
  qrCaption: string
  notice: string
  items: BillItem[]
  deductionItems: BillItem[]
  createdAt?: string
  updatedAt?: string
}

function fromServer(t: ServerMoveInTemplate | null): MoveInTemplate | null {
  if (!t) return null
  const cleanItems = (raw: BillItem[] | null | undefined): BillItem[] =>
    (raw ?? []).map((it) => ({
      id: it.id || newMoveInItemId(),
      label: it.label,
      hasMeter: !!it.hasMeter,
      unitPrice: Number(it.unitPrice ?? 0),
      defaultQty: Number(it.defaultQty ?? 1),
      minCharge: it.minCharge == null ? undefined : Number(it.minCharge),
    }))
  return {
    title: t.title ?? '',
    businessName: t.businessName ?? '',
    address: t.address ?? '',
    contactLine: t.contactLine ?? '',
    logoDataUrl: t.logoDataUrl ?? '',
    logoSize: t.logoSize && t.logoSize > 0 ? t.logoSize : 64,
    bankAccountName: t.bankAccountName ?? '',
    bankAccountNumber: t.bankAccountNumber ?? '',
    bankName: t.bankName ?? '',
    qrDataUrl: t.qrDataUrl ?? '',
    qrCaption: t.qrCaption ?? '',
    notice: t.notice ?? '',
    items: cleanItems(t.items),
    deductionItems: cleanItems(t.deductionItems),
  }
}

function toServer(t: MoveInTemplate) {
  const cleanItems = (raw: BillItem[]) =>
    raw.map((it) => ({
      id: it.id,
      label: it.label,
      hasMeter: it.hasMeter,
      unitPrice: it.unitPrice,
      defaultQty: it.defaultQty,
      ...(it.minCharge != null ? { minCharge: it.minCharge } : {}),
    }))
  return {
    title: t.title,
    businessName: t.businessName,
    address: t.address,
    contactLine: t.contactLine,
    logoDataUrl: t.logoDataUrl,
    logoSize: t.logoSize,
    bankAccountName: t.bankAccountName,
    bankAccountNumber: t.bankAccountNumber,
    bankName: t.bankName,
    qrDataUrl: t.qrDataUrl,
    qrCaption: t.qrCaption,
    notice: t.notice,
    items: cleanItems(t.items),
    deductionItems: cleanItems(t.deductionItems),
  }
}

export const moveInTemplateApi = {
  async fetch(apartmentId: string): Promise<MoveInTemplate | null> {
    const res = await api<{ template: ServerMoveInTemplate | null }>(
      `/apartments/${apartmentId}/move-in-template`,
    )
    return fromServer(res.template ?? null)
  },
  async save(apartmentId: string, tpl: MoveInTemplate): Promise<MoveInTemplate> {
    const res = await api<{ template: ServerMoveInTemplate }>(
      `/apartments/${apartmentId}/move-in-template`,
      { method: 'PUT', body: JSON.stringify(toServer(tpl)) },
    )
    return fromServer(res.template) ?? tpl
  },
}

// ─── Move-in bill records ───────────────────────────────────────────────────

export type DeductionLine = {
  itemId: string
  label: string
  amount: number
}

export type MoveInBillTemplateSnapshot = {
  title: string
  businessName: string
  address: string
  contactLine: string
  logoDataUrl: string
  logoSize?: number
  bankAccountName: string
  bankAccountNumber: string
  bankName: string
  qrDataUrl: string
  qrCaption: string
  notice: string
}

export type MoveInBill = {
  id: string
  ownerId: string
  apartmentId: string
  roomId: string
  roomNumber: string
  tenantName: string
  billDate: string
  billNumber: string
  moveInDate: string
  lines: GeneratedBillLine[]
  deductionLines: DeductionLine[]
  subtotal: number
  deductionTotal: number
  grandTotal: number
  status: BillStatus
  reservationId?: string
  financeEntryId?: string
  templateSnapshot: MoveInBillTemplateSnapshot
  createdAt: string
  updatedAt: string
}

export type CreateMoveInBillInput = {
  roomId: string
  tenantName: string
  tenantPhone?: string
  emergencyName?: string
  emergencyPhone?: string
  billDate?: string
  moveInDate?: string
  meterReadings?: MeterReading[]
  itemOverrides?: ItemOverride[]
  reservationId?: string
  extraDeductions?: DeductionLine[]
}

export const moveInBillsApi = {
  async create(apartmentId: string, input: CreateMoveInBillInput): Promise<MoveInBill> {
    const res = await api<{ bill: MoveInBill }>(
      `/apartments/${apartmentId}/move-in-bills`,
      { method: 'POST', body: JSON.stringify(input) },
    )
    return res.bill
  },
  async list(apartmentId: string): Promise<MoveInBill[]> {
    const res = await api<{ bills: MoveInBill[] }>(
      `/apartments/${apartmentId}/move-in-bills`,
    )
    return res.bills ?? []
  },
  async updateStatus(id: string, status: BillStatus): Promise<MoveInBill> {
    const res = await api<{ bill: MoveInBill }>(
      `/move-in-bills/${id}/status`,
      { method: 'PATCH', body: JSON.stringify({ status }) },
    )
    return res.bill
  },
}
