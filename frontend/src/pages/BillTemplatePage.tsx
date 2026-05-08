import {
  ArrowLeftOutlined,
  DeleteOutlined,
  PlusOutlined,
  SaveOutlined,
  UploadOutlined,
  EyeOutlined,
  FormOutlined,
  ReloadOutlined,
  PrinterOutlined,
  HistoryOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Breadcrumb,
  Button,
  Card,
  Checkbox,
  Col,
  Collapse,
  Divider,
  Input,
  InputNumber,
  Row,
  Skeleton,
  Slider,
  Space,
  Tabs,
  Tooltip,
  Typography,
  Upload,
} from 'antd'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { apartments, type Apartment } from '../lib/apartments'
import {
  billTemplateApi,
  computeLineTotal,
  loadBillTemplate,
  newItemId,
  saveBillTemplate,
  type ApartmentRates,
  type BillItem,
  type BillTemplate,
  type GeneratedBill,
} from '../lib/billTemplate'
import { BillPrintView } from '../components/BillPrintView'
import { BillGeneratorPanel } from '../components/BillGeneratorPanel'

const { Title, Paragraph, Text } = Typography

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

// ─── Helpers ────────────────────────────────────────────────────────────────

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

// ─── Component ──────────────────────────────────────────────────────────────

export function BillTemplatePage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message } = AntApp.useApp()

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [tpl, setTpl] = useState<BillTemplate | null>(null)
  const [saving, setSaving] = useState(false)
  const [activeTab, setActiveTab] = useState('edit')
  const initialRef = useRef<BillTemplate | null>(null)
  const [generatedBills, setGeneratedBills] = useState<GeneratedBill[] | null>(null)

  // Load apartment + template
  useEffect(() => {
    if (!apartmentId) return
    let alive = true

    async function load() {
      try {
        const [ap, remote] = await Promise.all([
          apartments.get(apartmentId),
          billTemplateApi.fetch(apartmentId).catch(() => null),
        ])
        if (!alive) return
        setApartment(ap)
        const rates: ApartmentRates = {
          waterRate: ap.waterRate,
          electricRate: ap.electricRate,
          monthlyRate: ap.monthlyRate,
        }
        const local = loadBillTemplate(apartmentId, {
          businessName: ap.name,
          address: ap.address ?? '',
        }, rates)
        const merged = remote ?? local
        // Fill empty fields from apartment data so user doesn't re-enter
        if (!merged.businessName && ap.name) merged.businessName = ap.name
        if (!merged.address && ap.address) merged.address = ap.address
        setTpl(merged)
        initialRef.current = merged
      } catch (err: any) {
        if (!alive) return
        if (err.status === 404) {
          void message.error('ไม่พบหอพัก')
          navigate('/apartments', { replace: true })
          return
        }
        const local = loadBillTemplate(apartmentId)
        setTpl(local)
        initialRef.current = local
      }
    }
    void load()
    return () => { alive = false }
  }, [apartmentId, message, navigate])

  const update = useCallback(
    (patch: Partial<BillTemplate>) =>
      setTpl((prev) => (prev ? { ...prev, ...patch } : prev)),
    [],
  )

  const updateItem = useCallback(
    (idx: number, patch: Partial<BillItem>) =>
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
            { id: newItemId(), label: '', hasMeter: false, unitPrice: 0, defaultQty: 1 },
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
      const saved = await billTemplateApi.save(apartmentId, tpl)
      saveBillTemplate(apartmentId, saved)
      setTpl(saved)
      initialRef.current = saved
      void message.success('บันทึกเทมเพลตเรียบร้อยแล้ว')
    } catch (err: any) {
      void message.error(err.message ?? 'บันทึกไม่สำเร็จ')
    } finally {
      setSaving(false)
    }
  }

  function handleReset() {
    const rates: ApartmentRates = {
      waterRate: apartment?.waterRate,
      electricRate: apartment?.electricRate,
      monthlyRate: apartment?.monthlyRate,
    }
    const fresh = loadBillTemplate('', {
      businessName: apartment?.name ?? '',
      address: apartment?.address ?? '',
    }, rates)
    setTpl(fresh)
  }

  const grandTotal = useMemo(() => {
    if (!tpl) return 0
    return tpl.items.reduce((sum, it) => sum + computeLineTotal(it, it.defaultQty), 0)
  }, [tpl])

  // ─── Render ───────────────────────────────────────────────────────────────

  if (generatedBills && generatedBills.length > 0) {
    return (
      <BillPrintView
        bills={generatedBills}
        onBack={() => setGeneratedBills(null)}
      />
    )
  }

  if (!tpl) {
    return (
      <div className="space-y-6">
        <Card className="border-sky-900/10"><Skeleton active paragraph={{ rows: 8 }} /></Card>
      </div>
    )
  }

  // ─── EDITOR PANEL ─────────────────────────────────────────────────────

  const editorPanel = (
    <div className="space-y-5">
      {/* Header Section */}
      <Card
        size="small"
        title={<Text strong>🏢 ข้อมูลหัวบิล</Text>}
        className="border-sky-900/10"
      >
        <div className="space-y-3">
          <div>
            <Text type="secondary" className="text-xs">ชื่อเอกสาร</Text>
            <Input value={tpl.title} onChange={(e) => update({ title: e.target.value })} placeholder="ใบแจ้งหนี้/ใบเสร็จรับเงิน" />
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

      {/* Items Section */}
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
                  placeholder="ชื่อรายการ เช่น ค่าน้ำ"
                  value={item.label}
                  onChange={(e) => updateItem(idx, { label: e.target.value })}
                />
                <Row gutter={8}>
                  <Col xs={12} sm={8}>
                    <Text type="secondary" className="text-xs">ราคา/หน่วย</Text>
                    <InputNumber
                      min={0}
                      step={0.5}
                      value={item.unitPrice}
                      onChange={(v) => updateItem(idx, { unitPrice: v ?? 0 })}
                      className="!w-full"
                      addonAfter="฿"
                    />
                  </Col>
                  <Col xs={12} sm={8}>
                    <Text type="secondary" className="text-xs">จำนวนเริ่มต้น</Text>
                    <InputNumber
                      min={0}
                      step={1}
                      value={item.defaultQty}
                      onChange={(v) => updateItem(idx, { defaultQty: v ?? 1 })}
                      className="!w-full"
                    />
                  </Col>
                  <Col xs={12} sm={8}>
                    <Text type="secondary" className="text-xs">ขั้นต่ำ (บาท)</Text>
                    <InputNumber
                      min={0}
                      step={1}
                      value={item.minCharge ?? undefined}
                      onChange={(v) => updateItem(idx, { minCharge: v == null ? undefined : v })}
                      className="!w-full"
                      placeholder="ไม่มี"
                    />
                  </Col>
                </Row>
                <Checkbox
                  checked={item.hasMeter}
                  onChange={(e) => updateItem(idx, { hasMeter: e.target.checked })}
                >
                  <Text className="text-xs">มีมิเตอร์ (แสดงช่องเลขก่อน/หลัง)</Text>
                </Checkbox>
              </div>
            </div>
          ))}
          {tpl.items.length === 0 && (
            <div className="py-4 text-center text-slate-400">ยังไม่มีรายการ — กดปุ่ม "เพิ่มรายการ"</div>
          )}
        </div>
      </Card>

      {/* Bank & Payment */}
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

      {/* Notices */}
      <Card size="small" title={<Text strong>⚠️ ข้อความแจ้งเตือน</Text>} className="border-sky-900/10">
        <div className="space-y-3">
          <div>
            <Text type="secondary" className="text-xs">กำหนดชำระ</Text>
            <Input value={tpl.dueNotice} onChange={(e) => update({ dueNotice: e.target.value })} placeholder="กรุณาชำระภายในวันที่ 5 ของเดือน" />
          </div>
          <div>
            <Text type="secondary" className="text-xs">ค่าปรับล่าช้า</Text>
            <Input value={tpl.lateFeeNotice} onChange={(e) => update({ lateFeeNotice: e.target.value })} placeholder="เกินกำหนดปรับวันละ 100 บาท" />
          </div>
        </div>
      </Card>
    </div>
  )

  // ─── PREVIEW PANEL ────────────────────────────────────────────────────

  const previewPanel = (
    <div className="overflow-auto">
      <div className="bill-preview-scale">
        <BillPreview tpl={tpl} grandTotal={grandTotal} />
      </div>
    </div>
  )

  return (
    <div className="space-y-4">
      <Breadcrumb
        items={[
          { title: <Link to="/">หน้าหลัก</Link> },
          { title: <Link to="/apartments">หอพักของฉัน</Link> },
          { title: <Link to={`/apartments/${apartmentId}/rooms`}>{apartment?.name ?? '...'}</Link> },
          { title: 'เทมเพลตบิล' },
        ]}
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <Button icon={<ArrowLeftOutlined />} onClick={() => navigate(`/apartments/${apartmentId}/rooms`)} />
          <div>
            <Title level={3} className="!mb-0">
              <FormOutlined className="mr-2 text-[#1e5a8a]" />
              เทมเพลตใบแจ้งหนี้
            </Title>
            <Paragraph className="!mb-0 text-sm text-slate-500">
              ปรับแต่งรูปแบบบิลของ {apartment?.name ?? '...'}
            </Paragraph>
          </div>
        </div>
        {activeTab !== 'generate' ? (
          <Space wrap>
            <Button icon={<HistoryOutlined />} onClick={() => navigate(`/apartments/${apartmentId}/bills`)}>ประวัติบิล</Button>
            <Tooltip title="รีเซ็ตเป็นค่าเริ่มต้น">
              <Button icon={<ReloadOutlined />} onClick={handleReset}>รีเซ็ต</Button>
            </Tooltip>
            <Button type="primary" icon={<SaveOutlined />} onClick={handleSave} loading={saving} size="large">
              บันทึก
            </Button>
          </Space>
        ) : (
          <Button icon={<HistoryOutlined />} onClick={() => navigate(`/apartments/${apartmentId}/bills`)}>ประวัติบิล</Button>
        )}
      </div>

      {/* Tab bar */}
      <div className="lg:hidden mb-4">
        <Tabs
          activeKey={activeTab}
          onChange={setActiveTab}
          items={[
            { key: 'edit', label: <><FormOutlined /> แก้ไข</> },
            { key: 'preview', label: <><EyeOutlined /> ตัวอย่าง</> },
            { key: 'generate', label: <><PrinterOutlined /> สร้างบิล</> },
          ]}
        />
      </div>

      {/* Desktop generate tab button */}
      <div className="hidden lg:block mb-6">
        <Tabs
          activeKey={activeTab}
          onChange={setActiveTab}
          items={[
            { key: 'edit', label: <><FormOutlined /> แก้ไข / ตัวอย่าง</> },
            { key: 'generate', label: <><PrinterOutlined /> สร้างบิล</> },
          ]}
        />
      </div>

      {/* Desktop: side-by-side / Mobile: tabs */}
      {activeTab === 'generate' ? (
        <BillGeneratorPanel
          apartmentId={apartmentId}
          tpl={tpl}
          onGenerated={(bills) => setGeneratedBills(bills)}
        />
      ) : (
        <>
          <div className="hidden lg:grid lg:grid-cols-2 lg:gap-5">
            <div>{editorPanel}</div>
            <div className="sticky top-20 self-start">
              <Card title={<><EyeOutlined className="mr-2" />ตัวอย่างบิล</>} className="border-sky-900/10">
                {previewPanel}
              </Card>
            </div>
          </div>

          <div className="lg:hidden">
            {activeTab === 'edit' && (
              <div className="space-y-4">
                {editorPanel}
                {/* Collapsible inline preview so owners can peek at the
                    rendered bill without leaving the edit tab. Closed by
                    default to save scroll space. The dedicated "ตัวอย่าง"
                    tab still gives a full-screen view when needed. */}
                <Collapse
                  size="small"
                  items={[
                    {
                      key: 'inline-preview',
                      label: (
                        <span>
                          <EyeOutlined className="mr-2" />
                          ดูตัวอย่างบิลทันที (แตะเพื่อเปิด)
                        </span>
                      ),
                      children: previewPanel,
                    },
                  ]}
                />
              </div>
            )}
            {activeTab === 'preview' && previewPanel}
          </div>
        </>
      )}
    </div>
  )
}

// ─── Bill Preview Component ─────────────────────────────────────────────────

function BillPreview({ tpl, grandTotal }: { tpl: BillTemplate; grandTotal: number }) {
  return (
    <div
      className="mx-auto w-full max-w-[600px] rounded-lg border border-slate-200 bg-white p-4 text-[11px] leading-relaxed text-slate-800 shadow-sm sm:p-5"
      style={{ fontFamily: "'Noto Sans Thai', 'Inter', sans-serif" }}
    >
      {/* Header */}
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
          {tpl.title || 'ใบแจ้งหนี้/ใบเสร็จรับเงิน'}
        </div>
        {tpl.businessName && <div className="text-sm font-semibold text-[#1e5a8a]">{tpl.businessName}</div>}
        {tpl.address && <div className="text-[10px] text-slate-500">{tpl.address}</div>}
        {tpl.contactLine && <div className="text-[10px] text-slate-500">{tpl.contactLine}</div>}
      </div>

      {/* Room / Date placeholder */}
      <div className="mb-3 grid grid-cols-2 gap-1 rounded bg-slate-50 px-3 py-1.5 text-[10px] sm:grid-cols-3 sm:gap-2">
        <span>ห้องเลขที่: <strong className="text-[#1e5a8a]">___</strong></span>
        <span>ชื่อผู้เช่า: <strong>_______________</strong></span>
        <span className="col-span-2 sm:col-span-1">ประจำเดือน: <strong>___/____</strong></span>
      </div>

      {/* Items Table */}
      <table className="mb-3 w-full border-collapse text-[10px]">
        <thead>
          <tr className="bg-[#1e5a8a] text-white">
            <th className="rounded-tl px-2 py-1.5 text-left font-medium">รายการ</th>
            <th className="px-2 py-1.5 text-center font-medium">ก่อน</th>
            <th className="px-2 py-1.5 text-center font-medium">หลัง</th>
            <th className="px-2 py-1.5 text-center font-medium">หน่วย</th>
            <th className="px-2 py-1.5 text-center font-medium">ราคา/หน่วย</th>
            <th className="rounded-tr px-2 py-1.5 text-right font-medium">จำนวนเงิน</th>
          </tr>
        </thead>
        <tbody>
          {tpl.items.map((item, idx) => {
            const total = computeLineTotal(item, item.defaultQty)
            return (
              <tr key={item.id} className={idx % 2 === 0 ? 'bg-white' : 'bg-slate-50'}>
                <td className="border-b border-slate-100 px-2 py-1.5">
                  {item.label || '—'}
                  {item.minCharge != null && (
                    <span className="ml-1 text-[9px] text-slate-400">(ขั้นต่ำ {thb.format(item.minCharge)} ฿)</span>
                  )}
                </td>
                <td className="border-b border-slate-100 px-2 py-1.5 text-center text-slate-400">
                  {item.hasMeter ? '___' : '—'}
                </td>
                <td className="border-b border-slate-100 px-2 py-1.5 text-center text-slate-400">
                  {item.hasMeter ? '___' : '—'}
                </td>
                <td className="border-b border-slate-100 px-2 py-1.5 text-center">{item.defaultQty}</td>
                <td className="border-b border-slate-100 px-2 py-1.5 text-center">{thb.format(item.unitPrice)}</td>
                <td className="border-b border-slate-100 px-2 py-1.5 text-right font-semibold">{thb.format(total)}</td>
              </tr>
            )
          })}
        </tbody>
        <tfoot>
          <tr className="bg-[#1e5a8a]/5 font-bold">
            <td
              colSpan={5}
              className="px-2 py-2 text-right text-[#1e5a8a]"
            >
              รวมทั้งสิ้น
            </td>
            <td className="px-2 py-2 text-right text-sm text-[#1e5a8a]">{thb.format(grandTotal)}</td>
          </tr>
        </tfoot>
      </table>

      {/* Payment Info */}
      <div className="mb-3 flex flex-col gap-3 rounded-lg border border-dashed border-slate-300 p-3 sm:flex-row">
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

      {/* Notices */}
      {(tpl.dueNotice || tpl.lateFeeNotice) && (
        <div className="rounded bg-red-50 px-3 py-2 text-[10px] text-red-700">
          {tpl.dueNotice && <div>⚠ {tpl.dueNotice}</div>}
          {tpl.lateFeeNotice && <div>⚠ {tpl.lateFeeNotice}</div>}
        </div>
      )}
    </div>
  )
}
