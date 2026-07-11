// Lease contracts (สัญญาเช่า): per-apartment template (standard Thai clauses,
// fully editable) + issued contracts with tenant e-signature via a public
// LINE-delivered signing link.
//
// The standard clause set is seeded HERE (the server stores whatever the
// owner saves — same pattern as DEFAULT_MOVE_IN_TEMPLATE).

import { api } from './api'

export type LeaseClause = {
  id: string
  title: string
  body: string
}

// Owner picks a lease source per apartment: the built-in Thai-clause editor,
// or their OWN uploaded PDF with placed signature fields.
export type LeaseMode = 'clauses' | 'pdf'
export type LeaseSignRole = 'tenant' | 'owner'
// Placed-field kind: a drawn signature, text auto-filled from contract data,
// or free text the tenant types on the sign page.
export type LeaseFieldType = 'signature' | 'autofill' | 'input'

// A placed field on the uploaded PDF. Coordinates are NORMALISED (0..1) with a
// top-left origin relative to the page — resolution-independent so the same
// field renders/stamps correctly at any zoom.
export type LeaseSignatureField = {
  id: string
  page: number // 1-based
  x: number
  y: number
  w: number
  h: number
  // Defaults to 'signature' when absent (back-compat).
  type?: LeaseFieldType
  role?: LeaseSignRole // signature fields
  variable?: string // autofill fields — one of LEASE_AUTOFILL_VARS
  label?: string // input fields — shown to the tenant
}

// Autofill variables an owner can bind a text box to (mirror the backend
// whitelist). Values are resolved from the contract at view/download time.
export const LEASE_AUTOFILL_VARS = [
  'ชื่อผู้เช่า',
  'เบอร์โทรผู้เช่า',
  'เลขบัตรประชาชนผู้เช่า',
  'ที่อยู่ผู้เช่า',
  'ห้อง',
  'ชื่อหอพัก',
  'ที่อยู่หอพัก',
  'ค่าเช่า',
  'เงินประกัน',
  'ระยะเวลาเช่า',
  'วันเริ่มสัญญา',
  'วันสิ้นสุดสัญญา',
  'วันครบกำหนดชำระ',
  'ชื่อผู้ให้เช่า',
  'เลขที่สัญญา',
  'วันที่ทำสัญญา',
] as const

export type LeaseTemplate = {
  mode: LeaseMode
  title: string
  businessName: string
  address: string
  logoDataUrl: string
  logoSize: number
  lessorName: string
  ownerSignatureDataUrl: string
  clauses: LeaseClause[]
  // PDF mode:
  pdfDataUrl?: string
  pdfFileName?: string
  signatureFields?: LeaseSignatureField[]
  defaultContractMonths: number
  penaltyText: string
  reminderEnabled: boolean
  reminderLeadDays: number
}

export type LeaseContractStatus = 'draft' | 'sent' | 'signed' | 'cancelled'

export type LeaseHeaderSnapshot = {
  title: string
  businessName: string
  address: string
  logoDataUrl: string
  logoSize?: number
  lessorName: string
  ownerSignatureDataUrl: string
}

export type LeasePdfSnapshot = {
  pdfDataUrl?: string
  pdfFileName?: string
  signatureFields?: LeaseSignatureField[]
}

export type LeaseContract = {
  id: string
  ownerId: string
  apartmentId: string
  roomId: string
  roomNumber: string
  contractNumber: string
  tenantName: string
  tenantPhone: string
  tenantIdCard?: string
  tenantAddress?: string
  rentAmount: number
  depositAmount: number
  contractMonths: number
  startDate: string
  endDate: string
  dueDay: number
  penaltyText: string
  mode?: LeaseMode
  clauses?: LeaseClause[]
  headerSnapshot: LeaseHeaderSnapshot
  pdfSnapshot?: LeasePdfSnapshot
  /** Tenant-typed values for `input` fields (fieldId → value), captured at
   *  sign and stamped into the PDF at view/download. */
  fieldValues?: Record<string, string>
  status: LeaseContractStatus
  sentAt?: string
  sentToLineUserId?: string
  sentToDisplayName?: string
  signedAt?: string
  cancelledAt?: string
  cancelReason?: string
  tenantSignatureDataUrl?: string
  signedIp?: string
  signedUserAgent?: string
  consentText?: string
  contentHash: string
  createdAt: string
  updatedAt: string
}

// ─── Seed template (standard Thai dorm lease, 12 clauses) ───────────────────
// Available placeholders — shown in the editor helper text; substituted
// server-side at issue time (and client-side for the live preview):
export const LEASE_PLACEHOLDERS = [
  'ชื่อผู้เช่า',
  'เบอร์โทรผู้เช่า',
  'ห้อง',
  'ชื่อหอพัก',
  'ที่อยู่หอพัก',
  'ค่าเช่า',
  'เงินประกัน',
  'ระยะเวลาเช่า',
  'วันเริ่มสัญญา',
  'วันสิ้นสุดสัญญา',
  'วันครบกำหนดชำระ',
  'ค่าปรับ',
  'ชื่อผู้ให้เช่า',
] as const

export const DEFAULT_LEASE_TEMPLATE: LeaseTemplate = {
  mode: 'clauses',
  title: 'สัญญาเช่าห้องพัก',
  businessName: '',
  address: '',
  logoDataUrl: '',
  logoSize: 64,
  lessorName: '',
  ownerSignatureDataUrl: '',
  defaultContractMonths: 12,
  penaltyText: 'ค่าปรับวันละ 100 บาท',
  reminderEnabled: true,
  reminderLeadDays: 30,
  clauses: [
    {
      id: 'cl_property',
      title: 'ข้อ 1 ทรัพย์สินที่เช่า',
      body: 'ผู้ให้เช่าตกลงให้เช่า และผู้เช่าตกลงเช่าห้องพักหมายเลข {ห้อง} ใน {ชื่อหอพัก} ตั้งอยู่ที่ {ที่อยู่หอพัก} เพื่อใช้เป็นที่พักอาศัยเท่านั้น',
    },
    {
      id: 'cl_term',
      title: 'ข้อ 2 ระยะเวลาการเช่า',
      body: 'สัญญาเช่ามีกำหนดระยะเวลา {ระยะเวลาเช่า} เดือน เริ่มตั้งแต่วันที่ {วันเริ่มสัญญา} ถึงวันที่ {วันสิ้นสุดสัญญา} หากครบกำหนดแล้วผู้เช่าประสงค์จะเช่าต่อ ให้แจ้งผู้ให้เช่าล่วงหน้าเพื่อทำความตกลงกันใหม่',
    },
    {
      id: 'cl_rent',
      title: 'ข้อ 3 ค่าเช่าและกำหนดชำระ',
      body: 'ผู้เช่าตกลงชำระค่าเช่าเดือนละ {ค่าเช่า} บาท โดยชำระภายในวันที่ {วันครบกำหนดชำระ} ของทุกเดือน ตามช่องทางที่ผู้ให้เช่ากำหนด',
    },
    {
      id: 'cl_deposit',
      title: 'ข้อ 4 เงินประกัน',
      body: 'ผู้เช่าวางเงินประกันความเสียหายไว้กับผู้ให้เช่าเป็นจำนวน {เงินประกัน} บาท ผู้ให้เช่าจะคืนให้ภายใน 30 วันนับแต่วันที่ผู้เช่าย้ายออกและส่งมอบห้องคืนเรียบร้อย โดยหักค่าเสียหายหรือค่าใช้จ่ายค้างชำระ (ถ้ามี) ทั้งนี้ เงินประกันไม่อาจใช้แทนค่าเช่าเดือนสุดท้ายได้',
    },
    {
      id: 'cl_utilities',
      title: 'ข้อ 5 ค่าน้ำ ค่าไฟ และค่าบริการอื่น',
      body: 'ผู้เช่าตกลงชำระค่าน้ำประปาและค่าไฟฟ้าตามหน่วยที่ใช้จริงจากมิเตอร์ ในอัตราที่หอพักประกาศ รวมถึงค่าบริการอื่น ๆ (ถ้ามี) โดยชำระพร้อมค่าเช่ารายเดือน',
    },
    {
      id: 'cl_late',
      title: 'ข้อ 6 การชำระล่าช้า',
      body: 'หากผู้เช่าชำระค่าเช่าหรือค่าบริการล่าช้ากว่ากำหนด ผู้เช่ายินยอมให้คิด{ค่าปรับ} และหากค้างชำระเกินกว่า 30 วัน ผู้ให้เช่ามีสิทธิงดให้บริการหรือบอกเลิกสัญญาได้',
    },
    {
      id: 'cl_care',
      title: 'ข้อ 7 การดูแลรักษาห้องพัก',
      body: 'ผู้เช่าจะดูแลรักษาห้องพักและทรัพย์สินภายในอย่างวิญญูชนพึงกระทำ ไม่ดัดแปลง ต่อเติม หรือติดตั้งอุปกรณ์ถาวรใด ๆ โดยไม่ได้รับความยินยอมเป็นหนังสือจากผู้ให้เช่า ความเสียหายที่เกิดจากการใช้งานผิดปกติ ผู้เช่าเป็นผู้รับผิดชอบ',
    },
    {
      id: 'cl_prohibit',
      title: 'ข้อ 8 ข้อห้าม',
      body: 'ผู้เช่าจะไม่นำห้องพักไปให้เช่าช่วง ไม่ใช้ห้องพักเพื่อการผิดกฎหมายหรือเก็บสิ่งเสพติด/วัตถุอันตราย ไม่เลี้ยงสัตว์เว้นแต่ได้รับอนุญาต และไม่ส่งเสียงดังหรือกระทำการรบกวนผู้พักอาศัยอื่น',
    },
    {
      id: 'cl_inspect',
      title: 'ข้อ 9 การเข้าตรวจห้องพัก',
      body: 'ผู้ให้เช่ามีสิทธิเข้าตรวจสภาพห้องพักได้ตามสมควร โดยแจ้งให้ผู้เช่าทราบล่วงหน้าไม่น้อยกว่า 24 ชั่วโมง เว้นแต่กรณีฉุกเฉินที่อาจก่อความเสียหายร้ายแรง',
    },
    {
      id: 'cl_terminate',
      title: 'ข้อ 10 การบอกเลิกสัญญาและการย้ายออก',
      body: 'หากผู้เช่าประสงค์จะย้ายออก ต้องแจ้งผู้ให้เช่าล่วงหน้าไม่น้อยกว่า 30 วัน กรณีย้ายออกก่อนครบกำหนดสัญญาโดยไม่แจ้งล่วงหน้าตามกำหนด ผู้ให้เช่ามีสิทธิริบเงินประกันได้',
    },
    {
      id: 'cl_breach',
      title: 'ข้อ 11 การผิดสัญญา',
      body: 'หากผู้เช่าผิดสัญญาข้อใดข้อหนึ่ง ผู้ให้เช่ามีสิทธิบอกเลิกสัญญาได้ทันที และผู้เช่าต้องส่งมอบห้องพักคืนภายใน 7 วันนับแต่วันที่ได้รับแจ้ง',
    },
    {
      id: 'cl_return',
      title: 'ข้อ 12 การส่งมอบห้องคืน',
      body: 'เมื่อสัญญาสิ้นสุดลง ผู้เช่าจะส่งมอบห้องพักคืนในสภาพเรียบร้อย พร้อมกุญแจ/คีย์การ์ดครบถ้วน ค่าเสียหายหรือทรัพย์สินที่ชำรุดสูญหาย (ถ้ามี) ยินยอมให้หักจากเงินประกัน',
    },
  ],
}

// ─── localStorage cache (same pattern as move-in template) ──────────────────

const STORAGE_PREFIX = 'sabaihor.leaseTemplate.'

function storageKey(apartmentId: string) {
  return `${STORAGE_PREFIX}${apartmentId}`
}

function mergeWithDefaults(
  partial: Partial<LeaseTemplate> | null | undefined,
  seed?: Partial<LeaseTemplate>,
): LeaseTemplate {
  return {
    ...DEFAULT_LEASE_TEMPLATE,
    ...(seed ?? {}),
    ...(partial ?? {}),
    clauses:
      partial?.clauses && partial.clauses.length > 0
        ? partial.clauses.map((c) => ({ ...c, id: c.id || newLeaseClauseId() }))
        : DEFAULT_LEASE_TEMPLATE.clauses,
  }
}

export function loadLeaseTemplate(
  apartmentId: string,
  seed?: Partial<LeaseTemplate>,
): LeaseTemplate {
  if (!apartmentId) return mergeWithDefaults(null, seed)
  try {
    const raw = window.localStorage.getItem(storageKey(apartmentId))
    if (raw) return mergeWithDefaults(JSON.parse(raw) as Partial<LeaseTemplate>, seed)
  } catch {
    /* fall through */
  }
  return mergeWithDefaults(null, seed)
}

export function saveLeaseTemplate(apartmentId: string, tpl: LeaseTemplate) {
  if (!apartmentId) return
  try {
    // Never cache the uploaded PDF bytes in localStorage (quota ~5 MB); keep
    // only the lightweight fields + placements. The server is the source of
    // truth for the PDF — it's re-fetched on load.
    const light: LeaseTemplate = { ...tpl, pdfDataUrl: '' }
    window.localStorage.setItem(storageKey(apartmentId), JSON.stringify(light))
  } catch {
    /* non-fatal */
  }
}

export function newLeaseClauseId(): string {
  return 'cl_' + Math.random().toString(36).slice(2, 9)
}

export function newSignatureFieldId(): string {
  return 'sf_' + Math.random().toString(36).slice(2, 9)
}

// ─── Client-side preview substitution ───────────────────────────────────────
// The SERVER render at issue time is authoritative; this mirrors it for the
// template page's live preview only. Same `{key}` convention.

export function renderLeaseText(text: string, vars: Record<string, string>): string {
  let out = text
  for (const [k, v] of Object.entries(vars)) {
    out = out.split(`{${k}}`).join(v)
  }
  return out
}

export function renderLeaseClauses(
  clauses: LeaseClause[],
  vars: Record<string, string>,
): LeaseClause[] {
  return clauses.map((c) => ({
    id: c.id,
    title: renderLeaseText(c.title, vars),
    body: renderLeaseText(c.body, vars),
  }))
}

/** Sample variables for the template live preview. */
export const SAMPLE_LEASE_VARS: Record<string, string> = {
  'ชื่อผู้เช่า': 'คุณสมชาย ใจดี',
  'เบอร์โทรผู้เช่า': '081-234-5678',
  'ห้อง': '101',
  'ชื่อหอพัก': 'หอพักตัวอย่าง',
  'ที่อยู่หอพัก': '99/9 ถ.ตัวอย่าง เขตตัวอย่าง กรุงเทพฯ',
  'ค่าเช่า': '4,500',
  'เงินประกัน': '4,500',
  'ระยะเวลาเช่า': '12',
  'วันเริ่มสัญญา': '1 สิงหาคม 2569',
  'วันสิ้นสุดสัญญา': '31 กรกฎาคม 2570',
  'วันครบกำหนดชำระ': '5',
  'ค่าปรับ': 'ค่าปรับวันละ 100 บาท',
  'ชื่อผู้ให้เช่า': 'คุณเจ้าของ หอดี',
}

// ─── Status display meta ────────────────────────────────────────────────────

export const LEASE_STATUS_META: Record<
  LeaseContractStatus,
  { label: string; color: string }
> = {
  draft: { label: 'ร่าง', color: 'default' },
  sent: { label: 'รอเซ็น', color: 'processing' },
  signed: { label: 'เซ็นแล้ว', color: 'success' },
  cancelled: { label: 'ยกเลิก', color: 'error' },
}

/** Derived "หมดอายุ": signed and past its end date (never stored). */
export function isLeaseExpired(c: Pick<LeaseContract, 'status' | 'endDate'>): boolean {
  if (c.status !== 'signed' || !c.endDate) return false
  const today = new Date()
  const iso = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, '0')}-${String(today.getDate()).padStart(2, '0')}`
  return c.endDate < iso
}

export function leaseStatusDisplay(c: Pick<LeaseContract, 'status' | 'endDate'>): {
  label: string
  color: string
} {
  if (isLeaseExpired(c)) return { label: 'หมดอายุ', color: 'warning' }
  return LEASE_STATUS_META[c.status] ?? { label: c.status, color: 'default' }
}

// ─── APIs ───────────────────────────────────────────────────────────────────

type ServerLeaseTemplate = LeaseTemplate & {
  id?: string
  ownerId?: string
  apartmentId?: string
  createdAt?: string
  updatedAt?: string
}

function templateFromServer(t: ServerLeaseTemplate | null): LeaseTemplate | null {
  if (!t) return null
  return {
    mode: t.mode === 'pdf' ? 'pdf' : 'clauses',
    title: t.title ?? '',
    businessName: t.businessName ?? '',
    address: t.address ?? '',
    logoDataUrl: t.logoDataUrl ?? '',
    logoSize: t.logoSize && t.logoSize > 0 ? t.logoSize : 64,
    lessorName: t.lessorName ?? '',
    ownerSignatureDataUrl: t.ownerSignatureDataUrl ?? '',
    clauses: (t.clauses ?? []).map((c) => ({
      id: c.id || newLeaseClauseId(),
      title: c.title ?? '',
      body: c.body ?? '',
    })),
    pdfDataUrl: t.pdfDataUrl ?? '',
    pdfFileName: t.pdfFileName ?? '',
    signatureFields: (t.signatureFields ?? []).map((f) => ({
      id: f.id || newSignatureFieldId(),
      page: f.page,
      x: f.x,
      y: f.y,
      w: f.w,
      h: f.h,
      type: f.type ?? 'signature',
      role: f.role === 'owner' ? 'owner' : 'tenant',
      variable: f.variable,
      label: f.label,
    })),
    defaultContractMonths:
      t.defaultContractMonths && t.defaultContractMonths > 0
        ? t.defaultContractMonths
        : 12,
    penaltyText: t.penaltyText ?? '',
    reminderEnabled: t.reminderEnabled ?? true,
    reminderLeadDays:
      t.reminderLeadDays && t.reminderLeadDays > 0 ? t.reminderLeadDays : 30,
  }
}

export const leaseTemplateApi = {
  async fetch(apartmentId: string): Promise<LeaseTemplate | null> {
    const res = await api<{ template: ServerLeaseTemplate | null }>(
      `/apartments/${apartmentId}/lease-template`,
    )
    return templateFromServer(res.template ?? null)
  },
  async save(apartmentId: string, tpl: LeaseTemplate): Promise<LeaseTemplate> {
    const res = await api<{ template: ServerLeaseTemplate }>(
      `/apartments/${apartmentId}/lease-template`,
      { method: 'PUT', body: JSON.stringify(tpl) },
    )
    return templateFromServer(res.template) ?? tpl
  },
}

export type CreateLeaseContractInput = {
  roomId: string
  tenantName?: string
  tenantPhone?: string
  tenantIdCard?: string
  tenantAddress?: string
  rentAmount?: number
  depositAmount?: number
  contractMonths?: number
  startDate: string
}

export const leaseContractsApi = {
  async create(apartmentId: string, input: CreateLeaseContractInput): Promise<LeaseContract> {
    const res = await api<{ contract: LeaseContract }>(
      `/apartments/${apartmentId}/lease-contracts`,
      { method: 'POST', body: JSON.stringify(input) },
    )
    return res.contract
  },
  async list(
    apartmentId: string,
    opts?: { status?: string; endingWithinDays?: number },
  ): Promise<{ contracts: LeaseContract[]; endingSoonCount: number }> {
    const params = new URLSearchParams()
    if (opts?.status) params.set('status', opts.status)
    if (opts?.endingWithinDays) params.set('endingWithinDays', String(opts.endingWithinDays))
    const qs = params.toString()
    const res = await api<{ contracts: LeaseContract[]; endingSoonCount: number }>(
      `/apartments/${apartmentId}/lease-contracts${qs ? `?${qs}` : ''}`,
    )
    return {
      contracts: res.contracts ?? [],
      endingSoonCount: res.endingSoonCount ?? 0,
    }
  },
  async get(id: string): Promise<LeaseContract> {
    const res = await api<{ contract: LeaseContract }>(`/lease-contracts/${id}`)
    return res.contract
  },
  async cancel(id: string, reason: string): Promise<LeaseContract> {
    const res = await api<{ contract: LeaseContract }>(
      `/lease-contracts/${id}/status`,
      { method: 'PATCH', body: JSON.stringify({ status: 'cancelled', reason }) },
    )
    return res.contract
  },
  async sendLine(
    id: string,
    input: { lineUserId: string; customMessage?: string },
  ): Promise<{ sentTo: string; sentToDisplayName: string; status: LeaseContractStatus }> {
    return api(`/lease-contracts/${id}/send-line`, {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },
  async shareLink(id: string): Promise<string> {
    const res = await api<{ url: string }>(`/lease-contracts/${id}/share-link`)
    return res.url
  },
}

export const publicLeaseApi = {
  async fetch(token: string): Promise<{ contract: LeaseContract; consentText: string }> {
    return api(`/public/lease-contracts/${token}`)
  },
  async sign(
    token: string,
    input: {
      signatureDataUrl: string
      consentAccepted: boolean
      fieldValues?: Record<string, string>
    },
  ): Promise<{ contract: LeaseContract }> {
    return api(`/public/lease-contracts/${token}/sign`, {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },
}

// ─── Autofill value resolution (client-side, from the contract itself) ──────

const AUTOFILL_THAI_MONTHS = [
  'มกราคม', 'กุมภาพันธ์', 'มีนาคม', 'เมษายน', 'พฤษภาคม', 'มิถุนายน',
  'กรกฎาคม', 'สิงหาคม', 'กันยายน', 'ตุลาคม', 'พฤศจิกายน', 'ธันวาคม',
]
function autofillThaiDate(yyyymmdd?: string): string {
  if (!yyyymmdd) return ''
  const [y, m, d] = yyyymmdd.split('-').map(Number)
  if (!y || !m || !d) return yyyymmdd
  return `${d} ${AUTOFILL_THAI_MONTHS[m - 1]} ${y + 543}`
}
function autofillThaiDateFromISO(iso?: string): string {
  if (!iso) return ''
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return ''
  return `${t.getDate()} ${AUTOFILL_THAI_MONTHS[t.getMonth()]} ${t.getFullYear() + 543}`
}
const autofillThb = new Intl.NumberFormat('th-TH')

/** Resolve an autofill field's variable to its printed value from the
 *  contract's own data. Empty string when unknown/blank. */
export function leaseAutofillValue(c: LeaseContract, variable?: string): string {
  switch (variable) {
    case 'ชื่อผู้เช่า': return c.tenantName || ''
    case 'เบอร์โทรผู้เช่า': return c.tenantPhone || ''
    case 'เลขบัตรประชาชนผู้เช่า': return c.tenantIdCard || ''
    case 'ที่อยู่ผู้เช่า': return c.tenantAddress || ''
    case 'ห้อง': return c.roomNumber || ''
    case 'ชื่อหอพัก': return c.headerSnapshot?.businessName || ''
    case 'ที่อยู่หอพัก': return c.headerSnapshot?.address || ''
    case 'ค่าเช่า': return autofillThb.format(c.rentAmount ?? 0)
    case 'เงินประกัน': return autofillThb.format(c.depositAmount ?? 0)
    case 'ระยะเวลาเช่า': return String(c.contractMonths ?? '')
    case 'วันเริ่มสัญญา': return autofillThaiDate(c.startDate)
    case 'วันสิ้นสุดสัญญา': return autofillThaiDate(c.endDate)
    case 'วันครบกำหนดชำระ': return String(c.dueDay ?? '')
    case 'ชื่อผู้ให้เช่า': return c.headerSnapshot?.lessorName || ''
    case 'เลขที่สัญญา': return c.contractNumber || ''
    case 'วันที่ทำสัญญา': return autofillThaiDateFromISO(c.signedAt || c.createdAt)
    default: return ''
  }
}

/** The display string a field shows in the viewer/stamp: signature → '',
 *  autofill → resolved value, input → the tenant's typed value. */
export function leaseFieldText(
  c: LeaseContract,
  f: LeaseSignatureField,
  overrideInputs?: Record<string, string>,
): string {
  const type = f.type ?? 'signature'
  if (type === 'autofill') return leaseAutofillValue(c, f.variable)
  if (type === 'input') return (overrideInputs?.[f.id] ?? c.fieldValues?.[f.id] ?? '')
  return ''
}
