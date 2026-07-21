import { useEffect, useRef, useState } from 'react'
import { type LeaseSignatureField } from '../lib/leaseContract'
import { getPdfPageCount, renderPdfPage } from '../lib/leasePdf'

type Props = {
  pdfDataUrl: string
  fields: LeaseSignatureField[]
  /** When set, stamped into every role==='tenant' field. */
  tenantSignatureDataUrl?: string
  /** When set, stamped into every role==='owner' field. */
  ownerSignatureDataUrl?: string
  /** Resolved text for autofill/input fields, keyed by field id. */
  fieldTexts?: Record<string, string>
  /** Show dashed "เซ็นตรงนี้" placeholders for fields that have no signature
   *  yet (the tenant's pre-sign view). */
  showPlaceholders?: boolean
  maxWidth?: number
  /** Sign-page mode: `input` fields render as REAL text inputs positioned on
   *  the contract itself, so the tenant types into the document's own blanks
   *  instead of a detached form below it. */
  editableInputs?: boolean
  inputValues?: Record<string, string>
  onInputChange?: (fieldId: string, value: string) => void
  /** Field ids to outline in red (missing after a submit attempt). */
  invalidIds?: string[]
}

/**
 * On-screen viewer for an uploaded contract PDF with signature overlays.
 * Renders every page (pdf.js) and positions each placed field as an absolutely
 * positioned overlay — either the signature image (once available) or a dashed
 * placeholder. This is the display path; the downloadable signed PDF is
 * produced separately by stampSignaturesToPdf (pdf-lib).
 */
export function LeasePdfViewer({
  pdfDataUrl,
  fields,
  tenantSignatureDataUrl,
  ownerSignatureDataUrl,
  fieldTexts,
  showPlaceholders,
  maxWidth = 820,
  editableInputs,
  inputValues,
  onInputChange,
  invalidIds,
}: Props) {
  const wrapRef = useRef<HTMLDivElement | null>(null)
  const [width, setWidth] = useState(0)
  const [numPages, setNumPages] = useState(0)

  useEffect(() => {
    const el = wrapRef.current
    if (!el) return
    const ro = new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect.width ?? 0
      if (w > 0) setWidth(Math.min(w, maxWidth))
    })
    ro.observe(el)
    return () => ro.disconnect()
  }, [maxWidth])

  useEffect(() => {
    let alive = true
    if (!pdfDataUrl) return
    getPdfPageCount(pdfDataUrl)
      .then((n) => alive && setNumPages(n))
      .catch(() => alive && setNumPages(0))
    return () => {
      alive = false
    }
  }, [pdfDataUrl])

  return (
    <div ref={wrapRef} className="w-full">
      {width > 0 &&
        Array.from({ length: numPages }, (_, i) => (
          <PdfPage
            key={i + 1}
            pdfDataUrl={pdfDataUrl}
            page={i + 1}
            width={width}
            fields={fields.filter((f) => f.page === i + 1)}
            tenantSignatureDataUrl={tenantSignatureDataUrl}
            ownerSignatureDataUrl={ownerSignatureDataUrl}
            fieldTexts={fieldTexts}
            showPlaceholders={showPlaceholders}
            editableInputs={editableInputs}
            inputValues={inputValues}
            onInputChange={onInputChange}
            invalidIds={invalidIds}
          />
        ))}
    </div>
  )
}

function PdfPage({
  pdfDataUrl,
  page,
  width,
  fields,
  tenantSignatureDataUrl,
  ownerSignatureDataUrl,
  fieldTexts,
  showPlaceholders,
  editableInputs,
  inputValues,
  onInputChange,
  invalidIds,
}: {
  pdfDataUrl: string
  page: number
  width: number
  fields: LeaseSignatureField[]
  tenantSignatureDataUrl?: string
  ownerSignatureDataUrl?: string
  fieldTexts?: Record<string, string>
  showPlaceholders?: boolean
  editableInputs?: boolean
  inputValues?: Record<string, string>
  onInputChange?: (fieldId: string, value: string) => void
  invalidIds?: string[]
}) {
  const slotRef = useRef<HTMLDivElement | null>(null)
  const [size, setSize] = useState<{ w: number; h: number } | null>(null)

  useEffect(() => {
    let alive = true
    if (!width) return
    renderPdfPage(pdfDataUrl, page, width)
      .then(({ canvas, cssWidth, cssHeight }) => {
        if (!alive) return
        slotRef.current?.replaceChildren(canvas)
        setSize({ w: cssWidth, h: cssHeight })
      })
      .catch(() => {})
    return () => {
      alive = false
    }
  }, [pdfDataUrl, page, width])

  return (
    <div
      className="relative mx-auto mb-3 bg-white shadow"
      style={size ? { width: size.w, height: size.h } : { width, height: width * 1.414 }}
    >
      <div ref={slotRef} />
      {size &&
        fields.map((f) => {
          const style: React.CSSProperties = {
            position: 'absolute',
            left: `${f.x * 100}%`,
            top: `${f.y * 100}%`,
            width: `${f.w * 100}%`,
            height: `${f.h * 100}%`,
          }
          const type = f.type ?? 'signature'

          // Sign-page mode: the tenant types INTO the contract's own blank. A
          // real <input> sits exactly where the field was placed; the dashed
          // violet border marks it as fillable, red when submit found it empty.
          if (type === 'input' && editableInputs) {
            const invalid = invalidIds?.includes(f.id)
            const border = invalid ? '#e11d48' : '#7c3aed'
            return (
              <input
                key={f.id}
                type="text"
                value={inputValues?.[f.id] ?? ''}
                placeholder={f.label || 'กรอกข้อมูล'}
                onChange={(e) => onInputChange?.(f.id, e.target.value)}
                style={{
                  ...style,
                  border: `1.5px dashed ${border}`,
                  background: invalid ? 'rgba(225,29,72,0.08)' : 'rgba(124,58,237,0.08)',
                  borderRadius: 4,
                  padding: '0 3px',
                  fontSize: `clamp(9px, ${f.h * size.h * 0.55}px, 20px)`,
                  color: '#1e293b',
                  outline: 'none',
                }}
                className="focus:!border-solid"
              />
            )
          }

          // Text fields (autofill / tenant-input): show the resolved value, or
          // a dashed labelled placeholder when still empty.
          if (type !== 'signature') {
            const text = fieldTexts?.[f.id] ?? ''
            if (text) {
              return (
                <div
                  key={f.id}
                  style={{ ...style, display: 'flex', alignItems: 'center', overflow: 'hidden' }}
                >
                  <span
                    className="truncate whitespace-nowrap text-slate-900"
                    style={{ fontSize: `clamp(8px, ${f.h * (size.h) * 0.62}px, 22px)`, lineHeight: 1 }}
                  >
                    {text}
                  </span>
                </div>
              )
            }
            if (!showPlaceholders) return null
            const isInput = type === 'input'
            const c = isInput ? '#7c3aed' : '#1d4ed8'
            return (
              <div
                key={f.id}
                style={{ ...style, border: `1px dashed ${c}`, background: `${c}14` }}
                className="flex items-center justify-center overflow-hidden rounded"
              >
                <span className="truncate px-1 text-[9px]" style={{ color: c }}>
                  {isInput ? (f.label || 'กรอก') : (f.variable || 'อัตโนมัติ')}
                </span>
              </div>
            )
          }

          // Signature fields.
          const sig = f.role === 'owner' ? ownerSignatureDataUrl : tenantSignatureDataUrl
          if (sig) {
            return (
              <img
                key={f.id}
                src={sig}
                alt="ลายเซ็น"
                style={{ ...style, objectFit: 'contain' }}
              />
            )
          }
          if (!showPlaceholders) return null
          const tenant = f.role !== 'owner'
          return (
            <div
              key={f.id}
              style={{
                ...style,
                border: `1.5px dashed ${tenant ? '#0f766e' : '#b45309'}`,
                background: tenant ? 'rgba(15,118,110,0.10)' : 'rgba(180,83,9,0.10)',
              }}
              className="flex items-center justify-center rounded"
            >
              <span
                className="select-none text-[10px] font-medium"
                style={{ color: tenant ? '#0f766e' : '#b45309' }}
              >
                {tenant ? '✍️ เซ็นตรงนี้' : 'ผู้ให้เช่า'}
              </span>
            </div>
          )
        })}
    </div>
  )
}
