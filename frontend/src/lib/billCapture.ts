/**
 * Capture a bill DOM node to PNG + PDF data URLs so the backend can attach
 * them to LINE messages. Reuses the same html2canvas-pro / jsPDF stack
 * already used for the download-PDF flow in pdfExport.ts.
 */

import html2canvas from 'html2canvas-pro'
import jsPDF from 'jspdf'

const A4_W_MM = 210
const A4_H_MM = 297
// A4 portrait pixel width at 96 DPI. We always render the bill at this
// width before capture so the resulting image looks the same regardless
// of the user's screen size.
const TARGET_WIDTH_PX = 794
const SCALE = 2

export type BillCapture = {
  /** PNG `data:image/png;base64,...` URL of the rendered bill page. */
  pngDataUrl: string
  /** PDF `data:application/pdf;base64,...` URL — same content, file-sized. */
  pdfDataUrl: string
  /** Width of the canvas in pixels (for diagnostics / file-size reporting). */
  pixelWidth: number
  pixelHeight: number
}

/**
 * Render a bill page to a canvas at full A4 portrait width, regardless of
 * the user's viewport. We clone the node into a fixed-width offscreen
 * container and pass `windowWidth: 1280` to html2canvas so Tailwind `sm:*`
 * media queries (>=640px) apply during the capture. Without this, mobile
 * users get a captured image with the table cropped on the right and
 * smaller mobile text sizes baked in.
 */
export async function renderPageToCanvas(node: HTMLElement): Promise<HTMLCanvasElement> {
  const offscreen = document.createElement('div')
  // `absolute; left: -99999px` keeps the element offscreen but in flow,
  // so it has real dimensions for html2canvas to measure. Avoids the
  // pitfalls of display:none / visibility:hidden / transform-based hiding.
  offscreen.style.position = 'absolute'
  offscreen.style.left = '-99999px'
  offscreen.style.top = '0'
  offscreen.style.width = `${TARGET_WIDTH_PX}px`
  offscreen.style.background = '#ffffff'

  const clone = node.cloneNode(true) as HTMLElement
  clone.style.width = `${TARGET_WIDTH_PX}px`
  clone.style.maxWidth = 'none'
  clone.style.margin = '0'
  // The screen-only drop shadow is meaningless in a PDF and bloats the
  // raster a tiny amount.
  clone.style.boxShadow = 'none'

  offscreen.appendChild(clone)
  document.body.appendChild(offscreen)

  try {
    return await html2canvas(clone, {
      scale: SCALE,
      useCORS: true,
      backgroundColor: '#ffffff',
      logging: false,
      // Force desktop media queries (Tailwind `sm:` >= 640px) to evaluate
      // truthy during capture. Width must be > the largest sm/md breakpoint
      // we use; 1280 covers everything safely.
      windowWidth: 1280,
      windowHeight: 1800,
    })
  } finally {
    document.body.removeChild(offscreen)
  }
}

/**
 * Render `node` to PNG (for LINE Flex hero) and PDF (for the download
 * button). Both data URLs are returned in one go because the canvas is the
 * shared expensive step.
 *
 * `node` must be a single bill page — typically the `.pdf-page` element
 * inside `BillPrintView`.
 */
export async function captureBill(node: HTMLElement): Promise<BillCapture> {
  const canvas = await renderPageToCanvas(node)

  const pngDataUrl = canvas.toDataURL('image/png')

  // PDF — same A4 portrait layout as pdfExport.ts so the download looks
  // identical to what the owner sees in the print view.
  const imgW = A4_W_MM
  const imgH = (canvas.height / canvas.width) * A4_W_MM
  const pageH = Math.min(imgH, A4_H_MM)
  const pdf = new jsPDF({ unit: 'mm', format: 'a4', orientation: 'portrait' })
  pdf.addImage(canvas.toDataURL('image/jpeg', 0.92), 'JPEG', 0, 0, imgW, pageH, undefined, 'FAST')
  const pdfDataUrl = pdf.output('datauristring')

  return {
    pngDataUrl,
    pdfDataUrl,
    pixelWidth: canvas.width,
    pixelHeight: canvas.height,
  }
}
