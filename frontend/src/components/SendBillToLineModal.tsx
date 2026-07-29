import { SendOutlined } from '@ant-design/icons'
import {
  Alert,
  App as AntApp,
  Button,
  Modal,
  Skeleton,
  Spin,
  Tag,
  Typography,
} from 'antd'
import { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { BillPrintView } from './BillPrintView'
import { MoveInBillPrintView } from './MoveInBillPrintView'
import { useApartmentCtx } from '../lib/layoutCtx'
import { type Bill, type GeneratedBill } from '../lib/billTemplate'
import { captureBill, type BillCapture } from '../lib/billCapture'
import {
  lineSendApi,
  lineSettingsApi,
  type LineSettings,
} from '../lib/lineSettings'
import {
  SUPPORTED_PLACEHOLDERS,
  renderTemplate,
} from '../lib/messageTemplate'
import { type MoveInBill } from '../lib/moveInTemplate'
import { type MoveOutBill } from '../lib/moveOutBills'
import { MoveOutBillPrintView } from './MoveOutBillPrintView'

const { Text } = Typography

const THAI_MONTHS = [
  '', 'มกราคม', 'กุมภาพันธ์', 'มีนาคม', 'เมษายน',
  'พฤษภาคม', 'มิถุนายน', 'กรกฎาคม', 'สิงหาคม',
  'กันยายน', 'ตุลาคม', 'พฤศจิกายน', 'ธันวาคม',
]

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

function formatThaiDate(yyyymmdd: string): string {
  if (!yyyymmdd) return '—'
  const [y, m, d] = yyyymmdd.split('-')
  if (!y || !m || !d) return yyyymmdd
  return `${d}/${m}/${Number(y) + 543}`
}

type Props = {
  open: boolean
  apartmentId: string
  bill:
    | { kind: 'monthly'; data: Bill }
    | { kind: 'moveIn'; data: MoveInBill }
    | { kind: 'moveOut'; data: MoveOutBill }
    | null
  onClose: () => void
  onSent?: () => void
}

// No per-apartment editor for the move-out message yet — this mirrors the
// backend's DefaultMoveOutBillMessage and is still editable per-send.
const DEFAULT_MOVE_OUT_MESSAGE = `สวัสดีคุณ {ชื่อผู้เช่า} 🙏
สรุปการย้ายออกห้อง {หมายเลขห้อง} ({งวด})

{ยอดรวม}

ขอบคุณที่พักกับเรา หากมีคำถามสอบถามได้เลยนะคะ`

// SendBillToLineModal handles the full pipeline: load apartment LINE
// settings → render the bill offscreen via portal → html2canvas → jsPDF →
// preview to owner with editable message → POST to backend.
export function SendBillToLineModal({ open, apartmentId, bill, onClose, onSent }: Props) {
  const { message } = AntApp.useApp()
  // The header credit pill reads apartment.ownerCredits (the wallet bills +
  // sends are charged to), NOT user.credits — so refreshing the profile
  // alone leaves a stale balance on screen. Reload BOTH so the deduction
  // shows in real time. See ApartmentLayout's `credits` derivation.
  const { reloadUser, reloadApartment } = useApartmentCtx()

  const [settings, setSettings] = useState<LineSettings | null>(null)
  const [loading, setLoading] = useState(false)
  const [capturing, setCapturing] = useState(false)
  const [sending, setSending] = useState(false)
  const [capture, setCapture] = useState<BillCapture | null>(null)
  const [customMessage, setCustomMessage] = useState('')
  const [error, setError] = useState<string | null>(null)

  const printSlotRef = useRef<HTMLDivElement | null>(null)

  // Substitution variables derived from the bill.
  const vars = useMemo(() => buildVars(bill), [bill])

  // Default message comes from the apartment's saved template (or the
  // server's canonical default if the owner hasn't customised yet).
  const initialMessage = useMemo(() => {
    if (!settings) return ''
    if (bill?.kind === 'monthly') {
      const tpl = settings.messageMonthlyBill || settings.defaultMessageMonthlyBill
      return renderTemplate(tpl, vars)
    }
    if (bill?.kind === 'moveIn') {
      const tpl = settings.messageMoveInBill || settings.defaultMessageMoveInBill
      return renderTemplate(tpl, vars)
    }
    if (bill?.kind === 'moveOut') {
      return renderTemplate(DEFAULT_MOVE_OUT_MESSAGE, vars)
    }
    return ''
  }, [settings, bill, vars])

  // Load LINE settings whenever the modal opens.
  useEffect(() => {
    if (!open || !apartmentId) return
    let alive = true
    setLoading(true)
    setError(null)
    setCapture(null)
    setCustomMessage('')
    lineSettingsApi
      .fetch(apartmentId)
      .then((s) => {
        if (alive) setSettings(s)
      })
      .catch((err: any) => {
        if (alive) setError(err?.message ?? 'โหลดการตั้งค่าไม่สำเร็จ')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [open, apartmentId])

  // Initialise message text when settings + bill arrive.
  useEffect(() => {
    if (settings && bill) setCustomMessage(initialMessage)
  }, [settings, bill, initialMessage])

  // Capture the rendered bill once the offscreen view has mounted. We give
  // it a short delay so html2canvas-pro picks up final layout (fonts, images).
  useEffect(() => {
    if (!open || !bill || capture || !printSlotRef.current) return
    let alive = true
    setCapturing(true)
    const t = setTimeout(async () => {
      try {
        const node = printSlotRef.current?.querySelector<HTMLElement>('.pdf-page')
        if (!node) {
          if (alive) setError('ไม่พบเนื้อหาบิลในหน้า')
          return
        }
        const result = await captureBill(node)
        if (alive) setCapture(result)
      } catch (err: any) {
        if (alive) setError(err?.message ?? 'สร้างภาพบิลไม่สำเร็จ')
      } finally {
        if (alive) setCapturing(false)
      }
    }, 250)
    return () => {
      alive = false
      clearTimeout(t)
    }
  }, [open, bill, capture])

  async function handleSend() {
    if (!bill) return
    if (!settings?.hasAccessToken) {
      void message.error('ยังไม่ได้ตั้งค่า LINE Channel ของหอพักนี้')
      return
    }
    setSending(true)
    try {
      const payload = {
        customMessage,
        imageDataUrl: capture?.pngDataUrl,
        pdfDataUrl: capture?.pdfDataUrl,
      }
      if (bill.kind === 'monthly') {
        await lineSendApi.sendMonthlyBill(bill.data.id, payload)
      } else if (bill.kind === 'moveIn') {
        await lineSendApi.sendMoveInBill(bill.data.id, payload)
      } else {
        await lineSendApi.sendMoveOutBill(bill.data.id, payload)
      }
      void message.success('ส่งบิลทาง LINE สำเร็จ')
      // Sending deducts credits from the owner wallet — refresh both the
      // apartment (drives the header pill) and the profile so the balance
      // updates immediately without a page reload.
      reloadApartment()
      reloadUser()
      onSent?.()
      onClose()
    } catch (err: any) {
      void message.error(err?.message ?? 'ส่ง LINE ไม่สำเร็จ')
    } finally {
      setSending(false)
    }
  }

  const generatedBill = useMemo<GeneratedBill | null>(() => {
    if (!bill || bill.kind !== 'monthly') return null
    const b = bill.data
    return {
      title: b.templateSnapshot.title,
      businessName: b.templateSnapshot.businessName,
      address: b.templateSnapshot.address,
      contactLine: b.templateSnapshot.contactLine,
      logoDataUrl: b.templateSnapshot.logoDataUrl,
      logoSize: b.templateSnapshot.logoSize,
      bankAccountName: b.templateSnapshot.bankAccountName,
      bankAccountNumber: b.templateSnapshot.bankAccountNumber,
      bankName: b.templateSnapshot.bankName,
      dueNotice: b.templateSnapshot.dueNotice,
      lateFeeNotice: b.templateSnapshot.lateFeeNotice,
      qrDataUrl: b.templateSnapshot.qrDataUrl,
      qrCaption: b.templateSnapshot.qrCaption,
      roomNumber: b.roomNumber,
      tenantName: b.tenantName,
      month: b.month,
      year: b.year,
      billDate: b.billDate,
      billNumber: b.billNumber,
      lines: b.lines,
      grandTotal: b.grandTotal,
      dueDate: b.dueDate,
      // Overdue resend: the captured bill image must show the live late
      // fee + net total, matching the flex breakdown the backend adds.
      penaltyAmount: b.penaltyAmount,
      daysOverdue: b.daysOverdue,
      penaltyPerDay: b.penaltyPerDay,
    }
  }, [bill])

  function insertPlaceholder(name: string) {
    setCustomMessage((prev) => `${prev}{${name}}`)
  }

  return (
    <>
      <Modal
        open={open}
        onCancel={onClose}
        title={<span><span className="mr-1 text-[#06c755]">●</span>ส่งบิลทาง LINE</span>}
        width={720}
        footer={[
          <Button key="cancel" onClick={onClose} disabled={sending}>
            ยกเลิก
          </Button>,
          <Button
            key="send"
            type="primary"
            icon={<SendOutlined />}
            loading={sending}
            disabled={loading || !settings?.hasAccessToken || capturing}
            onClick={handleSend}
            style={{ backgroundColor: '#06c755', borderColor: '#06c755' }}
          >
            ส่งให้ผู้เช่า
          </Button>,
        ]}
      >
        {loading || !bill ? (
          <Skeleton active paragraph={{ rows: 6 }} />
        ) : !settings?.hasAccessToken ? (
          <Alert
            type="warning"
            showIcon
            message="ยังไม่ได้ตั้งค่า LINE Channel"
            description="กรุณาตั้งค่าหน้า ตั้งค่า LINE ก่อนส่งบิลทาง LINE"
          />
        ) : error ? (
          <Alert type="error" showIcon message="เกิดข้อผิดพลาด" description={error} />
        ) : (
          <div className="space-y-4">
            <Alert
              type="info"
              showIcon
              message="ผู้เช่าของห้องนี้จะได้รับ"
              description={
                <ul className="ml-4 list-disc text-xs">
                  <li>ข้อความด้านล่าง (แก้ไขได้ก่อนส่ง)</li>
                  <li>ภาพบิล + ยอดชำระ (รวมค่าปรับหากเกินกำหนด)</li>
                  <li>QR สำหรับสแกนจ่าย (ถ้าตั้งค่าไว้ในแม่แบบบิล)</li>
                  <li>ปุ่มดาวน์โหลด PDF + ปุ่มดูบิลในเว็บ</li>
                </ul>
              }
            />

            <div>
              <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
                <Text strong className="text-sm">ข้อความ</Text>
                <Text type="secondary" className="text-xs">
                  คลิกตัวแปรเพื่อแทรก:{' '}
                  {SUPPORTED_PLACEHOLDERS.map((name) => (
                    <Tag
                      key={name}
                      color="blue"
                      className="!ml-1 !cursor-pointer"
                      onClick={() => insertPlaceholder(name)}
                    >
                      {`{${name}}`}
                    </Tag>
                  ))}
                </Text>
              </div>
              <textarea
                rows={6}
                value={customMessage}
                onChange={(e) => setCustomMessage(e.target.value)}
                className="w-full rounded border border-slate-300 p-2 text-sm focus:border-emerald-500 focus:outline-none"
              />
              <div className="mt-1 rounded bg-slate-50 p-2 text-xs text-slate-600">
                <Text type="secondary" className="text-xs">📱 ตัวอย่างที่ผู้เช่าจะเห็น (หลังแทนที่ตัวแปร):</Text>
                <div className="mt-1 whitespace-pre-line text-slate-800">
                  {renderTemplate(customMessage, vars) || <span className="italic text-slate-400">(ว่าง)</span>}
                </div>
              </div>
            </div>

            <div>
              <Text strong className="text-sm">ภาพบิลที่จะส่ง</Text>
              <div className="mt-1 flex justify-center rounded border border-slate-200 bg-slate-50 p-3">
                {capturing && (
                  <div className="flex items-center gap-2 py-8 text-sm text-slate-500">
                    <Spin /> กำลังสร้างภาพบิล...
                  </div>
                )}
                {!capturing && capture && (
                  <img
                    src={capture.pngDataUrl}
                    alt="bill preview"
                    className="max-h-[420px] rounded border border-slate-200 shadow-sm"
                  />
                )}
                {!capturing && !capture && (
                  <span className="py-8 text-sm text-slate-400">
                    ไม่สามารถสร้างภาพบิลได้
                  </span>
                )}
              </div>
            </div>
          </div>
        )}
      </Modal>

      {/* Offscreen render — html2canvas needs the node attached to the DOM
          to capture. Position it far offscreen so it never reaches the user. */}
      {open && bill && createPortal(
        <div
          ref={printSlotRef}
          style={{
            position: 'fixed',
            left: '-99999px',
            top: 0,
            width: '720px',
            background: 'white',
            zIndex: -1,
          }}
        >
          {bill.kind === 'monthly' && generatedBill && (
            <BillPrintView bills={[generatedBill]} />
          )}
          {bill.kind === 'moveIn' && (
            <MoveInBillPrintView bills={[bill.data]} />
          )}
          {bill.kind === 'moveOut' && (
            <MoveOutBillPrintView bills={[bill.data]} />
          )}
        </div>,
        document.body,
      )}
    </>
  )
}

function buildVars(bill: Props['bill']) {
  if (!bill) return {}
  if (bill.kind === 'monthly') {
    const b = bill.data
    return {
      ชื่อผู้เช่า: b.tenantName || '',
      หมายเลขห้อง: b.roomNumber,
      เลขที่บิล: b.billNumber,
      งวด: b.month >= 1 && b.month <= 12 ? `เดือน${THAI_MONTHS[b.month]} ${b.year + 543}` : '',
      ยอดรวม: thb.format(b.grandTotal),
      กำหนดชำระ: b.templateSnapshot.dueNotice,
      ชื่อหอพัก: b.templateSnapshot.businessName,
      ค่าปรับ: thb.format(b.penaltyAmount ?? 0),
      ยอดรวมสุทธิ: thb.format(b.grandTotal + (b.penaltyAmount ?? 0)),
    }
  }
  if (bill.kind === 'moveOut') {
    const b = bill.data
    // The settlement's headline is directional: money back vs money owed.
    const totalLabel =
      b.dueAmount > 0
        ? `ยอดเรียกเก็บเพิ่ม ${thb.format(b.dueAmount)} บาท`
        : `คืนเงินให้ผู้เช่า ${thb.format(b.refundAmount)} บาท`
    return {
      ชื่อผู้เช่า: b.tenantName || '',
      หมายเลขห้อง: b.roomNumber,
      เลขที่บิล: b.billNumber,
      งวด: b.moveOutDate ? `วันที่ย้ายออก ${formatThaiDate(b.moveOutDate)}` : '',
      ยอดรวม: totalLabel,
      กำหนดชำระ: '',
      ชื่อหอพัก: b.templateSnapshot.businessName,
      ค่าปรับ: thb.format(0),
      ยอดรวมสุทธิ: totalLabel,
    }
  }
  const b = bill.data
  return {
    ชื่อผู้เช่า: b.tenantName || '',
    หมายเลขห้อง: b.roomNumber,
    เลขที่บิล: b.billNumber,
    งวด: b.moveInDate ? `วันที่ย้ายเข้า ${formatThaiDate(b.moveInDate)}` : '',
    ยอดรวม: thb.format(b.grandTotal),
    กำหนดชำระ: b.templateSnapshot.notice,
    ชื่อหอพัก: b.templateSnapshot.businessName,
    // Move-in bills carry no late fee — zero-fill so a template using the
    // penalty placeholders never leaks a literal "{ค่าปรับ}".
    ค่าปรับ: thb.format(0),
    ยอดรวมสุทธิ: thb.format(b.grandTotal),
  }
}
