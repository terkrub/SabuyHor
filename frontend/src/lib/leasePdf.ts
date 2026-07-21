// PDF helpers for the "upload your own contract" lease flow.
//
// Two jobs, both lazy so the heavy libraries only load on the two pages that
// need them (the owner's field-placement editor and the tenant's sign page):
//   - render a PDF page to a <canvas> for on-screen viewing (pdf.js)
//   - stamp the drawn signature(s) into the placed fields, producing a signed
//     PDF (pdf-lib)
//
// The pdf.js worker is bundled INLINE (Vite base64-embeds it into this chunk)
// rather than emitted as a separate `.mjs` file. This deliberately avoids the
// classic prod bug where a static host serves `.mjs` as application/octet-
// stream — browsers reject that for module scripts and pdf.js falls back to a
// broken "fake worker" ("อ่านไฟล์ PDF ไม่สำเร็จ"). Inline = no separate fetch,
// no Content-Type dependency, and it works identically in dev and prod. The
// multi-hundred-KB pdfjs / pdf-lib bundles are still dynamic-imported inside
// the functions so they never touch the main app chunk.
import PdfWorker from './pdfWorkerEntry?worker&inline'
import type { LeaseSignatureField } from './leaseContract'
import { extractGraphicsFromOpList, type PdfPageText } from './pdfBlankDetect'
import { installPdfjsCompat } from './pdfjsCompat'

/** Decode a `data:...;base64,xxx` URL into raw bytes. */
export function dataUrlToBytes(dataUrl: string): Uint8Array {
  const comma = dataUrl.indexOf(',')
  const base64 = comma >= 0 ? dataUrl.slice(comma + 1) : dataUrl
  const bin = atob(base64)
  const bytes = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i)
  return bytes
}

/**
 * Round-trip a PNG data URL through a canvas to produce a byte layout
 * pdf-lib's PNG decoder accepts (its UPNG chokes on some browser PNGs).
 * Alpha is preserved. Falls back to the original URL if anything fails.
 */
export async function reencodePng(dataUrl: string): Promise<string> {
  try {
    const img = new Image()
    img.src = dataUrl
    await img.decode()
    const w = img.naturalWidth || img.width
    const h = img.naturalHeight || img.height
    if (!w || !h) return dataUrl
    const canvas = document.createElement('canvas')
    canvas.width = w
    canvas.height = h
    const ctx = canvas.getContext('2d')
    if (!ctx) return dataUrl
    ctx.drawImage(img, 0, 0)
    return canvas.toDataURL('image/png')
  } catch {
    return dataUrl
  }
}

/** Read a File into a `data:application/pdf;base64,...` URL. */
export function fileToDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(reader.error ?? new Error('read failed'))
    reader.readAsDataURL(file)
  })
}

let pdfjsPromise: Promise<typeof import('pdfjs-dist')> | null = null
async function getPdfjs() {
  if (!pdfjsPromise) {
    // Before pdf.js runs anywhere: Safari (any version, incl. iPadOS 26) and
    // Chrome/WebView < 124 lack ReadableStream async iteration, which
    // getTextContent relies on — without this, blank detection dies on every
    // page with "TypeError: undefined is not a function".
    installPdfjsCompat()
    pdfjsPromise = import('pdfjs-dist').then((m) => {
      // One shared inline worker for the whole session. pdf.js multiplexes
      // multiple documents over a single workerPort, so this serves every
      // render + stamp. NOTE: because the port is shared, callers must NOT
      // call loadingTask.destroy() (that tears the worker down for everyone —
      // see the render helpers, which use doc.cleanup() instead).
      m.GlobalWorkerOptions.workerPort = new PdfWorker()
      return m
    })
  }
  return pdfjsPromise
}

export type RenderedPage = {
  canvas: HTMLCanvasElement
  /** CSS pixel size the canvas is drawn at (device-pixel-scaled internally). */
  cssWidth: number
  cssHeight: number
}

/**
 * Render one page (1-based) of a PDF data URL to a fresh canvas fitted to
 * `targetCssWidth`. Uses devicePixelRatio for crispness. Returns the canvas
 * plus its CSS size so the caller can overlay absolutely-positioned fields.
 */
export async function renderPdfPage(
  pdfDataUrl: string,
  pageNumber: number,
  targetCssWidth: number,
): Promise<RenderedPage> {
  const pdfjs = await getPdfjs()
  const doc = await pdfjs.getDocument({ data: dataUrlToBytes(pdfDataUrl) }).promise
  try {
    const page = await doc.getPage(pageNumber)
    const base = page.getViewport({ scale: 1 })
    const scale = targetCssWidth / base.width
    const dpr = Math.min(window.devicePixelRatio || 1, 2)
    const viewport = page.getViewport({ scale: scale * dpr })

    const canvas = document.createElement('canvas')
    canvas.width = Math.ceil(viewport.width)
    canvas.height = Math.ceil(viewport.height)
    const cssWidth = viewport.width / dpr
    const cssHeight = viewport.height / dpr
    canvas.style.width = `${cssWidth}px`
    canvas.style.height = `${cssHeight}px`

    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('canvas 2d context unavailable')
    await page.render({ canvasContext: ctx, viewport, canvas }).promise
    return { canvas, cssWidth, cssHeight }
  } finally {
    // Free page/font resources but keep the SHARED worker alive (destroy()
    // would tear it down for every other render).
    void doc.cleanup()
  }
}

/** Number of pages in a PDF data URL. */
export async function getPdfPageCount(pdfDataUrl: string): Promise<number> {
  const pdfjs = await getPdfjs()
  const doc = await pdfjs.getDocument({ data: dataUrlToBytes(pdfDataUrl) }).promise
  try {
    return doc.numPages
  } finally {
    void doc.cleanup()
  }
}

export type StampInput = {
  /** Original contract PDF (data URL). */
  pdfDataUrl: string
  fields: LeaseSignatureField[]
  /** Tenant's drawn signature PNG — stamped into every signature field with
   *  role==='tenant'. */
  tenantSignatureDataUrl?: string
  /** Owner's signature PNG — stamped into every signature field with role==='owner'. */
  ownerSignatureDataUrl?: string
  /** Text to stamp into autofill/input fields, keyed by field id. Rendered to
   *  an image (browser Thai font) so pdf-lib never needs a Thai font. */
  fieldTexts?: Record<string, string>
  /** Optional tiny caption drawn under each stamped signature (ASCII only —
   *  pdf-lib's built-in fonts don't cover Thai). e.g. the signed date + hash. */
  caption?: string
}

/**
 * Render text onto a canvas sized to the box aspect ratio and return a PNG
 * data URL. Because the canvas matches the box aspect, the aspect-fit stamp
 * fills the box exactly. Uses the browser's Thai-capable font, so Thai text
 * stamps into the PDF without embedding a font in pdf-lib.
 */
function renderTextToPng(text: string, boxAspect: number): string | null {
  const t = (text ?? '').trim()
  if (!t) return null
  // Fixed render height; width follows the box aspect. Cap aspect so a very
  // wide/thin box doesn't blow up the canvas.
  const H = 96
  const W = Math.max(24, Math.min(4000, Math.round(H * Math.max(0.2, boxAspect))))
  const canvas = document.createElement('canvas')
  canvas.width = W
  canvas.height = H
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  const family = '"Sarabun","Noto Sans Thai","Prompt","Tahoma",sans-serif'
  // Shrink font until the text fits the width (leave small padding). 0.5 of
  // the box height matches the on-screen viewer size, so the downloaded PDF
  // looks like what the tenant saw.
  let size = Math.floor(H * 0.5)
  const padX = 4
  for (; size >= 8; size -= 2) {
    ctx.font = `${size}px ${family}`
    if (ctx.measureText(t).width <= W - padX * 2) break
  }
  ctx.font = `${size}px ${family}`
  ctx.fillStyle = '#111111'
  ctx.textBaseline = 'middle'
  ctx.textAlign = 'left'
  ctx.fillText(t, padX, H / 2)
  return canvas.toDataURL('image/png')
}

/**
 * Stamp the signature image(s) into the placed fields and return the signed
 * PDF bytes. Normalised (top-left) field coords are converted to pdf-lib's
 * bottom-left point space; each signature is scaled to fit its box preserving
 * aspect ratio and centered.
 */
export async function stampSignaturesToPdf(input: StampInput): Promise<Uint8Array> {
  const { PDFDocument, StandardFonts, rgb, degrees } = await import('pdf-lib')
  const pdf = await PDFDocument.load(dataUrlToBytes(input.pdfDataUrl))
  const pages = pdf.getPages()

  const embedPng = async (dataUrl?: string) => {
    if (!dataUrl) return null
    // pdf-lib's built-in PNG decoder (UPNG) throws "offset is out of bounds"
    // on many browser-produced PNGs — including the transparent stroke PNGs
    // the SignaturePad emits. Re-encoding through a canvas normalises the
    // byte layout into a form pdf-lib reliably decodes, preserving alpha.
    const clean = await reencodePng(dataUrl)
    return pdf.embedPng(dataUrlToBytes(clean))
  }
  const tenantImg = await embedPng(input.tenantSignatureDataUrl)
  const ownerImg = await embedPng(input.ownerSignatureDataUrl)

  const captionFont = input.caption ? await pdf.embedFont(StandardFonts.Helvetica) : null
  const captionColor = rgb(0.5, 0.5, 0.5)

  for (const f of input.fields) {
    const page = pages[f.page - 1]
    if (!page) continue
    const type = f.type ?? 'signature'

    // Resolve what to stamp: a signature image, or text rendered to an image.
    let img: Awaited<ReturnType<typeof embedPng>> = null
    let isText = false
    if (type === 'signature') {
      img = f.role === 'owner' ? ownerImg : tenantImg
    } else {
      const text = input.fieldTexts?.[f.id]
      if (text && text.trim()) {
        const aspect = f.h > 0 ? f.w / f.h : 4
        const png = renderTextToPng(text, aspect)
        img = await embedPng(png ?? undefined)
        isText = true
      }
    }
    if (!img) continue

    // pdfjs renders (and our overlays are placed) in the page's VISUAL frame:
    // the CropBox content rotated by /Rotate. pdf-lib draws in the UNROTATED
    // MediaBox/CropBox space with a bottom-left origin. Map the field from
    // visual space → page space so the stamped signature lands exactly where
    // the box was drawn on screen, and rotate the image so it reads upright.
    const crop = page.getCropBox() // {x,y,width,height} in unrotated page space
    const rot = ((page.getRotation().angle % 360) + 360) % 360
    const swap = rot === 90 || rot === 270
    const vw = swap ? crop.height : crop.width
    const vh = swap ? crop.width : crop.height

    // Fitted, centered signature rect in visual coordinates (y-down, origin at
    // the visible box's top-left).
    const boxVW = f.w * vw
    const boxVH = f.h * vh
    const s = Math.min(boxVW / img.width, boxVH / img.height)
    const dw = img.width * s
    const dh = img.height * s
    const visLeft = f.x * vw + (boxVW - dw) / 2
    const visTop = f.y * vh + (boxVH - dh) / 2

    // Origin + basis vectors mapping visual (x-right, y-down) → page space
    // (x-right, y-up), per /Rotate. O is the page-space point of the visual
    // top-left corner; ex/ey are page deltas per visual x / y-down unit.
    const X = crop.x
    const Y = crop.y
    const CW = crop.width
    const CH = crop.height
    let O: [number, number], ex: [number, number], ey: [number, number]
    switch (rot) {
      case 90:
        O = [X, Y]; ex = [0, 1]; ey = [1, 0]; break
      case 180:
        O = [X + CW, Y]; ex = [-1, 0]; ey = [0, 1]; break
      case 270:
        O = [X + CW, Y + CH]; ex = [0, -1]; ey = [-1, 0]; break
      default: // 0
        O = [X, Y + CH]; ex = [1, 0]; ey = [0, -1]
    }
    // Image's content bottom-left corner in visual coords, then → page space.
    const anchorVX = visLeft
    const anchorVY = visTop + dh
    const px = O[0] + anchorVX * ex[0] + anchorVY * ey[0]
    const py = O[1] + anchorVX * ex[1] + anchorVY * ey[1]

    // Image local +x → ex, local +y(up) → -ey: rotate CCW by `rot`.
    page.drawImage(img, { x: px, y: py, width: dw, height: dh, rotate: degrees(rot) })

    // Evidence caption only under the (signature) fields, not text fields.
    if (captionFont && input.caption && !isText) {
      const size = 6
      // Caption baseline just below the box, same visual→page mapping.
      const capVX = f.x * vw
      const capVY = f.y * vh + f.h * vh + size
      page.drawText(input.caption, {
        x: O[0] + capVX * ex[0] + capVY * ey[0],
        y: O[1] + capVX * ex[1] + capVY * ey[1],
        size,
        font: captionFont,
        color: captionColor,
        rotate: degrees(rot),
      })
    }
  }

  return pdf.save()
}

/**
 * Verify a PDF can actually be stamped later (pdf-lib refuses encrypted /
 * password-protected / malformed PDFs). pdf.js is more permissive and would
 * render such a file in the editor, only to fail at sign/download time — so we
 * gate at upload instead. Returns a Thai error string, or null when OK.
 */
export async function checkStampablePdf(pdfDataUrl: string): Promise<string | null> {
  try {
    const { PDFDocument } = await import('pdf-lib')
    // Default load() throws on encrypted PDFs (we do NOT pass ignoreEncryption).
    await PDFDocument.load(dataUrlToBytes(pdfDataUrl))
    return null
  } catch {
    return 'ไฟล์ PDF นี้มีการเข้ารหัส/ป้องกันด้วยรหัสผ่าน หรือไฟล์เสียหาย — กรุณาบันทึกเป็น PDF ปกติแล้วอัปโหลดใหม่'
  }
}

/** Turn signed PDF bytes into a Blob URL for preview / download. */
export function pdfBytesToBlobUrl(bytes: Uint8Array): string {
  const blob = new Blob([bytes as BlobPart], { type: 'application/pdf' })
  return URL.createObjectURL(blob)
}

/**
 * Extract every page's text runs (with positions) for blank-detection.
 * Feed the result to pdfBlankDetect.detectBlanks — kept separate so the
 * detection algorithm stays pure and testable outside a browser.
 */
/** name+message of anything throwable — for warning lines, no stack. */
function briefErr(e: unknown): string {
  if (e instanceof Error) return `${e.name}: ${e.message}`
  try {
    return JSON.stringify(e)
  } catch {
    return String(e)
  }
}

export async function extractPdfTextPages(
  pdfDataUrl: string,
): Promise<{ pages: PdfPageText[]; warnings: string[] }> {
  const pdfjs = await getPdfjs()
  const doc = await pdfjs.getDocument({ data: dataUrlToBytes(pdfDataUrl) }).promise
  // Every suppressed failure is recorded, not just logged: on an iPad the
  // console is unreachable, and the ORIGINAL error behind a degraded (or
  // failed) detection is exactly what a device report needs.
  const warnings: string[] = []
  try {
    const pages: PdfPageText[] = []
    let lastErr: unknown = null
    for (let p = 1; p <= doc.numPages; p++) {
      // Per-page resilience: one unreadable page must not kill detection for
      // the whole document — skip it and keep going.
      try {
        const page = await doc.getPage(p)
        const vp = page.getViewport({ scale: 1 })
        const tc = await page.getTextContent()
        const pageOut: PdfPageText = {
          page: p,
          pageWidth: vp.width,
          pageHeight: vp.height,
          items: (tc.items as Array<Record<string, unknown>>)
            .filter((i) => typeof i.str === 'string')
            .map((i) => ({
              str: i.str as string,
              transform: i.transform as number[],
              width: (i.width as number) ?? 0,
            })),
        }
        // Graphics are STRICTLY OPTIONAL. getOperatorList compiles the page's
        // fonts and can reject where plain rendering succeeds (e.g. a PDF
        // referencing non-embedded base-14 fonts with no standardFontDataUrl
        // configured, and engine differences on iOS Safari). Losing it only
        // loses drawn-line/table detection — the dotted/underscore text runs,
        // which are the vast majority of Thai contract blanks, still detect.
        // Failing the WHOLE feature over the enhancement layer is what put
        // "ตรวจหาช่องว่างไม่สำเร็จ" on the owner's iPad.
        try {
          const ops = await page.getOperatorList()
          const gfx = extractGraphicsFromOpList(
            ops as { fnArray: number[]; argsArray: unknown[] },
            pdfjs.OPS as unknown as Record<string, number>,
            vp.width,
            vp.height,
          )
          pageOut.lines = gfx.lines
          pageOut.vlines = gfx.vlines
          pageOut.boxes = gfx.boxes
        } catch (gfxErr) {
          console.warn(`[blank-detect] graphics skipped on page ${p}:`, gfxErr)
          warnings.push(`หน้า ${p} (กราฟิก/ตาราง ถูกข้าม): ${briefErr(gfxErr)}`)
        }
        pages.push(pageOut)
      } catch (pageErr) {
        lastErr = pageErr
        console.warn(`[blank-detect] page ${p} unreadable:`, pageErr)
        warnings.push(`หน้า ${p} (อ่านไม่ได้ ถูกข้าม): ${briefErr(pageErr)}`)
      }
    }
    if (pages.length === 0) {
      const e = lastErr instanceof Error ? lastErr : new Error('อ่านข้อความจากเอกสารไม่ได้')
      // Ride the warnings along so the error modal can show the per-page
      // originals even when the whole extraction failed.
      ;(e as Error & { detectWarnings?: string[] }).detectWarnings = warnings
      throw e
    }
    return { pages, warnings }
  } finally {
    // Shared worker port — cleanup, never destroy (see getPdfjs).
    void doc.cleanup()
  }
}
