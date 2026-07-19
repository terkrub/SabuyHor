import { api } from './api'

export type FinanceEntryType = 'income' | 'expense'
export type FinanceEntryStatus = 'paid' | 'pending'

export type FinanceEntry = {
  id: string
  ownerId: string
  apartmentId: string
  type: FinanceEntryType
  status: FinanceEntryStatus
  category: string
  description: string
  /** Set when this entry was auto-created from a bill. Such entries are owned
   *  by the bill's payment flow — their status must be changed there, and the
   *  API rejects a status edit made directly on the entry. */
  billId?: string
  amount: number
  /** How much of `amount` has actually been collected. Present on bill-linked
   *  entries; lets a partial payment show as "500 of 800 received" instead of
   *  a plain pending row that hides the money that did arrive. */
  receivedAmount?: number
  year: number
  month: number
  occurredAt: string
  createdAt: string
  updatedAt: string
}

export type CreateFinanceEntryInput = {
  type: FinanceEntryType
  status: FinanceEntryStatus
  category?: string
  description?: string
  amount: number
  year: number
  month: number
  occurredAt?: string
}

export type UpdateFinanceEntryInput = Partial<CreateFinanceEntryInput>

export type MonthlyBucket = {
  month: number
  income: number
  expense: number
  outstanding: number
  net: number
}

export type FinanceSummary = {
  year: number
  income: number
  expense: number
  balance: number
  outstanding: number
  vacantRooms: number
  totalRooms: number
  monthly: MonthlyBucket[] | null
}

export type ApartmentFinanceSummary = {
  year: number
  income: number
  expense: number
  balance: number
  outstanding: number
  monthly: MonthlyBucket[] | null
}

export const finance = {
  summary(year: number) {
    return api<FinanceSummary>(`/finance/summary?year=${year}`)
  },
  apartmentSummary(apartmentId: string, year: number) {
    return api<ApartmentFinanceSummary>(
      `/apartments/${apartmentId}/finance/summary?year=${year}`,
    )
  },
  async list(apartmentId: string, params: { year?: number; month?: number } = {}) {
    const q = new URLSearchParams()
    if (params.year) q.set('year', String(params.year))
    if (params.month) q.set('month', String(params.month))
    const suffix = q.toString() ? `?${q.toString()}` : ''
    const data = await api<{ items: FinanceEntry[] }>(
      `/apartments/${apartmentId}/finance${suffix}`,
    )
    return data.items ?? []
  },
  create(apartmentId: string, input: CreateFinanceEntryInput) {
    return api<FinanceEntry>(`/apartments/${apartmentId}/finance`, {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },
  update(id: string, input: UpdateFinanceEntryInput) {
    return api<FinanceEntry>(`/finance/${id}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    })
  },
  remove(id: string) {
    return api<void>(`/finance/${id}`, { method: 'DELETE' })
  },
}

// Common categories shown as autocomplete options. Users can still type
// freeform values for anything custom.
export const INCOME_CATEGORIES = [
  'ค่าเช่า',
  'ค่าน้ำ',
  'ค่าไฟ',
  'ค่ามัดจำ',
  'ค่ามัดจำริบ',
  'ค่าแรกเข้า',
  'ค่าทำสัญญา',
  'ค่ากุญแจ/คีย์การ์ด',
  'ค่าส่วนกลาง',
  'ค่าปรับ',
  'อื่นๆ',
]

export const EXPENSE_CATEGORIES = [
  'ซ่อมแซม',
  'ค่าน้ำ',
  'ค่าไฟ',
  'ทำความสะอาด',
  'ค่าจ้างพนักงาน',
  'ภาษี',
  'ประกัน',
  'ค่าอินเทอร์เน็ต',
  'อื่นๆ',
]
