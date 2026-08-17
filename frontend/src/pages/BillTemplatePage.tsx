import {
  DeleteOutlined,
  PlusOutlined,
  SaveOutlined,
  UploadOutlined,
  EyeOutlined,
  FormOutlined,
  HomeOutlined,
  ReloadOutlined,
  PrinterOutlined,
  HistoryOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Checkbox,
  Col,
  Collapse,
  Divider,
  Input,
  InputNumber,
  Row,
  Select,
  Skeleton,
  Slider,
  Space,
  Switch,
  Tabs,
  Tooltip,
  Typography,
  Upload,
} from 'antd'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { apartments, apartmentRole, type Apartment } from '../lib/apartments'
import { fileToDataUrl, resizeImage } from '../lib/imageUpload'
import { useApartmentCtx } from '../lib/layoutCtx'
import { extractPromptPayFromDataUrl } from '../lib/promptpay'
import { useServiceRates } from '../lib/serviceRates'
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
import {
  apartmentProfileApi,
  applyProfile,
  blankSharedFields,
  EMPTY_PROFILE,
  pickSharedFromTemplate,
  type ApartmentProfile,
} from '../lib/apartmentProfile'
import { BillGeneratorPanel } from '../components/BillGeneratorPanel'
import { ensureSiblingBillTemplates } from '../lib/ensureSiblingTemplates'

const { Title, Paragraph, Text } = Typography

// Thai bank codes used by EasySlip in `receiver.bank.id`. Listed roughly
// in descending order of how often we'd expect Thai apartment owners to
// receive transfers — common consumer banks first, then specialty banks.
// Codes are the official Bank of Thailand 3-digit identifiers.
type ThaiBank = { code: string; thai: string; english: string }
const THAI_BANKS: ThaiBank[] = [
  { code: '002', thai: 'ธนาคารกรุงเทพ', english: 'BBL' },
  { code: '004', thai: 'ธนาคารกสิกรไทย', english: 'KBank' },
  { code: '006', thai: 'ธนาคารกรุงไทย', english: 'KTB' },
  { code: '011', thai: 'ทหารไทยธนชาต', english: 'TTB' },
  { code: '014', thai: 'ธนาคารไทยพาณิชย์', english: 'SCB' },
  { code: '025', thai: 'ธนาคารกรุงศรีอยุธยา', english: 'Krungsri' },
  { code: '030', thai: 'ธนาคารออมสิน', english: 'GSB' },
  { code: '022', thai: 'ซีไอเอ็มบีไทย', english: 'CIMB Thai' },
  { code: '024', thai: 'ยูโอบี', english: 'UOB' },
  { code: '029', thai: 'อาคารสงเคราะห์', english: 'GHB' },
  { code: '034', thai: 'ธ.ก.ส.', english: 'BAAC' },
  { code: '069', thai: 'เกียรตินาคินภัทร', english: 'KKP' },
  { code: '070', thai: 'ไอซีบีซี (ไทย)', english: 'ICBC' },
  { code: '067', thai: 'ทิสโก้', english: 'TISCO' },
  { code: '073', thai: 'แลนด์ แอนด์ เฮ้าส์', english: 'LH Bank' },
  { code: '098', thai: 'ธพว.', english: 'SME Bank' },
  { code: '020', thai: 'สแตนดาร์ดชาร์เตอร์ด', english: 'SCBT' },
  { code: '071', thai: 'ซิตี้แบงก์', english: 'Citibank' },
]

function promptPayKindLabel(kind: string | undefined): string {
  switch (kind) {
    case 'mobile':
      return 'เบอร์โทร'
    case 'national_id':
      return 'เลขบัตรประชาชน'
    case 'ewallet':
      return 'e-Wallet'
    default:
      return 'PromptPay'
  }
}

// SlipVerifyReadiness — master switch + checklist for the paid auto-
// verify feature. The toggle is the primary control; the checklist
// below it shows whether the data on this page is enough for the
// feature to actually do something. Three visual states:
//
//   - OFF: gray, neutral wording — bot will still receive slips and let
//     owner handle manually.
//   - ON + missing pieces: amber warning, checklist shows what's left.
//   - ON + complete: green confirmation.
function SlipVerifyReadiness({
  tpl,
  onToggle,
}: {
  tpl: BillTemplate
  onToggle: (next: boolean) => void
}) {
  // Defensive `?? ''`: these fields are `omitempty` on the wire, so a gap in
  // normalization anywhere upstream lands here as undefined. A readiness
  // *indicator* must never be what takes the settings page down.
  const hasName = !!((tpl.bankAccountName ?? '').trim() || (tpl.bankAccountNameEn ?? '').trim())
  const hasBank = !!tpl.bankId
  const hasAccount = !!(tpl.bankAccountNumber ?? '').trim()
  const hasPromptPay = !!tpl.promptPayId
  // EasySlip's pairings need one identity + a name.
  const dataReady = hasName && (hasPromptPay || (hasBank && hasAccount) || hasAccount)
  const enabled = tpl.slipVerifyEnabled

  const tone: 'success' | 'warning' | 'idle' = !enabled
    ? 'idle'
    : dataReady
      ? 'success'
      : 'warning'

  const palette = {
    success: {
      bg: '#dcfce7',
      border: '#16a34a',
      title: 'พร้อมใช้งาน — ระบบจะตรวจสอบสลิปและมาร์คบิลให้อัตโนมัติ',
    },
    warning: {
      bg: '#fef3c7',
      border: '#d97706',
      title: 'เปิดอยู่ แต่ข้อมูลยังไม่ครบ — กรอกข้อมูลด้านบนให้ครบก่อน',
    },
    idle: {
      bg: '#f1f5f9',
      border: '#94a3b8',
      title: 'ปิดอยู่ — เจ้าของหอจะตรวจสอบสลิปเองในแชท LINE',
    },
  }[tone]

  return (
    <div
      style={{
        background: palette.bg,
        borderLeft: `3px solid ${palette.border}`,
        borderRadius: 6,
        padding: '12px 14px',
      }}
    >
      {/* Master switch row */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <Text strong style={{ fontSize: 14 }}>
            🔐 ตรวจสอบสลิปอัตโนมัติและมาร์คบิลให้
          </Text>
          <div>
            <Text type="secondary" className="text-[11px]">
              ฟีเจอร์เสริม (Premium)
            </Text>
          </div>
        </div>
        <Switch
          checked={enabled}
          onChange={onToggle}
          checkedChildren="เปิด"
          unCheckedChildren="ปิด"
        />
      </div>

      <div
        style={{
          marginTop: 10,
          padding: '8px 10px',
          background: '#ffffff80',
          borderRadius: 4,
          fontSize: 12,
        }}
      >
        <Text strong style={{ color: palette.border, display: 'block' }}>
          {palette.title}
        </Text>
        {enabled && (
          <div className="mt-2 flex flex-wrap gap-x-3 gap-y-1">
            <ChecklistItem ok={hasBank} label="ธนาคาร" />
            <ChecklistItem ok={hasAccount} label="เลขบัญชี" />
            <ChecklistItem ok={hasName} label="ชื่อบัญชี (ไทย/อังกฤษ อย่างน้อย 1)" />
            <ChecklistItem ok={hasPromptPay} label="QR พร้อมเพย์" optional />
          </div>
        )}
        {!enabled && (
          <Text type="secondary" style={{ display: 'block', marginTop: 4 }}>
            เมื่อเปิดใช้งาน ระบบจะใช้ EasySlip ตรวจผู้รับเงินในสลิปกับข้อมูลด้านบน
            และมาร์คบิลที่ยอดตรงกันให้อัตโนมัติ — รองรับการแบ่งจ่ายหลายบิลด้วย
          </Text>
        )}
      </div>
    </div>
  )
}

function ChecklistItem({
  ok,
  label,
  optional,
}: {
  ok: boolean
  label: string
  optional?: boolean
}) {
  return (
    <span style={{ color: ok ? '#16a34a' : '#94a3b8' }}>
      {ok ? '✓' : '○'} {label}
      {optional && <span style={{ color: '#94a3b8' }}> (ทางเลือก)</span>}
    </span>
  )
}

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

// ─── Component ──────────────────────────────────────────────────────────────

export function BillTemplatePage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message } = AntApp.useApp()
  const { reloadUser } = useApartmentCtx()
  const rates = useServiceRates()

  // The "สร้างบิล" sidebar item routes to /create-bill, and `?tab=generate`
  // lets external buttons (BillHistory / Apartments / Rooms) deep-link straight
  // to the generate tab — both open it without clicking into edit-config first.
  // Default stays "edit" for the "ตั้งค่าบิลรายเดือน" (/bill-template) entry.
  const [searchParams] = useSearchParams()
  const { pathname } = useLocation()
  const initialTab =
    searchParams.get('tab') === 'single'
      ? 'single'
      : searchParams.get('tab') === 'generate' || pathname.endsWith('/create-bill')
        ? 'generate'
        : 'edit'

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [tpl, setTpl] = useState<BillTemplate | null>(null)
  const [profile, setProfile] = useState<ApartmentProfile | null>(null)
  const [saving, setSaving] = useState(false)
  const [activeTab, setActiveTab] = useState(initialTab)
  // /create-bill and /bill-template render this same component, so React reuses
  // the instance when navigating between them — sync the active tab to the route
  // (the user can still switch tabs freely within a page; that won't re-fire
  // this because initialTab only changes when the path/query changes).
  useEffect(() => {
    setActiveTab(initialTab)
  }, [initialTab])
  const initialRef = useRef<BillTemplate | null>(null)
  const [generatedBills, setGeneratedBills] = useState<GeneratedBill[] | null>(null)

  // Apartment-level penalty settings. Source of truth is the apartment
  // doc — we mirror them here so owners can edit them right next to
  // the bill template they already think of as "bill behavior." On save,
  // these get sent via apartments.update() in parallel with the template
  // save. The reference snapshot is for detecting when nothing changed
  // (so we skip the extra PUT).
  type PenaltySettings = {
    dueDay: number
    penaltyPerDay: number
    penaltyEnabled: boolean
    autoReminderEnabled: boolean
  }
  const [penalty, setPenalty] = useState<PenaltySettings | null>(null)
  const penaltyRef = useRef<PenaltySettings | null>(null)

  // Load apartment + template
  useEffect(() => {
    if (!apartmentId) return
    let alive = true

    async function load() {
      try {
        const [ap, remote, prof] = await Promise.all([
          apartments.get(apartmentId),
          billTemplateApi.fetch(apartmentId).catch(() => null),
          apartmentProfileApi.fetch(apartmentId).catch(() => null),
        ])
        if (!alive) return
        setApartment(ap)
        setProfile(prof)
        const initialPenalty: PenaltySettings = {
          dueDay: ap.dueDay ?? 5,
          penaltyPerDay: ap.penaltyPerDay ?? 100,
          penaltyEnabled: ap.penaltyEnabled ?? true,
          autoReminderEnabled: ap.autoReminderEnabled ?? true,
        }
        setPenalty(initialPenalty)
        penaltyRef.current = initialPenalty
        const rates: ApartmentRates = {
          waterRate: ap.waterRate,
          electricRate: ap.electricRate,
          monthlyRate: ap.monthlyRate,
        }
        const local = loadBillTemplate(apartmentId, {
          businessName: ap.name,
          address: ap.address ?? '',
        }, rates)
        // The shared identity + payment fields live on the apartment profile;
        // show them in this page's inputs (editing them here saves to the profile,
        // so it applies to every document type).
        const merged = applyProfile(remote ?? local, prof)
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
      // For QR uploads we ALSO decode the EMV TLV inside the QR
      // immediately so the slip-verification panel can show the owner
      // the auto-detected PromptPay ID without waiting for save. Decode
      // is done from the resized data URL (300x300 is plenty of pixels
      // for jsqr). Failures here are silent — the user can still save
      // and let the server's own decoder run as a fallback.
      if (field === 'qrDataUrl') {
        const pp = await extractPromptPayFromDataUrl(resized).catch(() => null)
        update({
          qrDataUrl: resized,
          promptPayId: pp?.value ?? '',
          promptPayIdKind: pp?.kind ?? '',
        })
        if (pp) {
          void message.success('อ่านเลขพร้อมเพย์จาก QR สำเร็จ')
        } else {
          void message.warning('อ่าน QR ไม่ออก — ตรวจสอบความคมชัดของรูป')
        }
      } else {
        update({ [field]: resized })
      }
    } catch {
      void message.error('อัปโหลดรูปไม่สำเร็จ')
    }
  }

  async function handleSave() {
    if (!tpl || !apartmentId) return
    setSaving(true)
    try {
      // Two saves can race independently:
      //   1. Bill template (always required when this page is open)
      //   2. Apartment penalty settings (only when the owner actually
      //      changed one — saves a needless PUT + 403 risk for Managers
      //      who don't have edit-apartment-meta permission).
      const penaltyChanged =
        penalty &&
        penaltyRef.current &&
        (penalty.dueDay !== penaltyRef.current.dueDay ||
          penalty.penaltyPerDay !== penaltyRef.current.penaltyPerDay ||
          penalty.penaltyEnabled !== penaltyRef.current.penaltyEnabled ||
          penalty.autoReminderEnabled !== penaltyRef.current.autoReminderEnabled)

      // Shared identity+payment fields go to the apartment PROFILE (so they
      // apply to every document type); the template stores them BLANK so it
      // always inherits. Merge over the current profile so fields this template
      // doesn't carry are preserved.
      const nextProfile = { ...(profile ?? EMPTY_PROFILE), ...pickSharedFromTemplate(tpl) }
      const [saved, savedProfile, updatedApt] = await Promise.all([
        billTemplateApi.save(apartmentId, blankSharedFields(tpl)),
        apartmentProfileApi.save(apartmentId, nextProfile),
        penaltyChanged
          ? apartments.update(apartmentId, {
              dueDay: penalty.dueDay,
              penaltyPerDay: penalty.penaltyPerDay,
              penaltyEnabled: penalty.penaltyEnabled,
              autoReminderEnabled: penalty.autoReminderEnabled,
            })
          : Promise.resolve(null),
      ])
      setProfile(savedProfile)
      const shown = applyProfile(saved, savedProfile)
      saveBillTemplate(apartmentId, saved)
      setTpl(shown)
      initialRef.current = shown
      if (updatedApt) {
        setApartment(updatedApt)
        const next: PenaltySettings = {
          dueDay: updatedApt.dueDay ?? penalty!.dueDay,
          penaltyPerDay: updatedApt.penaltyPerDay ?? penalty!.penaltyPerDay,
          penaltyEnabled: updatedApt.penaltyEnabled ?? penalty!.penaltyEnabled,
          autoReminderEnabled:
            updatedApt.autoReminderEnabled ?? penalty!.autoReminderEnabled,
        }
        setPenalty(next)
        penaltyRef.current = next
      }
      void message.success('บันทึกรูปแบบเรียบร้อยแล้ว')
      // One save covers all documents: create any sibling template (move-in /
      // reservation) that was never saved, so those flows work without the
      // owner ever opening their settings pages.
      void ensureSiblingBillTemplates(apartmentId, 'bill').then((created) => {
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
        creditPerBill={tpl?.slipVerifyEnabled ? rates.lineSendVerifiedCharge : rates.lineSendCharge}
        onCreditsChanged={reloadUser}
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

      {/* Bank & Payment — unified card. Owners fill in their receiving
          account once; the same data drives both the bill display and
          the automatic slip verification (EasySlip). A readiness
          indicator at the bottom tells them at a glance whether
          auto-verification will work. */}
      <Card
        size="small"
        title={<Text strong>🏦 บัญชีรับเงิน</Text>}
        className="border-sky-900/10"
      >
        <div className="space-y-4">
          {/* Section 1: Account details */}
          <div className="space-y-3">
            <Row gutter={12}>
              <Col xs={24} sm={12}>
                <Text type="secondary" className="text-xs">ธนาคาร</Text>
                <Select
                  value={tpl.bankId || undefined}
                  onChange={(v: string | undefined) => {
                    const bank = THAI_BANKS.find((b) => b.code === v)
                    update({
                      bankId: v ?? '',
                      // Keep bankName in sync so the printed bill still
                      // shows the right name without owners filling two
                      // fields. Empty when cleared.
                      bankName: bank?.thai ?? '',
                    })
                  }}
                  placeholder="เลือกธนาคารของบัญชี"
                  style={{ width: '100%' }}
                  allowClear
                  showSearch
                  optionFilterProp="label"
                  options={THAI_BANKS.map((b) => ({
                    value: b.code,
                    label: `${b.thai} (${b.english}) — ${b.code}`,
                  }))}
                />
              </Col>
              <Col xs={24} sm={12}>
                <Text type="secondary" className="text-xs">เลขบัญชี</Text>
                <Input
                  value={tpl.bankAccountNumber}
                  onChange={(e) => update({ bankAccountNumber: e.target.value })}
                  placeholder="xxx-x-xxxxx-x"
                />
              </Col>
            </Row>
            <Row gutter={12}>
              <Col xs={24} sm={12}>
                <Text type="secondary" className="text-xs">ชื่อบัญชี (ภาษาไทย)</Text>
                <Input
                  value={tpl.bankAccountName}
                  onChange={(e) => update({ bankAccountName: e.target.value })}
                  placeholder="นายสมชาย ใจดี"
                />
              </Col>
              <Col xs={24} sm={12}>
                <Text type="secondary" className="text-xs">
                  ชื่อบัญชี (ภาษาอังกฤษ) <Text type="secondary" className="text-[10px]">— ไม่บังคับ</Text>
                </Text>
                <Input
                  value={tpl.bankAccountNameEn}
                  onChange={(e) => update({ bankAccountNameEn: e.target.value })}
                  placeholder="MR. SOMCHAI JAIDEE"
                />
              </Col>
            </Row>
          </div>

          <Divider className="!my-2" />

          {/* Section 2: QR for tenant scanning */}
          <div className="space-y-2">
            <Text type="secondary" className="text-xs">
              QR Code สำหรับให้ผู้เช่าสแกนจ่าย (พร้อมเพย์)
            </Text>
            <div className="flex flex-wrap items-center gap-3">
              {tpl.qrDataUrl && (
                <img src={tpl.qrDataUrl} alt="QR" className="h-16 w-16 rounded border object-contain" />
              )}
              <Upload
                accept="image/*"
                showUploadList={false}
                beforeUpload={(file) => { void handleImageUpload(file as unknown as File, 'qrDataUrl', 300, 300); return false }}
              >
                <Button icon={<UploadOutlined />} size="small">
                  {tpl.qrDataUrl ? 'เปลี่ยนรูป QR' : 'เลือกรูป QR'}
                </Button>
              </Upload>
              {tpl.qrDataUrl && (
                <Button
                  size="small"
                  danger
                  onClick={() =>
                    update({ qrDataUrl: '', promptPayId: '', promptPayIdKind: '' })
                  }
                >
                  ลบ
                </Button>
              )}
            </div>
            {tpl.qrDataUrl && (
              <div className="text-xs">
                {tpl.promptPayId ? (
                  <Text type="success">
                    ✓ อ่านพร้อมเพย์อัตโนมัติ: {promptPayKindLabel(tpl.promptPayIdKind)}{' '}
                    <Text strong style={{ fontFamily: 'monospace' }}>{tpl.promptPayId}</Text>
                  </Text>
                ) : (
                  <Text type="warning">
                    ⚠ อ่าน QR ไม่ออก — รูปอาจเบลอหรือไม่ใช่ QR พร้อมเพย์
                  </Text>
                )}
              </div>
            )}
            <Input
              value={tpl.qrCaption}
              onChange={(e) => update({ qrCaption: e.target.value })}
              placeholder="คำอธิบายใต้ QR — เช่น สแกนจ่ายผ่านพร้อมเพย์"
            />
          </div>

          <Divider className="!my-2" />

          {/* Section 3: Auto-verification master switch + readiness */}
          <SlipVerifyReadiness
            tpl={tpl}
            onToggle={(next) => update({ slipVerifyEnabled: next })}
          />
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

      {/* Penalty & due-date — mirrors ApartmentsPage edit modal. Only
          Owner / CoOwner can change these (Manager sees them read-only
          banner). Save here fires PUT /apartments alongside the
          template save. */}
      {penalty && (
        <Card
          size="small"
          title={<Text strong>📅 กำหนดชำระ &amp; ค่าปรับล่าช้า</Text>}
          className="border-sky-900/10"
          extra={
            <Text type="secondary" className="!text-xs">
              บังคับใช้กับบิลใหม่ที่สร้างต่อจากนี้
            </Text>
          }
        >
          {apartmentRole.canEditPrivileged(apartment) ? (
            <div className="space-y-3">
              <Row gutter={12}>
                <Col xs={24} sm={8}>
                  <Text type="secondary" className="text-xs">
                    ครบกำหนดวันที่
                  </Text>
                  <InputNumber
                    min={1}
                    max={28}
                    step={1}
                    value={penalty.dueDay}
                    onChange={(v) =>
                      setPenalty({ ...penalty, dueDay: typeof v === 'number' ? v : 5 })
                    }
                    className="!w-full"
                    addonAfter="ของเดือน"
                  />
                </Col>
                <Col xs={24} sm={10}>
                  <Text type="secondary" className="text-xs">
                    ค่าปรับล่าช้า
                  </Text>
                  <InputNumber
                    min={0}
                    step={10}
                    value={penalty.penaltyPerDay}
                    onChange={(v) =>
                      setPenalty({
                        ...penalty,
                        penaltyPerDay: typeof v === 'number' ? v : 0,
                      })
                    }
                    className="!w-full"
                    addonAfter="บาท/วัน"
                  />
                </Col>
                <Col xs={24} sm={6}>
                  <Text type="secondary" className="text-xs">
                    เปิดใช้งานค่าปรับ
                  </Text>
                  <div>
                    <Switch
                      checked={penalty.penaltyEnabled}
                      onChange={(v) => setPenalty({ ...penalty, penaltyEnabled: v })}
                      checkedChildren="เปิด"
                      unCheckedChildren="ปิด"
                    />
                  </div>
                </Col>
              </Row>
              <div className="rounded-lg bg-slate-50 px-3 py-2">
                <div className="flex items-center justify-between gap-2">
                  <div>
                    <Text strong className="text-sm">
                      แจ้งเตือนอัตโนมัติทาง LINE (ทุกวันที่ค้างชำระ)
                    </Text>
                    <div className="text-[11px] text-slate-500">
                      ส่งเฉพาะผู้เช่าที่เชื่อม LINE และไม่ส่งซ้ำในวันเดียวกัน · 09:00–21:00
                    </div>
                  </div>
                  <Switch
                    checked={penalty.autoReminderEnabled}
                    onChange={(v) =>
                      setPenalty({ ...penalty, autoReminderEnabled: v })
                    }
                    checkedChildren="เปิด"
                    unCheckedChildren="ปิด"
                  />
                </div>
              </div>
            </div>
          ) : (
            <div className="rounded-lg bg-slate-50 px-3 py-2 text-sm text-slate-600">
              <div>
                ครบกำหนด: วันที่ <Text strong>{penalty.dueDay}</Text> ของเดือน
              </div>
              <div>
                ค่าปรับ:{' '}
                <Text strong>{penalty.penaltyEnabled ? `${penalty.penaltyPerDay} บาท/วัน` : 'ปิดอยู่'}</Text>
              </div>
              <div>
                แจ้งเตือนอัตโนมัติ:{' '}
                <Text strong>{penalty.autoReminderEnabled ? 'เปิด' : 'ปิด'}</Text>
              </div>
              <div className="mt-1 text-[11px] text-slate-400">
                เฉพาะเจ้าของและเจ้าของร่วมเท่านั้นที่แก้ไขได้
              </div>
            </div>
          )}
        </Card>
      )}
    </div>
  )

  // ─── PREVIEW PANEL ────────────────────────────────────────────────────
  // Fill blank shared fields (logo/bank/QR) from the shared apartment profile so
  // the preview matches what an issued bill will show (the backend resolves the
  // same way at issue time).
  const previewTpl = tpl ? applyProfile(tpl, profile) : tpl

  const previewPanel = (
    <div className="overflow-auto">
      <div className="bill-preview-scale">
        <BillPreview tpl={previewTpl} grandTotal={grandTotal} />
      </div>
    </div>
  )

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <Title level={3} className="!mb-0">
            <FormOutlined className="mr-2 text-[#1e5a8a]" />
            รูปแบบใบแจ้งหนี้
          </Title>
          <Paragraph className="!mb-0 text-sm text-slate-500">
            ปรับแต่งรูปแบบบิลของ {apartment?.name ?? '...'}
          </Paragraph>
        </div>
        {activeTab !== 'generate' && activeTab !== 'single' ? (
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
      {/* Phone/tablet: four tabs must fit 343px without clipping — short
          labels, small size. Same keys as the desktop bar. */}
      <div className="lg:hidden mb-4">
        <Tabs
          activeKey={activeTab}
          onChange={setActiveTab}
          size="small"
          tabBarGutter={14}
          items={[
            { key: 'edit', label: <><FormOutlined /> แก้ไข</> },
            { key: 'preview', label: <><EyeOutlined /> ตัวอย่าง</> },
            { key: 'generate', label: <><PrinterOutlined /> บิลทุกห้อง</> },
            { key: 'single', label: <><HomeOutlined /> บิลรายห้อง</> },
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
            { key: 'generate', label: <><PrinterOutlined /> สร้างบิลทุกห้อง</> },
            { key: 'single', label: <><HomeOutlined /> สร้างบิลรายห้อง</> },
          ]}
        />
      </div>

      {/* Desktop: side-by-side / Mobile: tabs */}
      {activeTab === 'generate' || activeTab === 'single' ? (
        // ONE panel instance for both bill tabs (same key) — switching between
        // "ทุกห้อง" and "รายห้อง" only flips the view; every typed value, draft,
        // dirty flag and last-rent map stays exactly as it was.
        <BillGeneratorPanel
          key="bill-generator"
          apartmentId={apartmentId}
          tpl={tpl}
          mode={activeTab === 'single' ? 'single' : 'all'}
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
