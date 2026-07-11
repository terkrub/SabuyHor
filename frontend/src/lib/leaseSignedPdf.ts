// Produce the downloadable signed PDF for a PDF-mode lease contract by
// stamping the stored signatures into their placed fields. Shared by the
// tenant sign page (post-sign download) and the owner contracts page.
import { leaseFieldText, type LeaseContract } from './leaseContract'
import { pdfBytesToBlobUrl, stampSignaturesToPdf } from './leasePdf'

/** Build the text-to-stamp map: autofill fields resolve from the contract's
 *  own data; input fields use the tenant's captured values. */
export function buildLeaseFieldTexts(contract: LeaseContract): Record<string, string> {
  const out: Record<string, string> = {}
  for (const f of contract.pdfSnapshot?.signatureFields ?? []) {
    if ((f.type ?? 'signature') === 'signature') continue
    const text = leaseFieldText(contract, f)
    if (text) out[f.id] = text
  }
  return out
}

function evidenceCaption(contract: LeaseContract): string | undefined {
  if (!contract.signedAt) return undefined
  const when = new Date(contract.signedAt)
  const stamp = Number.isNaN(when.getTime())
    ? contract.signedAt
    : `${when.toISOString().slice(0, 16).replace('T', ' ')} UTC`
  const hash = (contract.contentHash || '').slice(0, 10)
  return `e-signed ${stamp}  #${hash}`
}

/** Stamp signatures into the placed fields → signed PDF bytes (or null when
 *  the contract isn't PDF-mode / has no document). */
export async function buildSignedLeasePdfBytes(
  contract: LeaseContract,
): Promise<Uint8Array | null> {
  const snap = contract.pdfSnapshot
  if (!snap?.pdfDataUrl || !snap.signatureFields?.length) return null
  return stampSignaturesToPdf({
    pdfDataUrl: snap.pdfDataUrl,
    fields: snap.signatureFields,
    tenantSignatureDataUrl: contract.tenantSignatureDataUrl,
    ownerSignatureDataUrl: contract.headerSnapshot.ownerSignatureDataUrl,
    fieldTexts: buildLeaseFieldTexts(contract),
    caption: evidenceCaption(contract),
  })
}

/** Build + trigger a browser download of the signed PDF. */
export async function downloadSignedLeasePdf(contract: LeaseContract): Promise<void> {
  const bytes = await buildSignedLeasePdfBytes(contract)
  if (!bytes) throw new Error('ไม่มีไฟล์ PDF สำหรับสัญญานี้')
  const url = pdfBytesToBlobUrl(bytes)
  const a = document.createElement('a')
  a.href = url
  a.download = `${contract.contractNumber || 'lease'}-signed.pdf`
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 4000)
}
