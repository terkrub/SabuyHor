import { App as AntApp, Button, Input, Segmented, Select, Space, Tag } from 'antd'
import {
  DeleteOutlined,
  FilePdfOutlined,
  ScanOutlined,
  LeftOutlined,
  RightOutlined,
  UploadOutlined,
} from '@ant-design/icons'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  LEASE_AUTOFILL_VARS,
  type LeaseFieldType,
  type LeaseSignatureField,
  type LeaseSignRole,
  newSignatureFieldId,
} from '../lib/leaseContract'
import {
  checkStampablePdf,
  extractPdfTextPages,
  fileToDataUrl,
  getPdfPageCount,
  renderPdfPage,
} from '../lib/leasePdf'
import { apiUpload } from '../lib/api'
import { detectBlanks } from '../lib/pdfBlankDetect'

type Props = {
  apartmentId: string
  pdfDataUrl: string
  pdfFileName: string
  fields: LeaseSignatureField[]
  // Patch keys MUST match LeaseTemplate (signatureFields, not fields) — the
  // parent merges this straight into the template via a shallow spread.
  onChange: (patch: {
    pdfDataUrl?: string
    pdfFileName?: string
    signatureFields?: LeaseSignatureField[]
  }) => void
}

const MAX_PDF_BYTES = 4 * 1024 * 1024 // raw; the data URL is ~1.37× this

type BoxStyle = { label: string; color: string; bg: string; border: string }
const SIG_STYLE: Record<LeaseSignRole, BoxStyle> = {
  tenant: { label: '✍️ ผู้เช่า', color: '#0f766e', bg: 'rgba(15,118,110,0.14)', border: '#0f766e' },
  owner: { label: '✍️ ผู้ให้เช่า', color: '#b45309', bg: 'rgba(180,83,9,0.14)', border: '#b45309' },
}
const AUTOFILL_STYLE_BASE = { color: '#1d4ed8', bg: 'rgba(29,78,216,0.12)', border: '#1d4ed8' }
const INPUT_STYLE_BASE = { color: '#7c3aed', bg: 'rgba(124,58,237,0.12)', border: '#7c3aed' }

// Visual style + short label for a placed field, by type.
function boxStyle(f: LeaseSignatureField): BoxStyle {
  const type = f.type ?? 'signature'
  if (type === 'autofill') return { ...AUTOFILL_STYLE_BASE, label: `⚙︎ ${f.variable ?? 'ตัวแปร'}` }
  if (type === 'input') return { ...INPUT_STYLE_BASE, label: `⌨︎ ${f.label ?? 'ผู้เช่ากรอก'}` }
  return SIG_STYLE[f.role === 'owner' ? 'owner' : 'tenant']
}

// Default box size when a field is first dropped (fractions of the page).
const DEFAULT_W = 0.26
const DEFAULT_H = 0.07
const MIN_W = 0.06
const MIN_H = 0.025

/**
 * Owner-facing PDF signature-field editor. Upload a contract PDF, page through
 * it, and drop draggable/resizable signature boxes (tenant or owner) anywhere
 * on any page. Coordinates are stored NORMALISED (0..1, top-left origin) so
 * the tenant sign page and the pdf-lib stamp reproduce them exactly.
 */
export function LeasePdfFieldEditor({ apartmentId, pdfDataUrl, pdfFileName, fields, onChange }: Props) {
  const { message, modal } = AntApp.useApp()
  const [pageNum, setPageNum] = useState(1)
  const [converting, setConverting] = useState(false)
  const [numPages, setNumPages] = useState(0)
  const [addType, setAddType] = useState<LeaseFieldType>('signature')
  const [addRole, setAddRole] = useState<LeaseSignRole>('tenant')
  const [addVariable, setAddVariable] = useState<string>(LEASE_AUTOFILL_VARS[0])
  const [addLabel, setAddLabel] = useState<string>('')
  const [rendering, setRendering] = useState(false)
  const [detecting, setDetecting] = useState(false)

  const wrapRef = useRef<HTMLDivElement | null>(null)
  const canvasSlotRef = useRef<HTMLDivElement | null>(null)
  const [wrapWidth, setWrapWidth] = useState(0)
  const [pageSize, setPageSize] = useState<{ w: number; h: number } | null>(null)

  // Track the editor's available width so the page canvas fits responsively.
  useEffect(() => {
    const el = wrapRef.current
    if (!el) return
    const ro = new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect.width ?? 0
      if (w > 0) setWrapWidth(Math.min(w, 720))
    })
    ro.observe(el)
    return () => ro.disconnect()
  }, [pdfDataUrl])

  // Page count when a PDF loads / changes.
  useEffect(() => {
    let alive = true
    if (!pdfDataUrl) {
      setNumPages(0)
      setPageSize(null)
      return
    }
    getPdfPageCount(pdfDataUrl)
      .then((n) => {
        if (!alive) return
        setNumPages(n)
        setPageNum((p) => Math.min(Math.max(1, p), n))
      })
      .catch(() => {
        if (alive) void message.error('อ่านไฟล์ PDF ไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [pdfDataUrl, message])

  // Render the current page whenever the doc, page, or width changes.
  useEffect(() => {
    let alive = true
    const slot = canvasSlotRef.current
    if (!pdfDataUrl || !slot || wrapWidth <= 0 || numPages === 0) return
    setRendering(true)
    renderPdfPage(pdfDataUrl, pageNum, wrapWidth)
      .then(({ canvas, cssWidth, cssHeight }) => {
        if (!alive) return
        slot.replaceChildren(canvas)
        setPageSize({ w: cssWidth, h: cssHeight })
      })
      .catch(() => {
        if (alive) void message.error('แสดงหน้า PDF ไม่สำเร็จ')
      })
      .finally(() => {
        if (alive) setRendering(false)
      })
    return () => {
      alive = false
    }
  }, [pdfDataUrl, pageNum, wrapWidth, numPages, message])

  const pageFields = useMemo(
    () => fields.filter((f) => f.page === pageNum),
    [fields, pageNum],
  )

  const setFields = useCallback(
    (next: LeaseSignatureField[]) => onChange({ signatureFields: next }),
    [onChange],
  )

  async function handleUpload(file: File) {
    const isWord = /\.docx?$/i.test(file.name)
    const isPdf = file.type === 'application/pdf' || /\.pdf$/i.test(file.name)
    if (!isPdf && !isWord) {
      void message.error('กรุณาเลือกไฟล์ PDF หรือ Word (.doc/.docx)')
      return
    }

    let dataUrl = ''
    let uploadName = file.name
    if (isWord) {
      // Word files are converted to PDF on the server (LibreOffice) — the
      // whole detect/place/sign pipeline is PDF-based.
      if (file.size > 15 * 1024 * 1024) {
        void message.error('ไฟล์ Word ใหญ่เกินไป (สูงสุด 15 MB)')
        return
      }
      setConverting(true)
      try {
        const form = new FormData()
        form.append('file', file)
        const res = await apiUpload<{ pdfDataUrl: string; fileName: string }>(
          `/apartments/${apartmentId}/convert-doc`, form)
        dataUrl = res.pdfDataUrl
        uploadName = res.fileName
      } catch (err: any) {
        void message.error(err?.message ?? 'แปลงไฟล์ Word ไม่สำเร็จ')
        return
      } finally {
        setConverting(false)
      }
      if (dataUrl.length > MAX_PDF_BYTES * 1.37 + 64) {
        void message.error('ไฟล์หลังแปลงเป็น PDF ใหญ่เกินไป (สูงสุด ~4 MB) — ลองลดรูปภาพในเอกสาร')
        return
      }
    } else {
      if (file.size > MAX_PDF_BYTES) {
        void message.error('ไฟล์ใหญ่เกินไป (สูงสุด ~4 MB)')
        return
      }
    }

    try {
      if (!dataUrl) dataUrl = await fileToDataUrl(file)
      const problem = await checkStampablePdf(dataUrl)
      if (problem) {
        void message.error(problem)
        return
      }
      // A new document invalidates old placements — and detection runs
      // IMMEDIATELY so the owner never has to know the button exists: upload,
      // see the boxes, adjust. Detection failure must not fail the upload;
      // the document lands either way and the button remains as the retry.
      setDetecting(true)
      let detected: LeaseSignatureField[] = []
      try {
        detected = await buildDetectedFields(dataUrl, [])
      } catch (err) {
        // The upload still lands; the modal explains why no boxes appeared.
        showDetectError(err)
      } finally {
        setDetecting(false)
      }
      onChange({ pdfDataUrl: dataUrl, pdfFileName: uploadName, signatureFields: detected })
      setPageNum(1)
      if (detected.length > 0) {
        void message.success(
          `อัปโหลดแล้ว — วางช่องให้อัตโนมัติ ${detected.length} จุด ลากปรับหรือลบได้`,
        )
      } else {
        void message.info(
          'อัปโหลดแล้ว — ไม่พบช่องว่างอัตโนมัติ ลองปุ่ม "ตรวจหาช่องอัตโนมัติ" หรือวางช่องเอง',
        )
      }
    } catch {
      void message.error('อ่านไฟล์ไม่สำเร็จ')
    }
  }

  function addField() {
    if (addType === 'input' && !addLabel.trim()) {
      void message.warning('ตั้งชื่อช่องให้ผู้เช่ากรอกก่อน (เช่น เลขบัตรประชาชน)')
      return
    }
    // Text fields default shorter than signature boxes.
    const isSig = addType === 'signature'
    const f: LeaseSignatureField = {
      id: newSignatureFieldId(),
      page: pageNum,
      x: 0.12,
      y: 0.5,
      w: isSig ? DEFAULT_W : 0.3,
      h: isSig ? DEFAULT_H : 0.035,
      type: addType,
      ...(addType === 'signature' ? { role: addRole } : {}),
      ...(addType === 'autofill' ? { variable: addVariable } : {}),
      ...(addType === 'input' ? { label: addLabel.trim() } : {}),
    }
    setFields([...fields, f])
  }

  // DIAGNOSTIC modal (temporary, at the owner's request): a toast auto-hides
  // in seconds and truncates, which made the iPad failure unreportable. The
  // modal shows the full error + user agent, selectable, with one-tap copy —
  // everything needed to identify a device-specific failure from a photo or
  // pasted text. Remove (or demote back to a toast) once the iPad cause is
  // confirmed and fixed.
  function showDetectError(err: unknown) {
    console.error('[blank-detect] failed:', err)
    // The FULL story, not just the top layer: walk the cause chain (a wrapped
    // error's original lives in .cause), include non-standard own props
    // (pdf.js exceptions carry extras), and append the per-page originals the
    // resilient extraction suppressed — any of these can be the real iPad bug.
    const describe = (e: unknown, depth: number): string => {
      if (depth > 4) return '…'
      if (e instanceof Error) {
        let out = `${e.name}: ${e.message}`
        const extras: Record<string, unknown> = {}
        for (const [k, v] of Object.entries(e)) {
          if (k !== 'detectWarnings') extras[k] = v
        }
        if (Object.keys(extras).length) {
          try {
            out += `\n${JSON.stringify(extras).slice(0, 300)}`
          } catch {
            /* unserializable extras are not worth failing the report over */
          }
        }
        if (e.stack) out += `\n${e.stack.split('\n').slice(0, 8).join('\n')}`
        if (e.cause !== undefined) {
          out += `\n\n⤷ ต้นเหตุ (cause):\n${describe(e.cause, depth + 1)}`
        }
        return out
      }
      try {
        return JSON.stringify(e)
      } catch {
        return String(e)
      }
    }
    const suppressed = (err as { detectWarnings?: string[] })?.detectWarnings ?? []
    const suppressedText = suppressed.length
      ? `\n\n— ข้อผิดพลาดต้นทางที่ถูกข้ามระหว่างอ่านเอกสาร:\n${suppressed.map((w) => `• ${w}`).join('\n')}`
      : ''
    const report = `${describe(err, 0)}${suppressedText}\n\n— UA: ${navigator.userAgent}`
    modal.error({
      title: 'ตรวจหาช่องว่างไม่สำเร็จ',
      width: 560,
      okText: 'ปิด',
      content: (
        <div>
          <div className="mb-2 text-xs text-slate-500">
            ส่งข้อความด้านล่างให้ผู้พัฒนา (แตะ “คัดลอก” แล้ววางในแชทได้เลย)
          </div>
          <pre
            className="max-h-64 select-text overflow-auto whitespace-pre-wrap rounded-lg bg-slate-50 p-2 text-[11px] leading-snug text-slate-700"
            style={{ userSelect: 'text', WebkitUserSelect: 'text' }}
          >
            {report}
          </pre>
          <Button
            size="small"
            className="mt-2"
            onClick={() => {
              navigator.clipboard?.writeText(report).then(
                () => void message.success('คัดลอกแล้ว'),
                () => void message.warning('คัดลอกไม่สำเร็จ — แตะค้างที่ข้อความเพื่อเลือกเอง'),
              )
            }}
          >
            คัดลอกข้อความ
          </Button>
        </div>
      ),
    })
  }

  // Shared by the toolbar button and the post-upload auto-run. Throws with the
  // real cause — the old blanket catch reduced every failure to
  // "ตรวจหาช่องว่างไม่สำเร็จ", which made the owner's iPad report undebuggable.
  async function buildDetectedFields(
    dataUrl: string,
    existing: LeaseSignatureField[],
  ): Promise<LeaseSignatureField[]> {
    const { pages, warnings } = await extractPdfTextPages(dataUrl)
    try {
      return mapBlanksToFields(detectBlanks(pages, existing))
    } catch (err) {
      const e = err instanceof Error ? err : new Error(String(err))
      ;(e as Error & { detectWarnings?: string[] }).detectWarnings = warnings
      throw e
    }
  }

  function mapBlanksToFields(blanks: ReturnType<typeof detectBlanks>): LeaseSignatureField[] {
    return blanks.map((b) => {
      const base = {
        id: newSignatureFieldId(),
        page: b.page,
        x: b.x,
        y: b.y,
        w: Math.max(b.w, MIN_W),
        h: Math.max(b.h, MIN_H),
      }
      if (b.kind === 'signature') {
        return { ...base, type: 'signature' as const, role: b.role ?? 'tenant' }
      }
      if (b.variable) {
        return { ...base, type: 'autofill' as const, variable: b.variable }
      }
      return { ...base, type: 'input' as const, label: b.label || 'กรอกข้อมูล' }
    })
  }

  // One-click field placement: find the document's own dotted fill-in runs
  // ("ชื่อ...........") and drop a box on every one — signature boxes on
  // ลงชื่อ lines (party read from the text after the blank), autofill where
  // the caption maps confidently, labeled input everywhere else. Exists
  // because hand-placing boxes was the hardest part of PDF mode to explain;
  // the document already says where its blanks are.
  async function autoDetectFields() {
    if (!pdfDataUrl) return
    setDetecting(true)
    try {
      const added = await buildDetectedFields(pdfDataUrl, fields)
      if (added.length === 0) {
        void message.info('ไม่พบช่องว่าง (เส้นประ/เส้นใต้/ตาราง) ที่ยังไม่มีกล่องในเอกสาร')
        return
      }
      setFields([...fields, ...added])
      void message.success(
        `เพิ่ม ${added.length} ช่องจากช่องว่างในเอกสาร — ลากปรับตำแหน่ง แก้ชนิด หรือลบได้`,
      )
    } catch (err) {
      showDetectError(err)
    } finally {
      setDetecting(false)
    }
  }

  function updateField(id: string, patch: Partial<LeaseSignatureField>) {
    setFields(fields.map((f) => (f.id === id ? { ...f, ...patch } : f)))
  }
  function removeField(id: string) {
    setFields(fields.filter((f) => f.id !== id))
  }

  // ── Pointer drag / resize (fractions of the rendered page) ──────────────
  const dragRef = useRef<{
    id: string
    mode: 'move' | 'resize'
    startX: number
    startY: number
    origin: LeaseSignatureField
  } | null>(null)

  function onFieldPointerDown(
    e: React.PointerEvent,
    field: LeaseSignatureField,
    mode: 'move' | 'resize',
  ) {
    e.preventDefault()
    e.stopPropagation()
    ;(e.target as HTMLElement).setPointerCapture(e.pointerId)
    dragRef.current = {
      id: field.id,
      mode,
      startX: e.clientX,
      startY: e.clientY,
      origin: field,
    }
  }

  function onFieldPointerMove(e: React.PointerEvent) {
    const d = dragRef.current
    if (!d || !pageSize) return
    const dx = (e.clientX - d.startX) / pageSize.w
    const dy = (e.clientY - d.startY) / pageSize.h
    if (d.mode === 'move') {
      const x = clamp(d.origin.x + dx, 0, 1 - d.origin.w)
      const y = clamp(d.origin.y + dy, 0, 1 - d.origin.h)
      updateField(d.id, { x, y })
    } else {
      const w = clamp(d.origin.w + dx, MIN_W, 1 - d.origin.x)
      const h = clamp(d.origin.h + dy, MIN_H, 1 - d.origin.y)
      updateField(d.id, { w, h })
    }
  }

  function onFieldPointerUp(e: React.PointerEvent) {
    if (dragRef.current) {
      try {
        ;(e.target as HTMLElement).releasePointerCapture(e.pointerId)
      } catch {
        /* ignore */
      }
      dragRef.current = null
    }
  }

  const isSigField = (f: LeaseSignatureField) => (f.type ?? 'signature') === 'signature'
  const tenantCount = fields.filter((f) => isSigField(f) && f.role === 'tenant').length
  const ownerCount = fields.filter((f) => isSigField(f) && f.role === 'owner').length
  const textCount = fields.filter((f) => !isSigField(f)).length

  if (!pdfDataUrl) {
    return (
      <label className="flex cursor-pointer flex-col items-center gap-2 rounded-xl border-2 border-dashed border-slate-300 bg-slate-50 px-4 py-10 text-center transition hover:border-emerald-400 hover:bg-emerald-50/40">
        <FilePdfOutlined className="text-3xl text-slate-400" />
        <div className="text-sm font-medium text-slate-700">
          {converting ? 'กำลังแปลงไฟล์ Word เป็น PDF…' : 'อัปโหลดไฟล์สัญญาของคุณ (PDF หรือ Word)'}
        </div>
        <div className="text-xs text-slate-500">
          {converting
            ? 'สักครู่นะคะ ระบบกำลังแปลงเอกสารบนเซิร์ฟเวอร์'
            : 'รองรับ PDF (สูงสุด ~4 MB) และ Word .doc/.docx (แปลงเป็น PDF ให้อัตโนมัติ) — แล้วลากวางช่องลายเซ็นบนเอกสาร'}
        </div>
        <input
          type="file"
          accept="application/pdf,.pdf,.doc,.docx"
          className="hidden"
          onChange={(e) => {
            const f = e.target.files?.[0]
            if (f) void handleUpload(f)
            e.target.value = ''
          }}
        />
      </label>
    )
  }

  return (
    <div ref={wrapRef} className="min-w-0 max-w-full space-y-3">
      {/* Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Space size={4} wrap>
          <Tag icon={<FilePdfOutlined />} color="red" className="max-w-[220px] truncate">
            {pdfFileName || 'สัญญา.pdf'}
          </Tag>
          <label className="cursor-pointer text-xs text-emerald-700 hover:underline">
            <UploadOutlined /> {converting ? 'กำลังแปลง Word → PDF…' : 'เปลี่ยนไฟล์ (PDF/Word)'}
            <input
              type="file"
              accept="application/pdf,.pdf,.doc,.docx"
              className="hidden"
              onChange={(e) => {
                const f = e.target.files?.[0]
                if (f) void handleUpload(f)
                e.target.value = ''
              }}
            />
          </label>
        </Space>
        <Space size={4}>
          <Button
            size="small"
            icon={<LeftOutlined />}
            disabled={pageNum <= 1}
            onClick={() => setPageNum((p) => Math.max(1, p - 1))}
          />
          <span className="text-xs text-slate-600">
            หน้า {pageNum} / {numPages || '…'}
          </span>
          <Button
            size="small"
            icon={<RightOutlined />}
            disabled={pageNum >= numPages}
            onClick={() => setPageNum((p) => Math.min(numPages, p + 1))}
          />
        </Space>
      </div>

      {/* Add-field controls */}
      <div className="space-y-2 rounded-lg bg-slate-50 px-3 py-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs text-slate-500">ประเภทช่อง:</span>
          <Segmented
            size="small"
            value={addType}
            onChange={(v) => setAddType(v as LeaseFieldType)}
            options={[
              { label: '✍️ ลายเซ็น', value: 'signature' },
              { label: '⚙︎ เติมอัตโนมัติ', value: 'autofill' },
              { label: '⌨︎ ผู้เช่ากรอก', value: 'input' },
            ]}
          />
          <span className="w-full text-xs text-slate-500 sm:ml-auto sm:w-auto">
            ลายเซ็นผู้เช่า {tenantCount} · ผู้ให้เช่า {ownerCount} · ข้อความ {textCount}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {addType === 'signature' && (
            <Segmented
              size="small"
              value={addRole}
              onChange={(v) => setAddRole(v as LeaseSignRole)}
              options={[
                { label: 'ผู้เช่า', value: 'tenant' },
                { label: 'ผู้ให้เช่า', value: 'owner' },
              ]}
            />
          )}
          {addType === 'autofill' && (
            <Select
              size="small"
              value={addVariable}
              onChange={setAddVariable}
              className="w-full sm:w-auto"
              style={{ minWidth: 160 }}
              options={LEASE_AUTOFILL_VARS.map((v) => ({ label: v, value: v }))}
            />
          )}
          {addType === 'input' && (
            <Input
              size="small"
              value={addLabel}
              onChange={(e) => setAddLabel(e.target.value)}
              placeholder="ชื่อช่อง เช่น เลขบัตรประชาชน, ที่อยู่, อายุ"
              style={{ maxWidth: 260 }}
              onPressEnter={addField}
            />
          )}
          <Button size="small" type="primary" onClick={addField} style={{ background: '#0f766e' }}>
            + วางบนหน้านี้
          </Button>
          <Button
            size="small"
            icon={<ScanOutlined />}
            loading={detecting}
            onClick={autoDetectFields}
            title="หาเส้นประ (...........) ทุกหน้าแล้ววางช่องให้อัตโนมัติ"
          >
            ตรวจหาช่องอัตโนมัติ
          </Button>
        </div>
        <div className="text-[11px] text-slate-400">
          {addType === 'signature' && 'ช่องลายเซ็น — ผู้เช่าวาดลายเซ็นตอนเซ็น (ผู้ให้เช่าใช้ลายเซ็นที่บันทึกไว้)'}
          {addType === 'autofill' && 'เติมอัตโนมัติจากข้อมูลสัญญา เช่น ชื่อผู้เช่า ห้อง วันที่ — ไม่ต้องพิมพ์เอง'}
          {addType === 'input' && 'ช่องให้ผู้เช่าพิมพ์เอง เช่น เลขบัตรประชาชน ที่อยู่ อายุ ตอนเซ็นสัญญา'}
        </div>
      </div>

      {/* Page + overlay */}
      <div className="flex justify-center overflow-auto rounded-lg border border-slate-200 bg-slate-100 p-2">
        <div
          className="relative shadow-sm"
          style={pageSize ? { width: pageSize.w, height: pageSize.h } : undefined}
        >
          <div ref={canvasSlotRef} />
          {rendering && (
            <div className="absolute inset-0 flex items-center justify-center bg-white/60 text-xs text-slate-500">
              กำลังโหลดหน้า…
            </div>
          )}
          {pageSize &&
            pageFields.map((f) => {
              const meta = boxStyle(f)
              return (
                <div
                  key={f.id}
                  onPointerDown={(e) => onFieldPointerDown(e, f, 'move')}
                  onPointerMove={onFieldPointerMove}
                  onPointerUp={onFieldPointerUp}
                  className="absolute flex touch-none items-center justify-center rounded"
                  style={{
                    left: `${f.x * 100}%`,
                    top: `${f.y * 100}%`,
                    width: `${f.w * 100}%`,
                    height: `${f.h * 100}%`,
                    background: meta.bg,
                    border: `1.5px dashed ${meta.border}`,
                    cursor: 'move',
                  }}
                >
                  <span className="pointer-events-none select-none truncate px-1 text-[10px] font-medium" style={{ color: meta.color }}>
                    {meta.label}
                  </span>
                  <button
                    type="button"
                    onPointerDown={(e) => e.stopPropagation()}
                    onClick={() => removeField(f.id)}
                    className="absolute -right-2 -top-2 flex h-4 w-4 items-center justify-center rounded-full bg-rose-500 text-[10px] leading-none text-white shadow"
                    aria-label="ลบช่อง"
                  >
                    <DeleteOutlined style={{ fontSize: 9 }} />
                  </button>
                  <span
                    onPointerDown={(e) => onFieldPointerDown(e, f, 'resize')}
                    onPointerMove={onFieldPointerMove}
                    onPointerUp={onFieldPointerUp}
                    className="absolute -bottom-1 -right-1 h-3 w-3 cursor-se-resize rounded-sm border border-white shadow"
                    style={{ background: meta.border }}
                  />
                </div>
              )
            })}
        </div>
      </div>
      <p className="text-xs text-slate-500">
        ลากกล่องเพื่อย้าย · ลากมุมขวาล่างเพื่อปรับขนาด · กด × เพื่อลบ. ต้องมีช่อง
        <span className="font-medium text-emerald-700"> ลายเซ็นผู้เช่า </span>
        อย่างน้อย 1 จุด. ช่อง <span style={{ color: '#1d4ed8' }}>เติมอัตโนมัติ</span> จะถูกกรอกจากข้อมูลสัญญาตอนออก และช่อง <span style={{ color: '#7c3aed' }}>ผู้เช่ากรอก</span> ผู้เช่าจะพิมพ์เองตอนเซ็น
      </p>
    </div>
  )
}

function clamp(v: number, lo: number, hi: number): number {
  return Math.min(Math.max(v, lo), Math.max(lo, hi))
}
