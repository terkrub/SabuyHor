// Client-side PromptPay-ID extraction so the bill-template page can
// show owners what the system reads from their uploaded QR *before*
// they hit save. Mirrors the Go helper in backend/helpers/promptpay.go
// so behaviour stays consistent across server + client.
//
// Pipeline:
//   1. decode the QR image with jsqr → raw EMV TLV string
//   2. walk the TLV tree, find Merchant Account Information template
//      (tag 29 or 30) with the PromptPay AID
//   3. read sub-tag 01 (mobile) / 02 (national ID) / 03 (e-wallet) and
//      normalise the value
//
// All work happens off the main thread except the decode step, which is
// fast enough on a 300×300 QR (resized on upload) that we don't bother
// with a worker.

import jsQR from 'jsqr'

export type PromptPayKind = 'mobile' | 'national_id' | 'ewallet'

export type PromptPayInfo = {
  kind: PromptPayKind
  /** Mobiles are returned as `0881234567` (leading 0, no country code). */
  value: string
  /** Original value as encoded in the QR — useful for debugging. */
  raw: string
}

/** Decode a QR image (data URL or HTMLImageElement) and extract any
 *  PromptPay payload inside. Returns null when there's no QR, or the
 *  QR isn't a PromptPay (e.g. a website URL). */
export async function extractPromptPayFromDataUrl(
  dataUrl: string,
): Promise<PromptPayInfo | null> {
  const img = await loadImage(dataUrl)
  const canvas = document.createElement('canvas')
  canvas.width = img.naturalWidth
  canvas.height = img.naturalHeight
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  ctx.drawImage(img, 0, 0)
  const imageData = ctx.getImageData(0, 0, canvas.width, canvas.height)
  const qr = jsQR(imageData.data, imageData.width, imageData.height, {
    inversionAttempts: 'attemptBoth',
  })
  if (!qr || !qr.data) return null
  return extractPromptPayFromText(qr.data)
}

/** Parse the EMVCo TLV string and return the PromptPay payload, or null
 *  when this isn't a PromptPay QR. */
export function extractPromptPayFromText(text: string): PromptPayInfo | null {
  const top = decodeTlv(text)
  if (!top) return null
  for (const tag of ['29', '30']) {
    const body = top.get(tag)
    if (!body) continue
    const inner = decodeTlv(body)
    if (!inner) continue
    // AID check — Bank of Thailand assigns A000000677010111 to PromptPay.
    // Some QR encoders skip it, so we don't hard-fail when missing.
    const aid = inner.get('00')
    if (aid && !aid.startsWith('A0000006770101')) continue
    const mobile = inner.get('01')
    if (mobile) {
      return { kind: 'mobile', value: normaliseThaiMobile(mobile), raw: mobile }
    }
    const nid = inner.get('02')
    if (nid) return { kind: 'national_id', value: nid, raw: nid }
    const ewallet = inner.get('03')
    if (ewallet) return { kind: 'ewallet', value: ewallet, raw: ewallet }
  }
  return null
}

// ─── Internals ──────────────────────────────────────────────────────────

function decodeTlv(s: string): Map<string, string> | null {
  const out = new Map<string, string>()
  let i = 0
  while (i < s.length) {
    if (i + 4 > s.length) return null
    const tag = s.slice(i, i + 2)
    const lenStr = s.slice(i + 2, i + 4)
    const len = Number(lenStr)
    if (!Number.isFinite(len) || lenStr.length !== 2) return null
    const start = i + 4
    const end = start + len
    if (end > s.length) return null
    out.set(tag, s.slice(start, end))
    i = end
  }
  return out
}

function normaliseThaiMobile(v: string): string {
  // EMV-encoded MSISDN: "0066" + 9-digit mobile w/o leading zero.
  // Strip the country code and put the leading "0" back.
  if (v.startsWith('0066') && v.length > 4) {
    return '0' + v.slice(4)
  }
  return v
}

function loadImage(src: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image()
    img.onload = () => resolve(img)
    img.onerror = (e) => reject(new Error(`load qr image failed: ${String(e)}`))
    img.src = src
  })
}
