/**
 * PDF Export using html2canvas-pro + jsPDF.
 *
 * html2canvas-pro is a maintained fork of html2canvas that adds native
 * support for modern CSS color functions (oklch, oklab, color(), etc.),
 * fixing the "Attempting to parse an unsupported color function" error
 * that appears with Tailwind CSS v4+.
 *
 * The actual page rendering goes through `renderPageToCanvas` in
 * billCapture.ts, which clones each `.pdf-page` into a fixed A4-width
 * offscreen container so mobile and desktop produce identical output.
 */

import jsPDF from 'jspdf'
import JSZip from 'jszip'
import { saveAs } from 'file-saver'
import { renderPageToCanvas } from './billCapture'

const A4_W_MM = 210
const A4_H_MM = 297

function canvasToA4Pdf(canvas: HTMLCanvasElement): jsPDF {
  const imgData = canvas.toDataURL('image/jpeg', 0.92)
  const imgW = A4_W_MM
  const imgH = (canvas.height / canvas.width) * A4_W_MM
  const pageH = Math.min(imgH, A4_H_MM)
  const pdf = new jsPDF({ unit: 'mm', format: 'a4', orientation: 'portrait' })
  pdf.addImage(imgData, 'JPEG', 0, 0, imgW, pageH, undefined, 'FAST')
  return pdf
}

export async function exportBillsToPdf(
  containerEl: HTMLElement,
  filenames: string[],
  zipFilename?: string
): Promise<void> {
  let pages = Array.from(containerEl.querySelectorAll<HTMLElement>('.pdf-page'))
  if (pages.length === 0) pages = [containerEl]

  // Single page → download directly.
  if (pages.length === 1) {
    const canvas = await renderPageToCanvas(pages[0])
    const pdf = canvasToA4Pdf(canvas)
    const filename = filenames[0] || 'bill-1.pdf'
    pdf.save(filename)
    return
  }

  // Multi-page → bundle into a zip so the browser only prompts once.
  const zip = new JSZip()
  for (let i = 0; i < pages.length; i++) {
    const canvas = await renderPageToCanvas(pages[i])
    const pdf = canvasToA4Pdf(canvas)
    const pdfOutput = pdf.output('arraybuffer')
    const filename = filenames[i] || `bill-${i + 1}.pdf`
    zip.file(filename, pdfOutput)
  }

  const zipContent = await zip.generateAsync({ type: 'blob' })
  saveAs(zipContent, zipFilename || `bills-${pages.length}-rooms.zip`)
}
