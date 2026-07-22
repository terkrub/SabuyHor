// One save covers all three bill-type documents.
//
// The backend REFUSES to issue a document whose template was never saved
// ("ยังไม่มีเทมเพลต… กรุณาสร้างเทมเพลตก่อน"), but an owner typically configures
// only ONE settings page (usually the monthly bill) and never opens the
// others. So after any of the three pages saves successfully, this creates
// the MISSING sibling templates from their defaults — saved with the shared
// identity/payment fields blank, so they inherit the apartment profile the
// owner just wrote. Templates that already exist are never touched: the owner
// may have customized them, and their shared fields inherit live anyway.
import { billTemplateApi, DEFAULT_BILL_TEMPLATE } from './billTemplate'
import { moveInTemplateApi, DEFAULT_MOVE_IN_TEMPLATE } from './moveInTemplate'
import { reservationTemplateApi, DEFAULT_RESERVATION_TEMPLATE } from './reservationTemplate'
import { blankSharedFields } from './apartmentProfile'

export type BillDocKind = 'bill' | 'movein' | 'reservation'

/** Best-effort; returns the Thai labels of templates it created. */
export async function ensureSiblingBillTemplates(
  apartmentId: string,
  justSaved: BillDocKind,
): Promise<string[]> {
  const siblings: { kind: BillDocKind; label: string; run: () => Promise<boolean> }[] = [
    {
      kind: 'bill',
      label: 'บิลรายเดือน',
      run: async () => {
        if (await billTemplateApi.fetch(apartmentId)) return false
        await billTemplateApi.save(apartmentId, blankSharedFields(DEFAULT_BILL_TEMPLATE))
        return true
      },
    },
    {
      kind: 'movein',
      label: 'บิลแรกเข้า',
      run: async () => {
        if (await moveInTemplateApi.fetch(apartmentId)) return false
        await moveInTemplateApi.save(apartmentId, blankSharedFields(DEFAULT_MOVE_IN_TEMPLATE))
        return true
      },
    },
    {
      kind: 'reservation',
      label: 'ใบจอง',
      run: async () => {
        if (await reservationTemplateApi.fetch(apartmentId)) return false
        await reservationTemplateApi.save(apartmentId, blankSharedFields(DEFAULT_RESERVATION_TEMPLATE))
        return true
      },
    },
  ]

  const created: string[] = []
  for (const s of siblings) {
    if (s.kind === justSaved) continue
    try {
      if (await s.run()) created.push(s.label)
    } catch {
      // Best-effort: the owner's own save already succeeded. A sibling that
      // failed here simply stays missing and can be saved from its own page.
    }
  }
  return created
}
