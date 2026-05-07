// Per-apartment reservation template + records ("สัญญาจองห้อง / ใบเสร็จมัดจำ").
//
// Mirrors billTemplate.ts: localStorage cache for instant editor open, with
// the backend as the source of truth.

import { api } from './api'

export type ReservationItem = {
  id: string
  label: string
  unitPrice: number
  defaultQty: number
}

export type ReservationTemplate = {
  title: string
  businessName: string
  address: string
  contactLine: string
  logoDataUrl: string
  /** Logo max-height (px) on the printed receipt. 0 = use default 64. */
  logoSize: number
  bankAccountName: string
  bankAccountNumber: string
  bankName: string
  qrDataUrl: string
  qrCaption: string
  notice: string
  items: ReservationItem[]
}

const STORAGE_PREFIX = 'sabuyhor.reservationTemplate.'

export const DEFAULT_RESERVATION_TEMPLATE: ReservationTemplate = {
  title: 'สัญญาจองห้อง / ใบเสร็จมัดจำ',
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
  notice: 'ถ้าเลยกำหนดวันย้ายเข้าผู้จองยังไม่มาทำสัญญาจะถูกยึดเงินประกัน',
  items: [
    { id: 'reservation_fee', label: 'ค่าจองห้อง', unitPrice: 1000, defaultQty: 1 },
  ],
}

function storageKey(apartmentId: string) {
  return `${STORAGE_PREFIX}${apartmentId}`
}

function mergeWithDefaults(
  partial: Partial<ReservationTemplate> | null | undefined,
  seed?: Partial<ReservationTemplate>,
): ReservationTemplate {
  return {
    ...DEFAULT_RESERVATION_TEMPLATE,
    ...(seed ?? {}),
    ...(partial ?? {}),
    items:
      partial?.items && partial.items.length > 0
        ? partial.items.map((it) => ({ ...it, id: it.id || newReservationItemId() }))
        : DEFAULT_RESERVATION_TEMPLATE.items,
  }
}

export function loadReservationTemplate(
  apartmentId: string,
  seed?: Partial<ReservationTemplate>,
): ReservationTemplate {
  if (!apartmentId) return mergeWithDefaults(null, seed)
  try {
    const raw = window.localStorage.getItem(storageKey(apartmentId))
    if (raw) return mergeWithDefaults(JSON.parse(raw) as Partial<ReservationTemplate>, seed)
  } catch {
    /* fall through */
  }
  return mergeWithDefaults(null, seed)
}

export function saveReservationTemplate(apartmentId: string, tpl: ReservationTemplate) {
  if (!apartmentId) return
  try {
    window.localStorage.setItem(storageKey(apartmentId), JSON.stringify(tpl))
  } catch {
    /* non-fatal */
  }
}

export function newReservationItemId(): string {
  return Math.random().toString(36).slice(2, 9)
}

// ─── Backend types ──────────────────────────────────────────────────────────

type ServerReservationTemplate = {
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
  items: ReservationItem[]
  createdAt?: string
  updatedAt?: string
}

function fromServer(t: ServerReservationTemplate | null): ReservationTemplate | null {
  if (!t) return null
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
    items: (t.items ?? []).map((it) => ({
      id: it.id || newReservationItemId(),
      label: it.label,
      unitPrice: Number(it.unitPrice ?? 0),
      defaultQty: Number(it.defaultQty ?? 1),
    })),
  }
}

function toServer(t: ReservationTemplate) {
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
    items: t.items,
  }
}

export const reservationTemplateApi = {
  async fetch(apartmentId: string): Promise<ReservationTemplate | null> {
    const res = await api<{ template: ServerReservationTemplate | null }>(
      `/apartments/${apartmentId}/reservation-template`,
    )
    return fromServer(res.template ?? null)
  },
  async save(apartmentId: string, tpl: ReservationTemplate): Promise<ReservationTemplate> {
    const res = await api<{ template: ServerReservationTemplate }>(
      `/apartments/${apartmentId}/reservation-template`,
      { method: 'PUT', body: JSON.stringify(toServer(tpl)) },
    )
    return fromServer(res.template) ?? tpl
  },
}

// ─── Reservation records ────────────────────────────────────────────────────

export type ReservationStatus = 'pending' | 'converted' | 'forfeited' | 'cancelled'

export type ReservationLine = {
  itemId: string
  label: string
  qty: number
  unitPrice: number
  amount: number
}

export type ReservationTemplateSnapshot = {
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

export type Reservation = {
  id: string
  ownerId: string
  apartmentId: string
  roomId: string
  roomNumber: string
  prospectName: string
  prospectPhone?: string
  reservationNumber: string
  reservationDate: string
  moveInTargetDate: string
  lines: ReservationLine[]
  total: number
  status: ReservationStatus
  financeEntryId?: string
  moveInBillId?: string
  templateSnapshot: ReservationTemplateSnapshot
  createdAt: string
  updatedAt: string
}

export type CreateReservationInput = {
  roomId: string
  prospectName: string
  prospectPhone?: string
  reservationDate?: string
  moveInTargetDate?: string
  items?: ReservationLine[]
}

export const reservationsApi = {
  async create(apartmentId: string, input: CreateReservationInput): Promise<Reservation> {
    const res = await api<{ reservation: Reservation }>(
      `/apartments/${apartmentId}/reservations`,
      { method: 'POST', body: JSON.stringify(input) },
    )
    return res.reservation
  },
  async list(apartmentId: string): Promise<Reservation[]> {
    const res = await api<{ reservations: Reservation[] }>(
      `/apartments/${apartmentId}/reservations`,
    )
    return res.reservations ?? []
  },
  async listActive(apartmentId: string): Promise<Reservation[]> {
    const res = await api<{ reservations: Reservation[] }>(
      `/apartments/${apartmentId}/reservations/active`,
    )
    return res.reservations ?? []
  },
  async updateStatus(id: string, status: ReservationStatus): Promise<Reservation> {
    const res = await api<{ reservation: Reservation }>(
      `/reservations/${id}/status`,
      { method: 'PATCH', body: JSON.stringify({ status }) },
    )
    return res.reservation
  },
}
