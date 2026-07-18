// Phone display + input helpers. Identity is stored canonical E.164
// ("+66XXXXXXXXX"); we show it to Thai users in the familiar "0XX-XXX-XXXX" form.

/** Format an E.164 (or local) Thai number for display: "+66891234567" → "089-123-4567". */
export function formatThaiPhone(raw: string | undefined | null): string {
  if (!raw) return ''
  const digits = raw.replace(/[^\d]/g, '')
  let nat = digits
  if (nat.startsWith('66')) nat = nat.slice(2)
  else if (nat.startsWith('0')) nat = nat.slice(1)
  if (nat.length !== 9) return raw // not a Thai mobile — show as-is
  const local = '0' + nat
  return `${local.slice(0, 3)}-${local.slice(3, 6)}-${local.slice(6)}`
}

/** Light client-side check so the form can validate before hitting the server.
 *  The backend's NormalizePhone is the source of truth. */
export function isLikelyThaiMobile(raw: string): boolean {
  const digits = raw.replace(/[^\d]/g, '')
  let nat = digits
  if (nat.startsWith('66')) nat = nat.slice(2)
  else if (nat.startsWith('0')) nat = nat.slice(1)
  return /^[689]\d{8}$/.test(nat)
}
