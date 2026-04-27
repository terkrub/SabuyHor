/**
 * PDF Export using html2canvas-pro + jsPDF.
 *
 * html2canvas-pro is a maintained fork of html2canvas that adds native
 * support for modern CSS color functions (oklch, oklab, color(), etc.),
 * fixing the "Attempting to parse an unsupported color function" error
 * that appears with Tailwind CSS v4+.
 */

import html2canvas from 'html2canvas-pro'
import jsPDF from 'jspdf'
import JSZip from 'jszip'
import { saveAs } from 'file-saver'

const A4_W_MM = 210
const A4_H_MM = 297
const SCALE = 2

export async function exportBillsToPdf(
  containerEl: HTMLElement,
  filenames: string[],
  zipFilename?: string
): Promise<void> {
  let pages = Array.from(containerEl.querySelectorAll<HTMLElement>('.pdf-page'))
  if (pages.length === 0) pages = [containerEl]

  // If there's only 1 page, download it directly
  if (pages.length === 1) {
    const page = pages[0]
    const canvas = await html2canvas(page, {
      scale: SCALE,
      useCORS: true,
      allowTaint: true,
      logging: false,
      backgroundColor: '#ffffff',
    })

    const imgData = canvas.toDataURL('image/jpeg', 0.92)
    const imgW = A4_W_MM
    const imgH = (canvas.height / canvas.width) * A4_W_MM
    const pageH = Math.min(imgH, A4_H_MM)

    const pdf = new jsPDF({ unit: 'mm', format: 'a4', orientation: 'portrait' })
    pdf.addImage(imgData, 'JPEG', 0, 0, imgW, pageH, undefined, 'FAST')
    
    const filename = filenames[0] || `bill-1.pdf`
    pdf.save(filename)
    return
  }

  // If there are multiple pages, zip them together to avoid multiple download popups
  const zip = new JSZip()
  
  for (let i = 0; i < pages.length; i++) {
    const page = pages[i]

    const canvas = await html2canvas(page, {
      scale: SCALE,
      useCORS: true,
      allowTaint: true,
      logging: false,
      backgroundColor: '#ffffff',
    })

    const imgData = canvas.toDataURL('image/jpeg', 0.92)
    const imgW = A4_W_MM
    const imgH = (canvas.height / canvas.width) * A4_W_MM
    const pageH = Math.min(imgH, A4_H_MM)

    const pdf = new jsPDF({ unit: 'mm', format: 'a4', orientation: 'portrait' })
    pdf.addImage(imgData, 'JPEG', 0, 0, imgW, pageH, undefined, 'FAST')
    
    // Get PDF as ArrayBuffer and add to zip
    const pdfOutput = pdf.output('arraybuffer')
    const filename = filenames[i] || `bill-${i + 1}.pdf`
    zip.file(filename, pdfOutput)
  }

  // Generate zip file and download it
  const zipContent = await zip.generateAsync({ type: 'blob' })
  saveAs(zipContent, zipFilename || `bills-${pages.length}-rooms.zip`)
}
