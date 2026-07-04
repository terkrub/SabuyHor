/**
 * Tiny placeholder substitution shared between the template editor's live
 * preview and the SendBillToLineModal. The backend has the same logic in
 * helpers.RenderTemplate; we mirror it client-side so previews are accurate.
 *
 * Placeholders are written in Thai so they're intuitive for landlord owners
 * who edit templates in their own language.
 */

export const SUPPORTED_PLACEHOLDERS = [
  'ชื่อผู้เช่า',
  'หมายเลขห้อง',
  'เลขที่บิล',
  'งวด',
  'ยอดรวม',
  'กำหนดชำระ',
  'ชื่อหอพัก',
  // Live late-fee pair — renders 0.00 / the base total on bills that
  // aren't overdue. Backend mirrors these in renderMonthlyBillTemplate.
  'ค่าปรับ',
  'ยอดรวมสุทธิ',
] as const

export type Placeholder = (typeof SUPPORTED_PLACEHOLDERS)[number]
export type TemplateVars = Partial<Record<Placeholder, string>>

/** Replace `{key}` with values; unknown placeholders are left as-is. */
export function renderTemplate(tpl: string, vars: TemplateVars): string {
  if (!tpl) return ''
  let out = tpl
  for (const key of SUPPORTED_PLACEHOLDERS) {
    const v = vars[key]
    if (v == null) continue
    out = out.split(`{${key}}`).join(v)
  }
  return out
}

/** Sample values for the editor's live preview pane. */
export const SAMPLE_VARS: Required<TemplateVars> = {
  ชื่อผู้เช่า: 'คุณตัวอย่าง',
  หมายเลขห้อง: 'M105',
  เลขที่บิล: 'M105-2569-04-30',
  งวด: 'เดือนเมษายน 2569',
  ยอดรวม: '4,500.00',
  กำหนดชำระ: 'กรุณาชำระภายในวันที่ 5 ของเดือน',
  ชื่อหอพัก: 'M-HOUSE',
  ค่าปรับ: '0.00',
  ยอดรวมสุทธิ: '4,500.00',
}
