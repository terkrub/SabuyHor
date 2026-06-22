// Shared image helpers for upload fields (logo / QR). Used by the bill-template
// page (owner's payment QR) and the admin config page (SabaiHor's receiving QR)
// so both resize + handle uploads identically.

export function fileToDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as string)
    reader.onerror = reject
    reader.readAsDataURL(file)
  })
}

/** Downscale a data-URL image to fit maxW×maxH (keeping aspect), returning a
 *  PNG data URL. Small images pass through untouched. */
export function resizeImage(dataUrl: string, maxW = 200, maxH = 200): Promise<string> {
  return new Promise((resolve) => {
    const img = new Image()
    img.onload = () => {
      let w = img.width
      let h = img.height
      if (w > maxW || h > maxH) {
        const r = Math.min(maxW / w, maxH / h)
        w = Math.round(w * r)
        h = Math.round(h * r)
      }
      const c = document.createElement('canvas')
      c.width = w
      c.height = h
      c.getContext('2d')!.drawImage(img, 0, 0, w, h)
      resolve(c.toDataURL('image/png', 0.85))
    }
    img.src = dataUrl
  })
}
