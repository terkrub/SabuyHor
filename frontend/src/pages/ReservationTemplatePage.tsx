import {
  DeleteOutlined,
  PlusOutlined,
  SaveOutlined,
  UploadOutlined,
  EyeOutlined,
  FormOutlined,
  ReloadOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Col,
  Collapse,
  Divider,
  Input,
  InputNumber,
  Row,
  Skeleton,
  Slider,
  Space,
  Tooltip,
  Typography,
  Upload,
} from 'antd'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { apartments, type Apartment } from '../lib/apartments'
import {
  reservationTemplateApi,
  loadReservationTemplate,
  saveReservationTemplate,
  newReservationItemId,
  type ReservationTemplate,
  type ReservationItem,
} from '../lib/reservationTemplate'
import {
  apartmentProfileApi,
  applyProfile,
  blankSharedFields,
  EMPTY_PROFILE,
  pickSharedFromTemplate,
  type ApartmentProfile,
} from '../lib/apartmentProfile'
import { ensureSiblingBillTemplates } from '../lib/ensureSiblingTemplates'

const { Title, Paragraph, Text } = Typography

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

function fileToDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as string)
    reader.onerror = reject
    reader.readAsDataURL(file)
  })
}

function resizeImage(dataUrl: string, maxW = 200, maxH = 200): Promise<string> {
  return new Promise((resolve) => {
    const img = new Image()
    img.onload = () => {
      let w = img.width, h = img.height
      if (w > maxW || h > maxH) {
        const r = Math.min(maxW / w, maxH / h)
        w = Math.round(w * r)
        h = Math.round(h * r)
      }
      const c = document.createElement('canvas')
      c.width = w; c.height = h
      c.getContext('2d')!.drawImage(img, 0, 0, w, h)
      resolve(c.toDataURL('image/png', 0.85))
    }
    img.src = dataUrl
  })
}

export function ReservationTemplatePage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message } = AntApp.useApp()

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [tpl, setTpl] = useState<ReservationTemplate | null>(null)
  const [profile, setProfile] = useState<ApartmentProfile | null>(null)
  const [saving, setSaving] = useState(false)
  const initialRef = useRef<ReservationTemplate | null>(null)

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    async function load() {
      try {
        const [ap, remote, prof] = await Promise.all([
          apartments.get(apartmentId),
          reservationTemplateApi.fetch(apartmentId).catch(() => null),
          apartmentProfileApi.fetch(apartmentId).catch(() => null),
        ])
        if (!alive) return
        setApartment(ap)
        setProfile(prof)
        const local = loadReservationTemplate(apartmentId, {
          businessName: ap.name,
          address: ap.address ?? '',
        })
        const merged = applyProfile(remote ?? local, prof)
        if (!merged.businessName && ap.name) merged.businessName = ap.name
        if (!merged.address && ap.address) merged.address = ap.address
        setTpl(merged)
        initialRef.current = merged
      } catch (err: any) {
        if (!alive) return
        if (err?.status === 404) {
          void message.error('ไม่พบหอพัก')
          navigate('/apartments', { replace: true })
          return
        }
        const local = loadReservationTemplate(apartmentId)
        setTpl(local)
        initialRef.current = local
      }
    }
    void load()
    return () => { alive = false }
  }, [apartmentId, message, navigate])

  const update = useCallback(
    (patch: Partial<ReservationTemplate>) =>
      setTpl((prev) => (prev ? { ...prev, ...patch } : prev)),
    [],
  )
  const updateItem = useCallback(
    (idx: number, patch: Partial<ReservationItem>) =>
      setTpl((prev) => {
        if (!prev) return prev
        const items = [...prev.items]
        items[idx] = { ...items[idx], ...patch }
        return { ...prev, items }
      }),
    [],
  )
  const addItem = useCallback(
    () =>
      setTpl((prev) => {
        if (!prev) return prev
        return {
          ...prev,
          items: [
            ...prev.items,
            { id: newReservationItemId(), label: '', unitPrice: 0, defaultQty: 1 },
          ],
        }
      }),
    [],
  )
  const removeItem = useCallback(
    (idx: number) =>
      setTpl((prev) => {
        if (!prev) return prev
        return { ...prev, items: prev.items.filter((_, i) => i !== idx) }
      }),
    [],
  )

  async function handleImageUpload(
    file: File,
    field: 'logoDataUrl' | 'qrDataUrl',
    maxW = 200,
    maxH = 200,
  ) {
    try {
      const raw = await fileToDataUrl(file)
      const resized = await resizeImage(raw, maxW, maxH)
      update({ [field]: resized })
    } catch {
      void message.error('อัปโหลดรูปไม่สำเร็จ')
    }
  }

  async function handleSave() {
    if (!tpl || !apartmentId) return
    setSaving(true)
    try {
      const nextProfile = { ...(profile ?? EMPTY_PROFILE), ...pickSharedFromTemplate(tpl) }
      const [saved, savedProfile] = await Promise.all([
        reservationTemplateApi.save(apartmentId, blankSharedFields(tpl)),
        apartmentProfileApi.save(apartmentId, nextProfile),
      ])
      setProfile(savedProfile)
      const shown = applyProfile(saved, savedProfile)
      saveReservationTemplate(apartmentId, saved)
      setTpl(shown)
      initialRef.current = shown
      void message.success('บันทึกรูปแบบเรียบร้อยแล้ว')
      // One save covers all documents — create missing sibling templates.
      void ensureSiblingBillTemplates(apartmentId, 'reservation').then((created) => {
        if (created.length > 0) {
          void message.info(`ตั้งค่าเริ่มต้นให้เอกสารอื่นแล้ว: ${created.join(', ')}`)
        }
      })
    } catch (err: any) {
      void message.error(err.message ?? 'บันทึกไม่สำเร็จ')
    } finally {
      setSaving(false)
    }
  }

  function handleReset() {
    const fresh = loadReservationTemplate('', {
      businessName: apartment?.name ?? '',
      address: apartment?.address ?? '',
    })
    setTpl(fresh)
  }

  const grandTotal = useMemo(() => {
    if (!tpl) return 0
    return tpl.items.reduce((sum, it) => sum + it.unitPrice * it.defaultQty, 0)
  }, [tpl])

  if (!tpl) {
    return (
      <div className="space-y-6">
        <Card className="border-sky-900/10"><Skeleton active paragraph={{ rows: 8 }} /></Card>
      </div>
    )
  }

  const editorPanel = (
    <div className="space-y-5">
      <Card size="small" title={<Text strong>🏢 ข้อมูลหัวเอกสาร</Text>} className="border-sky-900/10">
        <div className="space-y-3">
          <div>
            <Text type="secondary" className="text-xs">ชื่อเอกสาร</Text>
            <Input value={tpl.title} onChange={(e) => update({ title: e.target.value })} placeholder="สัญญาจองห้อง / ใบเสร็จมัดจำ" />
          </div>
          <Row gutter={12}>
            <Col xs={24} sm={12}>
              <Text type="secondary" className="text-xs">ชื่อกิจการ</Text>
              <Input value={tpl.businessName} onChange={(e) => update({ businessName: e.target.value })} placeholder="ชื่อหอพัก" />
            </Col>
            <Col xs={24} sm={12}>
              <Text type="secondary" className="text-xs">ช่องทางติดต่อ</Text>
              <Input value={tpl.contactLine} onChange={(e) => update({ contactLine: e.target.value })} placeholder="โทร / Line ID" />
            </Col>
          </Row>
          <div>
            <Text type="secondary" className="text-xs">ที่อยู่</Text>
            <Input.TextArea rows={2} value={tpl.address} onChange={(e) => update({ address: e.target.value })} placeholder="ที่อยู่หอพัก" />
          </div>
          <div>
            <Text type="secondary" className="text-xs">โลโก้</Text>
            <div className="flex flex-wrap items-center gap-3">
              {tpl.logoDataUrl && (
                <img
                  src={tpl.logoDataUrl}
                  alt="logo"
                  style={{ height: tpl.logoSize || 64, maxWidth: 240 }}
                  className="rounded border object-contain"
                />
              )}
              <Upload
                accept="image/*"
                showUploadList={false}
                beforeUpload={(file) => { void handleImageUpload(file as unknown as File, 'logoDataUrl'); return false }}
              >
                <Button icon={<UploadOutlined />} size="small">เลือกรูป</Button>
              </Upload>
              {tpl.logoDataUrl && (
                <Button size="small" danger onClick={() => update({ logoDataUrl: '' })}>ลบ</Button>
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
                  marks={{ 32: '32', 64: '64', 96: '96', 128: '128', 160: '160' }}
                  tooltip={{ formatter: (v?: number) => `${v} px` }}
                />
              </div>
            )}
          </div>
        </div>
      </Card>

      <Card
        size="small"
        title={<Text strong>📋 รายการเรียกเก็บ</Text>}
        className="border-sky-900/10"
        extra={<Button type="dashed" icon={<PlusOutlined />} size="small" onClick={addItem}>เพิ่มรายการ</Button>}
      >
        <div className="space-y-3">
          {tpl.items.map((item, idx) => (
            <div key={item.id} className="rounded-lg border border-slate-200 bg-slate-50/50 p-3">
              <div className="mb-2 flex items-center justify-between">
                <Text strong className="text-sm">รายการ #{idx + 1}</Text>
                <Tooltip title="ลบรายการ">
                  <Button type="text" danger icon={<DeleteOutlined />} size="small" onClick={() => removeItem(idx)} />
                </Tooltip>
              </div>
              <div className="space-y-2">
                <Input
                  placeholder="ชื่อรายการ เช่น ค่าจองห้อง"
                  value={item.label}
                  onChange={(e) => updateItem(idx, { label: e.target.value })}
                />
                <Row gutter={8}>
                  <Col xs={12}>
                    <Text type="secondary" className="text-xs">ราคา/หน่วย</Text>
                    <InputNumber
                      min={0}
                      step={50}
                      value={item.unitPrice}
                      onChange={(v) => updateItem(idx, { unitPrice: v ?? 0 })}
                      className="!w-full"
                      addonAfter="฿"
                    />
                  </Col>
                  <Col xs={12}>
                    <Text type="secondary" className="text-xs">จำนวน</Text>
                    <InputNumber
                      min={0}
                      step={1}
                      value={item.defaultQty}
                      onChange={(v) => updateItem(idx, { defaultQty: v ?? 1 })}
                      className="!w-full"
                    />
                  </Col>
                </Row>
              </div>
            </div>
          ))}
          {tpl.items.length === 0 && (
            <div className="py-4 text-center text-slate-400">ยังไม่มีรายการ — กดปุ่ม "เพิ่มรายการ"</div>
          )}
        </div>
      </Card>

      <Card size="small" title={<Text strong>🏦 ข้อมูลการชำระเงิน</Text>} className="border-sky-900/10">
        <div className="space-y-3">
          <Row gutter={12}>
            <Col xs={24} sm={8}>
              <Text type="secondary" className="text-xs">ชื่อบัญชี</Text>
              <Input value={tpl.bankAccountName} onChange={(e) => update({ bankAccountName: e.target.value })} placeholder="ชื่อเจ้าของบัญชี" />
            </Col>
            <Col xs={24} sm={8}>
              <Text type="secondary" className="text-xs">เลขบัญชี</Text>
              <Input value={tpl.bankAccountNumber} onChange={(e) => update({ bankAccountNumber: e.target.value })} placeholder="xxx-x-xxxxx-x" />
            </Col>
            <Col xs={24} sm={8}>
              <Text type="secondary" className="text-xs">ธนาคาร</Text>
              <Input value={tpl.bankName} onChange={(e) => update({ bankName: e.target.value })} placeholder="ธนาคาร" />
            </Col>
          </Row>
          <Divider className="!my-2" />
          <div>
            <Text type="secondary" className="text-xs">QR Code พร้อมเพย์</Text>
            <div className="flex flex-wrap items-center gap-3">
              {tpl.qrDataUrl && (
                <img src={tpl.qrDataUrl} alt="QR" className="h-16 w-16 rounded border object-contain" />
              )}
              <Upload
                accept="image/*"
                showUploadList={false}
                beforeUpload={(file) => { void handleImageUpload(file as unknown as File, 'qrDataUrl', 300, 300); return false }}
              >
                <Button icon={<UploadOutlined />} size="small">เลือกรูป QR</Button>
              </Upload>
              {tpl.qrDataUrl && (
                <Button size="small" danger onClick={() => update({ qrDataUrl: '' })}>ลบ</Button>
              )}
            </div>
          </div>
          <div>
            <Text type="secondary" className="text-xs">คำอธิบายใต้ QR</Text>
            <Input value={tpl.qrCaption} onChange={(e) => update({ qrCaption: e.target.value })} placeholder="เช่น สแกนจ่ายผ่านพร้อมเพย์" />
          </div>
        </div>
      </Card>

      <Card size="small" title={<Text strong>⚠️ หมายเหตุสำคัญ</Text>} className="border-sky-900/10">
        <Text type="secondary" className="text-xs">ข้อความที่จะแสดงในกล่องเตือนสีแดงบนใบจอง</Text>
        <Input.TextArea
          rows={3}
          value={tpl.notice}
          onChange={(e) => update({ notice: e.target.value })}
          placeholder="ถ้าเลยกำหนดวันย้ายเข้าผู้จองยังไม่มาทำสัญญาจะถูกยึดเงินประกัน"
        />
      </Card>
    </div>
  )

  const previewPanel = (
    <div className="overflow-auto">
      <ReservationPreview tpl={tpl ? applyProfile(tpl, profile) : tpl} grandTotal={grandTotal} />
    </div>
  )

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <Title level={3} className="!mb-0">
            <FormOutlined className="mr-2 text-[#1e5a8a]" />
            รูปแบบใบจองห้อง
          </Title>
          <Paragraph className="!mb-0 text-sm text-slate-500">
            ปรับแต่งสัญญาจอง / ใบเสร็จมัดจำของ {apartment?.name ?? '...'}
          </Paragraph>
        </div>
        <Space wrap>
          <Tooltip title="รีเซ็ตเป็นค่าเริ่มต้น">
            <Button icon={<ReloadOutlined />} onClick={handleReset}>รีเซ็ต</Button>
          </Tooltip>
          <Button type="primary" icon={<SaveOutlined />} onClick={handleSave} loading={saving} size="large">
            บันทึก
          </Button>
        </Space>
      </div>

      <div className="hidden lg:grid lg:grid-cols-2 lg:gap-5">
        <div>{editorPanel}</div>
        <div className="sticky top-20 self-start">
          <Card title={<><EyeOutlined className="mr-2" />ตัวอย่างใบจอง</>} className="border-sky-900/10">
            {previewPanel}
          </Card>
        </div>
      </div>

      <div className="lg:hidden space-y-4">
        {editorPanel}
        <Collapse
          size="small"
          items={[
            {
              key: 'inline-preview',
              label: (
                <span>
                  <EyeOutlined className="mr-2" />
                  ดูตัวอย่างใบจองทันที (แตะเพื่อเปิด)
                </span>
              ),
              children: previewPanel,
            },
          ]}
        />
      </div>
    </div>
  )
}

function ReservationPreview({ tpl, grandTotal }: { tpl: ReservationTemplate; grandTotal: number }) {
  return (
    <div
      className="mx-auto w-full max-w-[600px] rounded-lg border border-slate-200 bg-white p-4 text-[11px] leading-relaxed text-slate-800 shadow-sm sm:p-5"
      style={{ fontFamily: "'Noto Sans Thai', 'Inter', sans-serif" }}
    >
      <div className="mb-3 border-b-2 border-[#1e5a8a] pb-3 text-center">
        {tpl.logoDataUrl && (
          <img
            src={tpl.logoDataUrl}
            alt="logo"
            style={{ height: tpl.logoSize || 64, maxWidth: '50%' }}
            className="mx-auto mb-2 rounded object-contain"
          />
        )}
        <div className="text-base font-bold text-slate-900">
          {tpl.title || 'สัญญาจองห้อง / ใบเสร็จมัดจำ'}
        </div>
        {tpl.businessName && <div className="text-sm font-semibold text-[#1e5a8a]">{tpl.businessName}</div>}
        {tpl.address && <div className="text-[10px] text-slate-500">{tpl.address}</div>}
        {tpl.contactLine && <div className="text-[10px] text-slate-500">{tpl.contactLine}</div>}
      </div>

      <div className="mb-3 grid grid-cols-2 gap-1 rounded bg-slate-50 px-3 py-1.5 text-[10px]">
        <span>หมายเลขห้อง: <strong className="text-[#1e5a8a]">___</strong></span>
        <span>วันที่ออกใบจอง: <strong>__/__/____</strong></span>
        <span className="col-span-2">ชื่อผู้จอง: <strong>_______________</strong></span>
      </div>

      <table className="mb-3 w-full border-collapse text-[10px]">
        <thead>
          <tr className="bg-[#1e5a8a] text-white">
            <th className="rounded-tl px-2 py-1.5 text-left font-medium">รายการ</th>
            <th className="px-2 py-1.5 text-center font-medium">หมายเลขห้อง</th>
            <th className="px-2 py-1.5 text-center font-medium">วันที่ย้ายเข้า</th>
            <th className="rounded-tr px-2 py-1.5 text-right font-medium">จำนวนเงิน (บาท)</th>
          </tr>
        </thead>
        <tbody>
          {tpl.items.map((item, idx) => (
            <tr key={item.id} className={idx % 2 === 0 ? 'bg-white' : 'bg-slate-50'}>
              <td className="border-b border-slate-100 px-2 py-1.5">{idx + 1}. {item.label || '—'}</td>
              <td className="border-b border-slate-100 px-2 py-1.5 text-center text-slate-400">___</td>
              <td className="border-b border-slate-100 px-2 py-1.5 text-center text-slate-400">__/__/____</td>
              <td className="border-b border-slate-100 px-2 py-1.5 text-right font-semibold">
                {thb.format(item.unitPrice * item.defaultQty)}
              </td>
            </tr>
          ))}
        </tbody>
        <tfoot>
          <tr className="bg-[#1e5a8a]/5 font-bold">
            <td colSpan={3} className="px-2 py-2 text-left text-[#1e5a8a]">รวมเป็นเงินทั้งสิ้น</td>
            <td className="px-2 py-2 text-right text-sm text-[#1e5a8a]">{thb.format(grandTotal)}</td>
          </tr>
        </tfoot>
      </table>

      {tpl.notice && (
        <div className="mb-3 rounded bg-red-50 px-3 py-2 text-center text-[10px] text-red-700">
          <div className="font-semibold">หมายเหตุสำคัญ</div>
          <div>⚠ {tpl.notice}</div>
        </div>
      )}

      <div className="flex flex-col gap-3 rounded-lg border border-dashed border-slate-300 p-3 sm:flex-row">
        <div className="flex-1 space-y-1 text-[10px]">
          <div className="font-semibold text-slate-700">ข้อมูลการชำระเงิน</div>
          {tpl.bankName && <div>ธนาคาร: <strong>{tpl.bankName}</strong></div>}
          {tpl.bankAccountName && <div>ชื่อบัญชี: <strong>{tpl.bankAccountName}</strong></div>}
          {tpl.bankAccountNumber && <div>เลขบัญชี: <strong>{tpl.bankAccountNumber}</strong></div>}
          {!tpl.bankName && !tpl.bankAccountName && !tpl.bankAccountNumber && (
            <div className="text-slate-400 italic">ยังไม่ได้ตั้งค่า</div>
          )}
        </div>
        {tpl.qrDataUrl && (
          <div className="flex flex-col items-center gap-1">
            <img src={tpl.qrDataUrl} alt="QR" className="h-20 w-20 rounded border object-contain" />
            {tpl.qrCaption && <div className="text-center text-[9px] text-slate-500">{tpl.qrCaption}</div>}
          </div>
        )}
      </div>
    </div>
  )
}
