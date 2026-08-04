import {
  DeleteOutlined,
  DownOutlined,
  EyeOutlined,
  PlusOutlined,
  UpOutlined,
  UploadOutlined,
} from '@ant-design/icons'
import {
  Alert,
  App as AntApp,
  Button,
  Card,
  Collapse,
  Input,
  InputNumber,
  Segmented,
  Skeleton,
  Slider,
  Switch,
  Typography,
  Upload,
} from 'antd'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useParams } from 'react-router-dom'
import { LeaseContractView, type LeaseViewData } from '../components/LeaseContractView'
import { LeasePdfFieldEditor } from '../components/LeasePdfFieldEditor'
import { SignaturePad } from '../components/SignaturePad'
import {
  DEFAULT_LEASE_TEMPLATE,
  LEASE_PLACEHOLDERS,
  leaseTemplateApi,
  loadLeaseTemplate,
  newLeaseClauseId,
  renderLeaseClauses,
  SAMPLE_LEASE_VARS,
  saveLeaseTemplate,
  type LeaseTemplate,
} from '../lib/leaseContract'
import {
  apartmentProfileApi,
  applyProfile,
  type ApartmentProfile,
} from '../lib/apartmentProfile'

const { Text } = Typography
const { TextArea } = Input

export function LeaseTemplatePage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const { message } = AntApp.useApp()

  const [tpl, setTpl] = useState<LeaseTemplate | null>(null)
  const [profile, setProfile] = useState<ApartmentProfile | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  // Bumped when an EXTERNAL template copy replaces state (server fetch,
  // reset) so the SignaturePad remounts and repaints the stored signature —
  // it only reads `value` on mount, and keying by the value itself would
  // remount mid-stroke.
  const [sigKey, setSigKey] = useState(0)
  const initialRef = useRef<LeaseTemplate | null>(null)

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    setLoading(true)
    // Local cache renders instantly; the server copy (when present) wins. The
    // profile is read ONLY to prefill identity fields a template left blank
    // (one-way, display-side): the lease template is deliberately isolated —
    // saving it never writes the profile, so bill settings can't be affected.
    setTpl(loadLeaseTemplate(apartmentId))
    Promise.all([
      leaseTemplateApi.fetch(apartmentId).catch(() => null),
      apartmentProfileApi.fetch(apartmentId).catch(() => null),
    ])
      .then(([server, prof]) => {
        if (!alive) return
        setProfile(prof)
        const merged = applyProfile(server ?? loadLeaseTemplate(apartmentId), prof)
        setTpl(merged)
        initialRef.current = merged
        setSigKey((k) => k + 1)
      })
      .catch(() => {
        /* cache already shown */
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [apartmentId])

  const update = useCallback(
    (patch: Partial<LeaseTemplate>) =>
      setTpl((prev) => (prev ? { ...prev, ...patch } : prev)),
    [],
  )

  function updateClause(idx: number, patch: Partial<{ title: string; body: string }>) {
    setTpl((prev) => {
      if (!prev) return prev
      const clauses = [...prev.clauses]
      clauses[idx] = { ...clauses[idx], ...patch }
      return { ...prev, clauses }
    })
  }

  function moveClause(idx: number, dir: -1 | 1) {
    setTpl((prev) => {
      if (!prev) return prev
      const to = idx + dir
      if (to < 0 || to >= prev.clauses.length) return prev
      const clauses = [...prev.clauses]
      const [cl] = clauses.splice(idx, 1)
      clauses.splice(to, 0, cl)
      return { ...prev, clauses }
    })
  }

  function removeClause(idx: number) {
    setTpl((prev) => {
      if (!prev) return prev
      return { ...prev, clauses: prev.clauses.filter((_, i) => i !== idx) }
    })
  }

  function addClause() {
    setTpl((prev) => {
      if (!prev) return prev
      return {
        ...prev,
        clauses: [
          ...prev.clauses,
          {
            id: newLeaseClauseId(),
            title: `ข้อ ${prev.clauses.length + 1} `,
            body: '',
          },
        ],
      }
    })
  }

  async function handleImageUpload(file: File) {
    if (!file.type.startsWith('image/')) {
      void message.error('กรุณาเลือกไฟล์รูปภาพ')
      return
    }
    const reader = new FileReader()
    reader.onload = () => update({ logoDataUrl: String(reader.result ?? '') })
    reader.readAsDataURL(file)
  }

  async function handleSave() {
    if (!tpl || !apartmentId) return
    if (tpl.mode === 'pdf') {
      const fields = tpl.signatureFields ?? []
      if (!tpl.pdfDataUrl) {
        void message.error('กรุณาอัปโหลดไฟล์ PDF สัญญาก่อนบันทึก')
        return
      }
      if (!fields.some((f) => f.role === 'tenant')) {
        void message.error('กรุณาวางช่องลายเซ็นผู้เช่าอย่างน้อย 1 จุดบน PDF')
        return
      }
      if (fields.some((f) => f.role === 'owner') && !tpl.ownerSignatureDataUrl) {
        void message.warning('คุณวางช่องผู้ให้เช่าไว้ — อย่าลืมเซ็นลายเซ็นผู้ให้เช่าด้านล่าง')
      }
    } else if (!tpl.ownerSignatureDataUrl) {
      void message.warning('อย่าลืมเซ็นลายเซ็นผู้ให้เช่า — ต้องมีก่อนออกสัญญาจริง')
    }
    setSaving(true)
    try {
      // ISOLATED by owner's choice (unlike the three bill-type templates): the
      // lease template stores its OWN identity values and NEVER writes the
      // shared apartment profile — saving here cannot affect bill/reservation/
      // move-in settings. The profile is still read once on load, only to
      // prefill blank fields; after the first save the lease owns its copy.
      const saved = await leaseTemplateApi.save(apartmentId, tpl)
      saveLeaseTemplate(apartmentId, saved)
      setTpl(saved)
      initialRef.current = saved
      void message.success('บันทึกรูปแบบสัญญาเรียบร้อยแล้ว')
    } catch (err: any) {
      void message.error(err.message ?? 'บันทึกไม่สำเร็จ')
    } finally {
      setSaving(false)
    }
  }

  function handleReset() {
    setTpl({ ...DEFAULT_LEASE_TEMPLATE })
    setSigKey((k) => k + 1)
    void message.info('คืนค่าเป็นสัญญามาตรฐาน — กด "บันทึก" เพื่อยืนยัน')
  }

  if (loading && !tpl) {
    return <Skeleton active className="p-6" />
  }
  if (!tpl) return null

  // Merge shared identity (business/address/logo) from the apartment profile so
  // the preview matches the issued contract (backend resolves the same way).
  const shared = applyProfile(tpl, profile)

  const preview: LeaseViewData = {
    contractNumber: 'CT-101-2569',
    roomNumber: SAMPLE_LEASE_VARS['ห้อง'],
    tenantName: SAMPLE_LEASE_VARS['ชื่อผู้เช่า'],
    tenantPhone: SAMPLE_LEASE_VARS['เบอร์โทรผู้เช่า'],
    rentAmount: 4500,
    depositAmount: 4500,
    contractMonths: tpl.defaultContractMonths,
    startDate: '2026-08-01',
    endDate: '2027-07-31',
    clauses: renderLeaseClauses(tpl.clauses, {
      ...SAMPLE_LEASE_VARS,
      'ระยะเวลาเช่า': String(tpl.defaultContractMonths),
      'ค่าปรับ': tpl.penaltyText || SAMPLE_LEASE_VARS['ค่าปรับ'],
      'ชื่อผู้ให้เช่า': tpl.lessorName || SAMPLE_LEASE_VARS['ชื่อผู้ให้เช่า'],
      'ชื่อหอพัก': shared.businessName || SAMPLE_LEASE_VARS['ชื่อหอพัก'],
      'ที่อยู่หอพัก': shared.address || SAMPLE_LEASE_VARS['ที่อยู่หอพัก'],
    }),
    headerSnapshot: {
      title: tpl.title,
      businessName: shared.businessName,
      address: shared.address,
      logoDataUrl: shared.logoDataUrl,
      logoSize: shared.logoSize,
      lessorName: tpl.lessorName,
      ownerSignatureDataUrl: tpl.ownerSignatureDataUrl,
    },
  }

  return (
    <div className="mx-auto max-w-7xl">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="font-display text-xl font-semibold text-slate-800">
            รูปแบบสัญญาเช่า
          </h1>
          <Text type="secondary" className="text-sm">
            ตั้งค่าข้อสัญญา ลายเซ็นผู้ให้เช่า และการแจ้งเตือนก่อนสัญญาหมดอายุ
          </Text>
        </div>
        <div className="flex gap-2">
          <Button onClick={handleReset}>คืนค่ามาตรฐาน</Button>
          <Button type="primary" loading={saving} onClick={() => void handleSave()}>
            บันทึก
          </Button>
        </div>
      </div>

      {/* Contract source: built-in editable clauses, or the owner's own PDF. */}
      <Card size="small" className="mb-4">
        <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center sm:gap-3">
          <Text strong className="text-sm">รูปแบบสัญญา</Text>
          {/* Short labels: the long parenthetical labels overflowed a 375px
              viewport (the helper text below carries the explanation). */}
          <Segmented
            className="max-w-full overflow-x-auto"
            value={tpl.mode}
            onChange={(v) => update({ mode: v as LeaseTemplate['mode'] })}
            options={[
              { label: 'แม่แบบสำเร็จรูป', value: 'clauses' },
              { label: 'อัปโหลด PDF/Word', value: 'pdf' },
            ]}
          />
          <Text type="secondary" className="text-xs">
            {tpl.mode === 'pdf'
              ? 'อัปโหลดไฟล์สัญญาของคุณ (PDF หรือ Word) แล้วลากวางช่องลายเซ็นบนเอกสาร'
              : 'ใช้ข้อสัญญามาตรฐานที่แก้ไขได้ พร้อมลายเซ็นอิเล็กทรอนิกส์'}
          </Text>
        </div>
      </Card>

      <div className={`grid gap-6 ${tpl.mode === 'pdf' ? '' : 'lg:grid-cols-2'}`}>
        {/* ── Editor column ── min-w-0 lets the grid item shrink below its
            content's intrinsic width; without it the PDF canvas inflates the
            column past the viewport on phones. */}
        <div className="min-w-0 space-y-4">
          {tpl.mode === 'pdf' && (
            <Card size="small" title="📄 ไฟล์สัญญา + ช่องลายเซ็น">
              <LeasePdfFieldEditor
                apartmentId={apartmentId}
                pdfDataUrl={tpl.pdfDataUrl ?? ''}
                pdfFileName={tpl.pdfFileName ?? ''}
                fields={tpl.signatureFields ?? []}
                onChange={(patch) => update(patch)}
              />
            </Card>
          )}

          {tpl.mode !== 'pdf' && (
          <Card size="small" title="🏠 ข้อมูลหัวสัญญา">
            <div className="space-y-3">
              <div>
                <Text type="secondary" className="text-xs">ชื่อเอกสาร</Text>
                <Input
                  value={tpl.title}
                  onChange={(e) => update({ title: e.target.value })}
                  placeholder="สัญญาเช่าห้องพัก"
                />
              </div>
              <div>
                <Text type="secondary" className="text-xs">ชื่อหอพัก / ผู้ประกอบการ</Text>
                <Input
                  value={tpl.businessName}
                  onChange={(e) => update({ businessName: e.target.value })}
                  placeholder="เช่น หอพักสบายใจ"
                />
              </div>
              <div>
                <Text type="secondary" className="text-xs">ที่อยู่หอพัก</Text>
                <Input
                  value={tpl.address}
                  onChange={(e) => update({ address: e.target.value })}
                  placeholder="ที่อยู่ที่แสดงบนสัญญา"
                />
              </div>
              <div>
                <Text type="secondary" className="text-xs">โลโก้ (ถ้ามี)</Text>
                <div className="flex items-center gap-2">
                  <Upload
                    showUploadList={false}
                    beforeUpload={(file) => {
                      void handleImageUpload(file as unknown as File)
                      return false
                    }}
                  >
                    <Button icon={<UploadOutlined />} size="small">เลือกรูป</Button>
                  </Upload>
                  {tpl.logoDataUrl && (
                    <Button size="small" danger onClick={() => update({ logoDataUrl: '' })}>
                      ลบ
                    </Button>
                  )}
                </div>
                {tpl.logoDataUrl && (
                  <div className="mt-2 flex items-center gap-3">
                    <Text type="secondary" className="text-xs">ขนาดโลโก้</Text>
                    <Slider
                      className="flex-1"
                      min={32}
                      max={160}
                      step={4}
                      value={tpl.logoSize || 64}
                      onChange={(v) => update({ logoSize: typeof v === 'number' ? v : 64 })}
                    />
                  </div>
                )}
              </div>
            </div>
          </Card>
          )}

          <Card size="small" title="⚙️ เงื่อนไขสัญญา">
            <div className="grid grid-cols-2 gap-3">
              <div>
                <Text type="secondary" className="text-xs">ระยะเวลาสัญญาเริ่มต้น (เดือน)</Text>
                <InputNumber
                  className="w-full"
                  min={1}
                  max={60}
                  value={tpl.defaultContractMonths}
                  onChange={(v) => update({ defaultContractMonths: v ?? 12 })}
                />
              </div>
              {tpl.mode !== 'pdf' && (
              <div>
                <Text type="secondary" className="text-xs">ข้อความค่าปรับ ({'{ค่าปรับ}'})</Text>
                <Input
                  value={tpl.penaltyText}
                  onChange={(e) => update({ penaltyText: e.target.value })}
                  placeholder="เช่น ค่าปรับวันละ 100 บาท"
                />
              </div>
              )}
            </div>
          </Card>

          {tpl.mode !== 'pdf' && (
          <Card
            size="small"
            title="📋 ข้อสัญญา"
            extra={
              <Button size="small" icon={<PlusOutlined />} onClick={addClause}>
                เพิ่มข้อ
              </Button>
            }
          >
            <div className="mb-3 rounded-lg bg-slate-50 p-2 text-xs leading-relaxed text-slate-500">
              ใช้ตัวแปรในเนื้อหาได้ ระบบจะแทนค่าจริงตอนออกสัญญา:{' '}
              {LEASE_PLACEHOLDERS.map((p) => (
                <code key={p} className="mr-1 rounded bg-white px-1 text-[11px]">
                  {'{' + p + '}'}
                </code>
              ))}
            </div>
            <div className="space-y-3">
              {tpl.clauses.map((cl, idx) => (
                <div key={cl.id} className="rounded-lg border border-slate-200 p-3">
                  <div className="mb-2 flex items-center gap-2">
                    <Input
                      value={cl.title}
                      onChange={(e) => updateClause(idx, { title: e.target.value })}
                      placeholder={`ข้อ ${idx + 1} ...`}
                      className="flex-1"
                    />
                    <Button
                      size="small"
                      icon={<UpOutlined />}
                      disabled={idx === 0}
                      onClick={() => moveClause(idx, -1)}
                      aria-label="เลื่อนขึ้น"
                    />
                    <Button
                      size="small"
                      icon={<DownOutlined />}
                      disabled={idx === tpl.clauses.length - 1}
                      onClick={() => moveClause(idx, 1)}
                      aria-label="เลื่อนลง"
                    />
                    <Button
                      size="small"
                      danger
                      icon={<DeleteOutlined />}
                      onClick={() => removeClause(idx)}
                      aria-label="ลบข้อนี้"
                    />
                  </div>
                  <TextArea
                    value={cl.body}
                    onChange={(e) => updateClause(idx, { body: e.target.value })}
                    autoSize={{ minRows: 2, maxRows: 8 }}
                    placeholder="เนื้อหาข้อสัญญา"
                  />
                </div>
              ))}
            </div>
          </Card>
          )}

          <Card size="small" title="🔔 แจ้งเตือนก่อนสัญญาหมดอายุ">
            <div className="flex flex-wrap items-center gap-4">
              <div className="flex items-center gap-2">
                <Switch
                  checked={tpl.reminderEnabled}
                  onChange={(v) => update({ reminderEnabled: v })}
                />
                <Text>ส่ง LINE เตือนผู้เช่าเมื่อสัญญาใกล้หมดอายุ</Text>
              </div>
              <div className="flex items-center gap-2">
                <Text type="secondary" className="text-xs">แจ้งล่วงหน้า</Text>
                <InputNumber
                  min={1}
                  max={120}
                  value={tpl.reminderLeadDays}
                  disabled={!tpl.reminderEnabled}
                  onChange={(v) => update({ reminderLeadDays: v ?? 30 })}
                />
                <Text type="secondary" className="text-xs">วัน (+ เตือนซ้ำ 7 วันสุดท้าย)</Text>
              </div>
            </div>
          </Card>

          <Card size="small" title="✍️ ลายเซ็นผู้ให้เช่า">
            <div className="space-y-3">
              {tpl.mode !== 'pdf' && (
              <div>
                <Text type="secondary" className="text-xs">
                  ชื่อผู้ให้เช่า (พิมพ์ใต้ลายเซ็นบนสัญญา)
                </Text>
                <Input
                  value={tpl.lessorName}
                  onChange={(e) => update({ lessorName: e.target.value })}
                  placeholder="เช่น นายเจ้าของ หอดี"
                />
              </div>
              )}
              <div>
                <Text type="secondary" className="text-xs">
                  {tpl.mode === 'pdf'
                    ? 'เซ็นครั้งเดียว ระบบจะประทับลงทุกช่อง "ผู้ให้เช่า" ที่วางบน PDF (ไม่บังคับหากไม่ได้วางช่องผู้ให้เช่า)'
                    : 'เซ็นครั้งเดียว ระบบจะประทับลงทุกสัญญาที่ออกในนามผู้ให้เช่า'}
                </Text>
                <SignaturePad
                  key={sigKey}
                  value={tpl.ownerSignatureDataUrl}
                  onChange={(dataUrl) => update({ ownerSignatureDataUrl: dataUrl })}
                />
              </div>
            </div>
          </Card>

          {/* Inline clause preview on smaller screens. In PDF mode the field
              editor above already IS the live preview of the document. */}
          {tpl.mode !== 'pdf' && (
          <div className="lg:hidden">
            <Collapse
              size="small"
              items={[
                {
                  key: 'inline-preview',
                  label: (
                    <span>
                      <EyeOutlined className="mr-2" />
                      ดูตัวอย่างสัญญาทันที (แตะเพื่อเปิด)
                    </span>
                  ),
                  children: (
                    <LeaseContractView contract={preview} className="my-0 shadow-none" />
                  ),
                },
              ]}
            />
          </div>
          )}

          {tpl.mode === 'pdf' && (
            <Alert
              type="info"
              showIcon
              message="ตัวอย่างเอกสารจริงคือไฟล์ PDF ด้านบน"
              description="ช่องลายเซ็นที่คุณวางจะแสดงให้ผู้เช่าเห็นบนไฟล์เดียวกันตอนเซ็น และลายเซ็นจะถูกประทับลงตำแหน่งเดิมอัตโนมัติ"
            />
          )}
        </div>

        {/* ── Live clause preview column (desktop, clause mode only) ── */}
        {tpl.mode !== 'pdf' && (
        <div className="hidden lg:block">
          <div className="sticky top-4 self-start">
            <Card
              title={
                <>
                  <EyeOutlined className="mr-2" />
                  ตัวอย่างสัญญา (ข้อมูลสมมติ)
                </>
              }
              className="border-sky-900/10"
            >
              <div className="max-h-[calc(100vh-10rem)] overflow-y-auto">
                <LeaseContractView contract={preview} className="my-0 shadow-none" />
              </div>
            </Card>
          </div>
        </div>
        )}
      </div>
    </div>
  )
}
