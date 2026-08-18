// Per-apartment bill template settings.
//
// Templates are persisted on the backend (one document per apartment, owner-
// scoped). We still keep a localStorage cache so the editor opens with the
// previous values instantly while the API request is in flight, and so the
// UI degrades gracefully when the backend is unreachable.

import { api } from './api'

export type BillItem = {
  id: string
  /** Display name, e.g. "ค่าน้ำ (ขั้นต่ำ 50 บาท)". */
  label: string
  /** Whether to show meter columns for this row (water/electric). */
  hasMeter: boolean
  /** Default unit price (used as a starting value when issuing a bill). */
  unitPrice: number
  /** Default quantity. For metered rows the bill UI may override this. */
  defaultQty: number
  /**
   * Optional minimum charge — when the computed amount falls below this
   * value the bill should still charge `minCharge`. Useful for water.
   */
  minCharge?: number
}

export type BillTemplate = {
  /** Big bold title at the top, e.g. "ใบแจ้งหนี้/ใบเสร็จรับเงิน". */
  title: string
  /** Apartment display name shown beneath the title. */
  businessName: string
  /** Free-form address line. */
  address: string
  /** Free-form contact line (phone, email, line id, …). */
  contactLine: string
  /** Optional logo image. Stored as a data URL so it survives reloads. */
  logoDataUrl: string
  /** Rendered logo max-height in pixels on the printed bill. 0 = use the
   *  built-in default (64). Range we expose in the UI: 32–160. */
  logoSize: number

  /** Bank account holder (Thai name). */
  bankAccountName: string
  /** Bank account holder (English name). Used as a fallback when the
   *  slip OCR returns only the English form (e.g. "MR. SOMCHAI..."). */
  bankAccountNameEn: string
  /** Bank account number. */
  bankAccountNumber: string
  /** Bank name (display). */
  bankName: string
  /** Numeric Thai bank code (e.g. "014" SCB, "002" BBL). EasySlip
   *  uses this in its `receiver.bank.id` field — needed for slip
   *  auto-verification. */
  bankId: string

  /** Late-payment notice, shown in red. */
  dueNotice: string
  /** Late-fee detail line. */
  lateFeeNotice: string

  /** PromptPay / QR code image (data URL). */
  qrDataUrl: string
  /** Caption shown below the QR code. */
  qrCaption: string
  /** Auto-decoded from `qrDataUrl` on save by the backend. Read-only on
   *  the client — owners can verify the QR decoded correctly. */
  promptPayId?: string
  /** "mobile" | "national_id" | "ewallet". */
  promptPayIdKind?: string

  /** Master switch for the paid auto-verify-and-mark-paid feature.
   *  Off by default — apartments opt in. When off, inbound slip images
   *  still get an ack + the AI is paused, but no EasySlip call is made
   *  and the owner handles the slip manually. */
  slipVerifyEnabled: boolean

  /** Bill line items. */
  items: BillItem[]
}

const STORAGE_PREFIX = 'sabaihor.billTemplate.'

export const DEFAULT_BILL_TEMPLATE: BillTemplate = {
  title: 'ใบแจ้งหนี้/ใบเสร็จรับเงิน',
  businessName: '',
  address: '',
  contactLine: '',
  logoDataUrl: '',
  logoSize: 64,
  bankAccountName: '',
  bankAccountNameEn: '',
  bankAccountNumber: '',
  bankName: '',
  bankId: '',
  dueNotice: 'กรุณาชำระภายในวันที่ 5 ของเดือน',
  lateFeeNotice: 'เกินกำหนดปรับวันละ 100 บาท',
  qrDataUrl: '',
  qrCaption: '',
  slipVerifyEnabled: false,
  items: [
    {
      id: 'water',
      label: 'ค่าน้ำ',
      hasMeter: true,
      unitPrice: 25,
      defaultQty: 1,
      minCharge: 50,
    },
    {
      id: 'electric',
      label: 'ค่าไฟ',
      hasMeter: true,
      unitPrice: 9,
      defaultQty: 1,
    },
    {
      id: 'rent',
      label: 'ค่าเช่าห้อง',
      hasMeter: false,
      unitPrice: 3500,
      defaultQty: 1,
    },
  ],
}

function storageKey(apartmentId: string) {
  return `${STORAGE_PREFIX}${apartmentId}`
}

export type ApartmentRates = {
  waterRate?: number
  electricRate?: number
  monthlyRate?: number
}

/** Build default items seeded with the apartment's declared rates. */
function buildDefaultItems(rates?: ApartmentRates): BillItem[] {
  return [
    {
      id: 'water',
      label: 'ค่าน้ำ',
      hasMeter: true,
      unitPrice: rates?.waterRate ?? 25,
      defaultQty: 1,
      minCharge: 50,
    },
    {
      id: 'electric',
      label: 'ค่าไฟ',
      hasMeter: true,
      unitPrice: rates?.electricRate ?? 9,
      defaultQty: 1,
    },
    {
      id: 'rent',
      label: 'ค่าเช่าห้อง',
      hasMeter: false,
      unitPrice: rates?.monthlyRate ?? 3500,
      defaultQty: 1,
    },
  ]
}

/**
 * Merge a partial saved template with the defaults so newly added fields
 * don't crash older payloads, and item ids are always populated.
 */
function mergeWithDefaults(
  partial: Partial<BillTemplate> | null | undefined,
  seed?: Partial<BillTemplate>,
  rates?: ApartmentRates,
): BillTemplate {
  const defaultItems = buildDefaultItems(rates)
  const merged: BillTemplate = {
    ...DEFAULT_BILL_TEMPLATE,
    ...(seed ?? {}),
    ...(partial ?? {}),
    items:
      partial?.items && partial.items.length > 0
        ? partial.items.map((it) => ({
            ...it,
            id: it.id || newItemId(),
          }))
        : defaultItems,
  }
  return merged
}

/** Read the cached template from localStorage (synchronous). */
export function loadBillTemplate(
  apartmentId: string,
  seed?: Partial<BillTemplate>,
  rates?: ApartmentRates,
): BillTemplate {
  if (!apartmentId) {
    return mergeWithDefaults(null, seed, rates)
  }
  try {
    const raw = window.localStorage.getItem(storageKey(apartmentId))
    if (raw) {
      return mergeWithDefaults(JSON.parse(raw) as Partial<BillTemplate>, seed, rates)
    }
  } catch {
    /* fall through to defaults */
  }
  return mergeWithDefaults(null, seed, rates)
}

/** Persist the template to localStorage (mirror of the backend payload). */
export function saveBillTemplate(apartmentId: string, tpl: BillTemplate) {
  if (!apartmentId) return
  try {
    window.localStorage.setItem(storageKey(apartmentId), JSON.stringify(tpl))
  } catch {
    /* localStorage may be unavailable (private mode, quota) — non-fatal. */
  }
}

export function resetBillTemplate(apartmentId: string) {
  if (!apartmentId) return
  try {
    window.localStorage.removeItem(storageKey(apartmentId))
  } catch {
    /* non-fatal */
  }
}

/**
 * Compute the line total for an item, respecting the optional minimum
 * charge. Pure function — exported so the preview and the eventual bill
 * issuer agree on the math.
 */
export function computeLineTotal(
  item: Pick<BillItem, 'unitPrice' | 'minCharge'>,
  qty: number,
): number {
  const raw = (item.unitPrice ?? 0) * (qty ?? 0)
  if (item.minCharge != null && raw < item.minCharge) return item.minCharge
  return raw
}

export function newItemId(): string {
  return Math.random().toString(36).slice(2, 9)
}

// ─── Backend API ────────────────────────────────────────────────────────────

type ServerBillItem = {
  id: string
  label: string
  hasMeter: boolean
  unitPrice: number
  defaultQty: number
  minCharge?: number | null
}

type ServerBillTemplate = {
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
  bankAccountNameEn?: string
  bankAccountNumber: string
  bankName: string
  bankId?: string
  dueNotice: string
  lateFeeNotice: string
  qrDataUrl: string
  qrCaption: string
  promptPayId?: string
  promptPayIdKind?: string
  slipVerifyEnabled?: boolean
  items: ServerBillItem[]
  createdAt?: string
  updatedAt?: string
}

function fromServer(t: ServerBillTemplate | null): BillTemplate | null {
  if (!t) return null
  return {
    title: t.title ?? '',
    businessName: t.businessName ?? '',
    address: t.address ?? '',
    contactLine: t.contactLine ?? '',
    logoDataUrl: t.logoDataUrl ?? '',
    logoSize: t.logoSize && t.logoSize > 0 ? t.logoSize : 64,
    bankAccountName: t.bankAccountName ?? '',
    bankAccountNameEn: t.bankAccountNameEn ?? '',
    bankAccountNumber: t.bankAccountNumber ?? '',
    bankName: t.bankName ?? '',
    bankId: t.bankId ?? '',
    dueNotice: t.dueNotice ?? '',
    lateFeeNotice: t.lateFeeNotice ?? '',
    qrDataUrl: t.qrDataUrl ?? '',
    qrCaption: t.qrCaption ?? '',
    promptPayId: t.promptPayId ?? '',
    promptPayIdKind: t.promptPayIdKind ?? '',
    slipVerifyEnabled: !!t.slipVerifyEnabled,
    items: (t.items ?? []).map((it) => ({
      id: it.id || newItemId(),
      label: it.label,
      hasMeter: !!it.hasMeter,
      unitPrice: Number(it.unitPrice ?? 0),
      defaultQty: Number(it.defaultQty ?? 1),
      // Server returns `null` for absent — coerce to undefined for our type.
      minCharge:
        it.minCharge == null ? undefined : Number(it.minCharge),
    })),
  }
}

function toServer(t: BillTemplate): Omit<ServerBillTemplate, 'id' | 'ownerId' | 'apartmentId' | 'createdAt' | 'updatedAt'> {
  return {
    title: t.title,
    businessName: t.businessName,
    address: t.address,
    contactLine: t.contactLine,
    logoDataUrl: t.logoDataUrl,
    logoSize: t.logoSize,
    bankAccountName: t.bankAccountName,
    bankAccountNameEn: t.bankAccountNameEn,
    bankAccountNumber: t.bankAccountNumber,
    bankName: t.bankName,
    bankId: t.bankId,
    slipVerifyEnabled: t.slipVerifyEnabled,
    dueNotice: t.dueNotice,
    lateFeeNotice: t.lateFeeNotice,
    qrDataUrl: t.qrDataUrl,
    qrCaption: t.qrCaption,
    items: t.items.map((it) => ({
      id: it.id,
      label: it.label,
      hasMeter: it.hasMeter,
      unitPrice: it.unitPrice,
      defaultQty: it.defaultQty,
      // Drop the field entirely when no minimum is configured so the server
      // doesn't store an unhelpful `0` and confuse the rendering.
      ...(it.minCharge != null ? { minCharge: it.minCharge } : {}),
    })),
  }
}

export const billTemplateApi = {
  /** Fetch the saved template for an apartment. Returns null if none yet. */
  async fetch(apartmentId: string): Promise<BillTemplate | null> {
    const res = await api<{ template: ServerBillTemplate | null }>(
      `/apartments/${apartmentId}/bill-template`,
    )
    return fromServer(res.template ?? null)
  },
  /** Replace the template for an apartment. Returns the stored value. */
  async save(apartmentId: string, tpl: BillTemplate): Promise<BillTemplate> {
    const res = await api<{ template: ServerBillTemplate }>(
      `/apartments/${apartmentId}/bill-template`,
      {
        method: 'PUT',
        body: JSON.stringify(toServer(tpl)),
      },
    )
    return fromServer(res.template) ?? tpl
  },
  /** Generate a bill for a specific room using the saved template. */
  async generate(
    apartmentId: string,
    req: GenerateBillRequest,
  ): Promise<GeneratedBill> {
    const res = await api<{ bill: GeneratedBill }>(
      `/apartments/${apartmentId}/bill-template/generate`,
      {
        method: 'POST',
        body: JSON.stringify(req),
      },
    )
    return res.bill
  },
}

// ─── Bill Generation Types ──────────────────────────────────────────────────

export type MeterReading = {
  itemId: string
  before: number
  after: number
}

export type ItemOverride = {
  itemId: string
  qty?: number
  unitPrice?: number
}

export type GenerateBillRequest = {
  roomNumber: string
  tenantName: string
  month: number
  year: number
  billDate: string
  meterReadings: MeterReading[]
  itemOverrides: ItemOverride[]
}

export type GeneratedBillLine = {
  itemId: string
  label: string
  hasMeter: boolean
  before?: number
  after?: number
  qty: number
  unitPrice: number
  amount: number
}

export type GeneratedBill = {
  /**
   * The persisted Bill ID, present when this `GeneratedBill` was built from
   * a freshly-saved bill (e.g. after the batch generator). Used by the
   * print view's "ส่ง LINE ทั้งหมด" action — without it we can't target the
   * send-bill endpoint, so that action is hidden for purely-preview bills.
   */
  id?: string
  title: string
  businessName: string
  address: string
  contactLine: string
  logoDataUrl: string
  logoSize?: number
  bankAccountName: string
  bankAccountNumber: string
  bankName: string
  dueNotice: string
  lateFeeNotice: string
  qrDataUrl: string
  qrCaption: string
  roomNumber: string
  tenantName: string
  month: number
  year: number
  billDate: string
  billNumber: string
  lines: GeneratedBillLine[]
  grandTotal: number
  /** Optional YYYY-MM-DD due date shown prominently above the QR
   *  block. Bills predating this feature leave it undefined and the
   *  print view falls back to the existing dueNotice line. */
  dueDate?: string
  /** Live late-fee trio, copied from the annotated Bill when building a
   *  print/send view. penaltyAmount > 0 turns the totals footer into a
   *  breakdown (รวมค่าบิล + ค่าปรับ + ยอดชำระทั้งสิ้น) so the rendered
   *  image and public page match the LINE flex. Preview bills (fresh
   *  generator output) leave these undefined. */
  penaltyAmount?: number
  daysOverdue?: number
  penaltyPerDay?: number
}

// ─── Persisted Bills & Meter Readings ───────────────────────────────────────

export type BillStatus = 'pending' | 'paid' | 'void'

export type BillTemplateSnapshot = {
  title: string
  businessName: string
  address: string
  contactLine: string
  logoDataUrl: string
  logoSize?: number
  bankAccountName: string
  bankAccountNumber: string
  bankName: string
  dueNotice: string
  lateFeeNotice: string
  qrDataUrl: string
  qrCaption: string
}

export type Bill = {
  id: string
  ownerId: string
  apartmentId: string
  roomId: string
  roomNumber: string
  tenantName: string
  year: number
  month: number
  billDate: string
  billNumber: string
  lines: GeneratedBillLine[]
  grandTotal: number
  status: BillStatus
  financeEntryId?: string
  templateSnapshot: BillTemplateSnapshot
  /** YYYY-MM-DD the bill falls due. Owner can override per-bill via
   *  billsApi.updateDueDate; older bills predating the feature have
   *  this empty and render an em-dash. */
  dueDate?: string
  /** Snapshot of the apartment's penalty terms at bill creation —
   *  preserved on the bill so changing apartment defaults later
   *  doesn't rewrite history. */
  penaltyPerDay?: number
  penaltyEnabled?: boolean
  /** Computed server-side. Non-zero only when status==pending AND
   *  current date > dueDate. Frontend trusts these; don't recompute. */
  daysOverdue?: number
  penaltyAmount?: number
  /** Cumulative THB credited via slip verification. Stays 0 until a
   *  slip lands; non-zero on a pending bill means partial payment. */
  paidAmount?: number
  /** Snapshot of grandTotal + penalty at the moment the first slip
   *  arrived. Zero means "not yet locked" (no payment activity). */
  expectedTotal?: number
  /** True when the verifier accepted a slip equal to grandTotal
   *  exactly while a penalty was outstanding — the late fee was
   *  forgiven so the bill could close. */
  penaltyWaived?: boolean
  /** Computed server-side: what's still owed (expected - paid).
   *  Zero on paid/void bills. */
  residual?: number
  createdAt: string
  updatedAt: string
}

export type CreateBillRequest = {
  roomId: string
  month: number
  year: number
  billDate: string
  meterReadings: MeterReading[]
  itemOverrides: ItemOverride[]
  /** One-off custom lines for THIS room+period (negative = discount). */
  extraItems?: ExtraBillItem[]
}

export type ExtraBillItem = {
  label: string
  amount: number
}

export type MeterAutoFill = {
  itemId: string
  before: number
  after?: number
}

/** Server-side create-bill draft for one room+period: the typed rent and the
 *  one-off custom fees — the half of the draft that isn't a meter reading. */
export type BillDraftFee = { label: string; amount: number }
export type BillDraftRow = {
  roomId: string
  year: number
  month: number
  rentOverride?: number
  customFees: BillDraftFee[]
}

export const billsApi = {
  /** Every room's server draft (rent override + fees) for a period. */
  async listDrafts(apartmentId: string, year: number, month: number): Promise<BillDraftRow[]> {
    const params = new URLSearchParams({ year: String(year), month: String(month) })
    const res = await api<{ drafts: BillDraftRow[] }>(`/apartments/${apartmentId}/bill-drafts?${params}`)
    return res.drafts ?? []
  },

  /** Save one room's rent override + fees for a period (empty = clears). */
  async saveDraft(
    apartmentId: string,
    roomId: string,
    year: number,
    month: number,
    rentOverride: number | undefined,
    customFees: BillDraftFee[],
  ): Promise<void> {
    await api(`/apartments/${apartmentId}/bill-drafts`, {
      method: 'PUT',
      body: JSON.stringify({ roomId, year, month, rentOverride, customFees }),
    })
  },

  /** {roomId → rent unit price on the room's most recent non-void bill}.
   *  The create-bill grid's first rent source: last bill → room special
   *  price → apartment default. */
  async getLastRent(apartmentId: string): Promise<Record<string, number>> {
    const res = await api<{ lastRent: Record<string, number> }>(
      `/apartments/${apartmentId}/bills/last-rent`,
    )
    return res.lastRent ?? {}
  },

  /** Fetch auto-fill meter readings (previous month's "after" → this month's "before"). */
  async getMeterReadings(
    apartmentId: string,
    roomId: string,
    year: number,
    month: number,
  ): Promise<MeterAutoFill[]> {
    const params = new URLSearchParams({
      roomId,
      year: String(year),
      month: String(month),
    })
    const res = await api<{ readings: MeterAutoFill[] }>(
      `/apartments/${apartmentId}/meter-readings?${params}`,
    )
    return res.readings ?? []
  },

  /** Save typed meter values for a room+month WITHOUT creating a bill —
   *  the walk-the-building flow. getMeterReadings restores them later and
   *  the eventual bill overwrites the same keys. */
  async saveMeterReadings(
    apartmentId: string,
    roomId: string,
    year: number,
    month: number,
    readings: MeterReading[],
  ): Promise<number> {
    const res = await api<{ saved: number }>(`/apartments/${apartmentId}/meter-readings`, {
      method: 'PUT',
      body: JSON.stringify({ roomId, year, month, readings }),
    })
    return res.saved ?? 0
  },

  /** Create a new bill (saves bill + meters + finance entry in one call). */
  /**
   * Create (or regenerate) a bill for one room-month. A fresh bill spends 1
   * credit from the apartment owner's pool; regenerating an existing pending
   * bill — or re-creating a previously-voided one for the same room-month — is
   * free. `creditCharged` tells the caller whether a credit was actually
   * spent so the UI can refresh the balance. On an empty balance the server
   * responds 402 with code `insufficient_credit`.
   */
  async create(
    apartmentId: string,
    req: CreateBillRequest,
  ): Promise<{ bill: Bill; creditCharged: boolean }> {
    const res = await api<{ bill: Bill; creditCharged?: boolean }>(
      `/apartments/${apartmentId}/bills`,
      {
        method: 'POST',
        body: JSON.stringify(req),
      },
    )
    return { bill: res.bill, creditCharged: res.creditCharged ?? false }
  },

  /** List bills for an apartment, optionally filtered by year/month. */
  async list(
    apartmentId: string,
    year?: number,
    month?: number,
  ): Promise<Bill[]> {
    const params = new URLSearchParams()
    if (year) params.set('year', String(year))
    if (month) params.set('month', String(month))
    const qs = params.toString()
    const res = await api<{ bills: Bill[] }>(
      `/apartments/${apartmentId}/bills${qs ? `?${qs}` : ''}`,
    )
    return res.bills ?? []
  },

  /** Fetch a single bill by ID (for reprint). */
  async get(id: string): Promise<Bill> {
    const res = await api<{ bill: Bill }>(`/bills/${id}`)
    return res.bill
  },

  /** Update bill status (pending → paid, or void). Syncs finance entry. */
  async updateStatus(id: string, status: BillStatus): Promise<Bill> {
    const res = await api<{ bill: Bill }>(`/bills/${id}/status`, {
      method: 'PATCH',
      body: JSON.stringify({ status }),
    })
    return res.bill
  },

  /** Override the due date on an existing bill. dueDate must be YYYY-MM-DD. */
  async updateDueDate(id: string, dueDate: string): Promise<Bill> {
    const res = await api<{ bill: Bill }>(`/bills/${id}/due-date`, {
      method: 'PATCH',
      body: JSON.stringify({ dueDate }),
    })
    return res.bill
  },

  /** Manually waive the late-fee on a bill. If paid_amount already
   *  covers grandTotal the bill auto-closes server-side. */
  async waivePenalty(id: string): Promise<Bill> {
    const res = await api<{ bill: Bill; closed: boolean }>(
      `/bills/${id}/waive-penalty`,
      { method: 'PATCH' },
    )
    return res.bill
  },
}

