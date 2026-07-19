import { api } from './api'

// ApartmentProfile is the shared identity + payment info that every per-apartment
// template (bill, move-in, reservation, lease) inherits. Edit once here → applies
// everywhere. A non-empty field on a template overrides its profile value.
export type ApartmentProfile = {
  businessName: string
  address: string
  contactLine: string
  logoDataUrl: string
  logoSize: number
  bankAccountName: string
  bankAccountNameEn: string
  bankAccountNumber: string
  bankName: string
  bankId: string
  qrDataUrl: string
  qrCaption: string
  /** Auto-decoded from the QR by the backend; read-only. */
  promptPayId?: string
  promptPayIdKind?: string
}

export const EMPTY_PROFILE: ApartmentProfile = {
  businessName: '',
  address: '',
  contactLine: '',
  logoDataUrl: '',
  logoSize: 0,
  bankAccountName: '',
  bankAccountNameEn: '',
  bankAccountNumber: '',
  bankName: '',
  bankId: '',
  qrDataUrl: '',
  qrCaption: '',
  // Present (not merely optional) so spreading EMPTY_PROFILE can never
  // reintroduce an undefined into a template field.
  promptPayId: '',
  promptPayIdKind: '',
}

/**
 * Normalize a profile coming off the wire.
 *
 * The Go model tags several fields `omitempty` (bankAccountNameEn, bankId,
 * promptPayId, promptPayIdKind), so an empty value is ABSENT from the JSON
 * rather than "". The TS type declares them as required strings, so nothing
 * warned us — and `applyProfile` then copied `undefined` into a template field,
 * which blew up on the first `.trim()`. Every field gets a concrete value here,
 * the same way billTemplate.ts's `fromServer` does.
 */
function fromServerProfile(p: Partial<ApartmentProfile> | null): ApartmentProfile | null {
  if (!p) return null
  return {
    businessName: p.businessName ?? '',
    address: p.address ?? '',
    contactLine: p.contactLine ?? '',
    logoDataUrl: p.logoDataUrl ?? '',
    logoSize: p.logoSize && p.logoSize > 0 ? p.logoSize : 0,
    bankAccountName: p.bankAccountName ?? '',
    bankAccountNameEn: p.bankAccountNameEn ?? '',
    bankAccountNumber: p.bankAccountNumber ?? '',
    bankName: p.bankName ?? '',
    bankId: p.bankId ?? '',
    qrDataUrl: p.qrDataUrl ?? '',
    qrCaption: p.qrCaption ?? '',
    promptPayId: p.promptPayId ?? '',
    promptPayIdKind: p.promptPayIdKind ?? '',
  }
}

export const apartmentProfileApi = {
  async fetch(apartmentId: string): Promise<ApartmentProfile | null> {
    const res = await api<{ profile: Partial<ApartmentProfile> | null }>(
      `/apartments/${apartmentId}/profile`,
    )
    return fromServerProfile(res.profile ?? null)
  },
  async save(apartmentId: string, p: ApartmentProfile): Promise<ApartmentProfile> {
    const res = await api<{ profile: Partial<ApartmentProfile> }>(
      `/apartments/${apartmentId}/profile`,
      {
        method: 'PUT',
        body: JSON.stringify({
          businessName: p.businessName,
          address: p.address,
          contactLine: p.contactLine,
          logoDataUrl: p.logoDataUrl,
          logoSize: p.logoSize,
          bankAccountName: p.bankAccountName,
          bankAccountNameEn: p.bankAccountNameEn,
          bankAccountNumber: p.bankAccountNumber,
          bankName: p.bankName,
          bankId: p.bankId,
          qrDataUrl: p.qrDataUrl,
          qrCaption: p.qrCaption,
        }),
      },
    )
    // Same normalization as fetch — the PUT response omits empty fields too.
    return fromServerProfile(res.profile) ?? EMPTY_PROFILE
  },
}

// The shared string fields a template may carry (subset varies per template).
const SHARED_STR_KEYS = [
  'businessName', 'address', 'contactLine', 'logoDataUrl',
  'bankAccountName', 'bankAccountNameEn', 'bankAccountNumber', 'bankName', 'bankId',
  'qrDataUrl', 'qrCaption',
] as const

// pickSharedFromTemplate extracts the shared fields THIS template carries, so a
// page's Save can push them into the shared profile (merged over the current
// profile — fields the template doesn't have are left untouched).
export function pickSharedFromTemplate(
  tpl: Record<string, unknown>,
): Partial<ApartmentProfile> {
  const out: Record<string, unknown> = {}
  for (const k of SHARED_STR_KEYS) {
    if (k in tpl) out[k] = (tpl[k] as string) ?? ''
  }
  if ('logoSize' in tpl) out.logoSize = (tpl.logoSize as number) ?? 0
  return out as Partial<ApartmentProfile>
}

// blankSharedFields returns a copy of the template with its shared fields cleared,
// so the saved template holds NO shared data and always inherits from the profile
// (editing shared info on any page then propagates everywhere).
export function blankSharedFields<T extends Record<string, unknown>>(tpl: T): T {
  const out: Record<string, unknown> = { ...tpl }
  for (const k of SHARED_STR_KEYS) {
    if (k in out) out[k] = ''
  }
  if ('logoSize' in out) out.logoSize = 0
  if ('promptPayId' in out) out.promptPayId = ''
  if ('promptPayIdKind' in out) out.promptPayIdKind = ''
  return out as T
}

// applyProfile fills a template's blank shared fields from the profile, mirroring
// the backend MergeProfile — used by the template pages so their live previews
// show the inherited values. A non-empty template field wins (override).
export function applyProfile<T>(
  tpl: T,
  profile: ApartmentProfile | null | undefined,
): T {
  if (!profile) return tpl
  const out: Record<string, unknown> = { ...(tpl as Record<string, unknown>) }
  const inherit = (key: keyof ApartmentProfile) => {
    // `?? ''` matters: the API omits empty fields (Go `omitempty`), and since
    // the migration blanks the template's shared fields, EVERY one of them now
    // resolves through here. Writing `undefined` produced a crash on the first
    // `.trim()` in BillTemplatePage.
    if (key in out && !out[key as string]) out[key as string] = profile[key] ?? ''
  }
  ;(['businessName', 'address', 'contactLine', 'bankAccountName', 'bankAccountNameEn',
    'bankAccountNumber', 'bankName', 'bankId'] as (keyof ApartmentProfile)[]).forEach(inherit)
  // Logo + its size travel together. Do NOT gate the size on the template's own
  // logoSize being falsy: billTemplate's fromServer coerces a stored 0 into its
  // 64px default, and blankSharedFields stores exactly 0 so the template
  // inherits — so the template's size is ALWAYS truthy and the profile's size
  // would never be applied. That's what made the logo-size control look broken:
  // the chosen value saved to the profile fine, but the page always redisplayed 64.
  if ('logoDataUrl' in out && !out.logoDataUrl) {
    out.logoDataUrl = profile.logoDataUrl ?? ''
    if (profile.logoSize) out.logoSize = profile.logoSize
  }
  // QR + PromptPay travel together: only inherit when the template has no QR.
  // Same `?? ''` discipline as `inherit` — promptPayId/Kind are `omitempty`.
  if ('qrDataUrl' in out && !out.qrDataUrl) {
    out.qrDataUrl = profile.qrDataUrl ?? ''
    if (!out.qrCaption) out.qrCaption = profile.qrCaption ?? ''
    if ('promptPayId' in out && !out.promptPayId) out.promptPayId = profile.promptPayId ?? ''
    if ('promptPayIdKind' in out && !out.promptPayIdKind) out.promptPayIdKind = profile.promptPayIdKind ?? ''
  }
  return out as T
}
