import {
  App as AntApp,
  Alert,
  Button,
  DatePicker,
  Input,
  InputNumber,
  Modal,
  Typography,
} from 'antd'
import { DeleteOutlined, PlusOutlined } from '@ant-design/icons'
import dayjs, { type Dayjs } from 'dayjs'
import { useEffect, useMemo, useState } from 'react'
import { type DeductionLine } from '../lib/moveInTemplate'
import { moveOutBillsApi, type MoveOutBill } from '../lib/moveOutBills'
import { type Room } from '../lib/rooms'
import { MoveOutBillPrintView } from './MoveOutBillPrintView'

const { Text } = Typography

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

// Common deductions — one tap adds a row with the label prefilled, so the
// owner only types an amount.
const DEDUCTION_PRESETS = [
  'ค่าทำความสะอาด',
  'ค่าซ่อมแซมความเสียหาย',
  'ค่าน้ำ-ค่าไฟค้างชำระ',
  'คีย์การ์ด/กุญแจหาย',
]

function newDeductionId(): string {
  return 'ded_' + Math.random().toString(36).slice(2, 9)
}

type Props = {
  open: boolean
  apartmentId: string
  room: Room | null
  onClose: () => void
  onIssued: (bill: MoveOutBill) => void
}

export function MoveOutBillModal({ open, apartmentId, room, onClose, onIssued }: Props) {
  const { message } = AntApp.useApp()
  const [submitting, setSubmitting] = useState(false)

  const [moveOutDate, setMoveOutDate] = useState<Dayjs>(dayjs())
  const [deposit, setDeposit] = useState(0)
  const [deductions, setDeductions] = useState<DeductionLine[]>([])
  const [note, setNote] = useState('')
  const [issued, setIssued] = useState<MoveOutBill | null>(null)

  // Prefill from the room on open, reset on close.
  useEffect(() => {
    if (!open) {
      setMoveOutDate(dayjs())
      setDeposit(0)
      setDeductions([])
      setNote('')
      setIssued(null)
      return
    }
    if (room) {
      setDeposit(room.deposit ?? 0)
      const planned = room.moveOutAt ? dayjs(room.moveOutAt) : null
      setMoveOutDate(planned && planned.isValid() ? planned : dayjs())
    }
  }, [open, room])

  function addDeduction(label = '') {
    setDeductions((prev) => [...prev, { itemId: newDeductionId(), label, amount: 0 }])
  }

  function updateDeduction(idx: number, patch: Partial<DeductionLine>) {
    setDeductions((prev) => prev.map((d, i) => (i === idx ? { ...d, ...patch } : d)))
  }

  function removeDeduction(idx: number) {
    setDeductions((prev) => prev.filter((_, i) => i !== idx))
  }

  const deductionTotal = useMemo(
    () => deductions.reduce((s, d) => s + (d.amount > 0 ? d.amount : 0), 0),
    [deductions],
  )
  const refund = Math.max(0, deposit - deductionTotal)
  const due = Math.max(0, deductionTotal - deposit)

  async function handleSubmit() {
    if (!room || !apartmentId) return
    if (deductions.some((d) => d.amount > 0 && !d.label.trim())) {
      void message.error('กรุณากรอกชื่อรายการหักให้ครบ')
      return
    }
    setSubmitting(true)
    try {
      const bill = await moveOutBillsApi.create(apartmentId, {
        roomId: room.id,
        moveOutDate: moveOutDate.format('YYYY-MM-DD'),
        deposit,
        deductions: deductions.filter((d) => d.label.trim() && d.amount > 0),
        note: note.trim() || undefined,
      })
      setIssued(bill)
      onIssued(bill)
      void message.success(`ย้ายออกห้อง ${room.number} เรียบร้อย`)
    } catch (err) {
      void message.error((err as { message?: string })?.message ?? 'สร้างบิลย้ายออกไม่สำเร็จ')
    } finally {
      setSubmitting(false)
    }
  }

  // After creation, flip to the fullscreen settlement receipt (same pattern
  // as the move-in bill modal).
  if (issued) {
    return (
      <Modal
        open={open}
        footer={null}
        onCancel={onClose}
        width="100%"
        className="!m-0 !max-w-full !p-0"
        styles={{ body: { padding: 0, minHeight: '100vh', backgroundColor: '#f1f5f9' } }}
        destroyOnClose
        closeIcon={null}
      >
        <MoveOutBillPrintView bills={[issued]} onBack={onClose} />
      </Modal>
    )
  }

  return (
    <Modal
      open={open}
      onCancel={onClose}
      title={<span className="text-[#1e5a8a]">🚪 ย้ายออก · ห้อง {room?.number ?? ''}</span>}
      footer={[
        <Button key="cancel" onClick={onClose} disabled={submitting}>
          ยกเลิก
        </Button>,
        <Button key="submit" type="primary" danger loading={submitting} onClick={handleSubmit}>
          ยืนยันย้ายออก · {due > 0 ? `เก็บเพิ่ม ${thb.format(due)}` : `คืน ${thb.format(refund)}`} ฿
        </Button>,
      ]}
      destroyOnClose
      width={640}
    >
      <div className="space-y-4">
        <div className="rounded-lg bg-slate-50 p-3 text-xs sm:text-sm">
          <div>
            ผู้เช่า: <strong>{room?.tenantName || '—'}</strong>
            {room?.tenantPhone ? <span className="text-slate-500"> · {room.tenantPhone}</span> : null}
          </div>
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <Text type="secondary" className="text-xs">วันที่ย้ายออก</Text>
            <DatePicker
              value={moveOutDate}
              onChange={(d) => d && setMoveOutDate(d)}
              className="!w-full"
              format={(v) => `${v.format('DD/MM')}/${v.year() + 543}`}
            />
          </div>
          <div>
            <Text type="secondary" className="text-xs">เงินประกันที่รับไว้ (บาท)</Text>
            <InputNumber
              min={0}
              step={500}
              value={deposit}
              onChange={(v) => setDeposit(v ?? 0)}
              className="!w-full"
              addonAfter="฿"
            />
          </div>
        </div>

        <div className="rounded-lg border border-amber-200 bg-amber-50/40 p-3 text-sm">
          <div className="mb-2 flex items-center justify-between">
            <Text strong className="text-amber-700">รายการหักจากเงินประกัน</Text>
            <Text strong className="text-amber-700">−{thb.format(deductionTotal)} ฿</Text>
          </div>

          <div className="space-y-2">
            {deductions.map((d, idx) => (
              <div key={d.itemId} className="flex items-center gap-2">
                <Input
                  placeholder="ชื่อรายการ เช่น ค่าทำความสะอาด"
                  value={d.label}
                  onChange={(e) => updateDeduction(idx, { label: e.target.value })}
                  className="!flex-1"
                  size="small"
                />
                <InputNumber
                  min={0}
                  step={100}
                  value={d.amount}
                  onChange={(v) => updateDeduction(idx, { amount: v ?? 0 })}
                  size="small"
                  className="!w-[130px]"
                  addonAfter="฿"
                />
                <Button
                  type="text"
                  danger
                  size="small"
                  icon={<DeleteOutlined />}
                  onClick={() => removeDeduction(idx)}
                  aria-label="ลบรายการหัก"
                />
              </div>
            ))}
            {deductions.length === 0 && (
              <div className="text-xs italic text-slate-400">
                ไม่มีรายการหัก — คืนเงินประกันเต็มจำนวน
              </div>
            )}
          </div>

          <div className="mt-2 flex flex-wrap items-center gap-1.5">
            <Button size="small" type="dashed" icon={<PlusOutlined />} onClick={() => addDeduction()}>
              เพิ่มรายการหัก
            </Button>
            {DEDUCTION_PRESETS.filter(
              (p) => !deductions.some((d) => d.label === p),
            ).map((p) => (
              <Button key={p} size="small" type="dashed" className="!text-xs" onClick={() => addDeduction(p)}>
                + {p}
              </Button>
            ))}
          </div>
        </div>

        <div
          className={`rounded-lg px-3 py-2 text-right ${
            due > 0 ? 'bg-red-50' : 'bg-emerald-50'
          }`}
        >
          <Text type="secondary" className="mr-3 text-xs">
            เงินประกัน {thb.format(deposit)} − หัก {thb.format(deductionTotal)}
          </Text>
          {due > 0 ? (
            <Text strong className="!text-base text-red-700">
              เรียกเก็บเพิ่มจากผู้เช่า {thb.format(due)} ฿
            </Text>
          ) : (
            <Text strong className="!text-base text-emerald-700">
              คืนเงินให้ผู้เช่า {thb.format(refund)} ฿
            </Text>
          )}
        </div>

        <div>
          <Text type="secondary" className="text-xs">หมายเหตุ (แสดงในบิล)</Text>
          <Input.TextArea
            rows={2}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="เช่น คืนกุญแจครบ สภาพห้องเรียบร้อย"
          />
        </div>

        <Alert
          type="warning"
          showIcon
          message="การยืนยันจะดำเนินการทันที"
          description={
            <ul className="ml-4 list-disc text-xs">
              <li>สร้างบิลย้ายออก / ใบคืนเงินประกัน (PDF)</li>
              <li>
                บันทึกรายการ{due > 0 ? ' "ค่าเสียหายย้ายออก" ในรายรับ' : ' "คืนเงินประกัน" ในรายจ่าย'}
                {' '}(สถานะ "ค้างชำระ")
              </li>
              <li>ล้างข้อมูลผู้เช่าออกจากห้อง (ชื่อ เบอร์ วันเข้า-ออก คีย์การ์ด เงินประกัน)</li>
              <li>ยกเลิกการเชื่อมต่อ LINE ของผู้เช่าเดิม</li>
            </ul>
          }
        />
      </div>
    </Modal>
  )
}
