/**
 * Capture a bill DOM node to PNG + PDF data URLs so the backend can attach
 * them to LINE messages. Reuses the same html2canvas-pro / jsPDF stack
 * already used for the download-PDF flow in pdfExport.ts.
 */

import html2canvas from 'html2canvas-pro'
import jsPDF from 'jspdf'

const A4_W_MM = 210
const A4_H_MM = 297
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
 * Render `node` to PNG (for LINE Flex hero) and PDF (for the download
 * button). Both data URLs are returned in one go because the canvas is the
 * shared expensive step.
 *
 * `node` must be a single bill page — typically the `.pdf-page` element
 * inside `BillPrintView`. Pass an offscreen-rendered copy if you don't
 * want to interrupt the user's view.
 */
export async function captureBill(node: HTMLElement): Promise<BillCapture> {
  const canvas = await html2canvas(node, {
    scale: SCALE,
    useCORS: true,
    allowTaint: true,
    logging: false,
    backgroundColor: '#ffffff',
  })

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
