import {
  App as AntApp,
  Alert,
  Button,
  Checkbox,
  DatePicker,
  Input,
  InputNumber,
  Modal,
  Skeleton,
  Tooltip,
  Typography,
} from 'antd'
import dayjs, { type Dayjs } from 'dayjs'
import { useEffect, useMemo, useRef, useState } from 'react'
import { computeLineTotal, type BillItem } from '../lib/billTemplate'
import {
  moveInTemplateApi,
  moveInBillsApi,
  type DeductionLine,
  type MoveInBill,
  type MoveInTemplate,
} from '../lib/moveInTemplate'
import { type Reservation } from '../lib/reservationTemplate'
import { type Room } from '../lib/rooms'
import { MoveInBillPrintView } from './MoveInBillPrintView'

const { Text } = Typography

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

type LineDraft = {
  itemId: string
  label: string
  hasMeter: boolean
  qty: number
  unitPrice: number
  before: number
  after: number
  minCharge?: number
}

type Props = {
  open: boolean
  apartmentId: string
  room: Room | null
  reservation: Reservation | null
  onClose: () => void
  onIssued: (bill: MoveInBill) => void
}

export function MoveInBillModal({ open, apartmentId, room, reservation, onClose, onIssued }: Props) {
  const { message, modal } = AntApp.useApp()
  const [tpl, setTpl] = useState<MoveInTemplate | null>(null)
  const [loading, setLoading] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  const [tenantName, setTenantName] = useState('')
  const [tenantPhone, setTenantPhone] = useState('')
  const [emergencyName, setEmergencyName] = useState('')
  const [emergencyPhone, setEmergencyPhone] = useState('')
  const [billDate, setBillDate] = useState<Dayjs>(dayjs())
  const [moveInDate, setMoveInDate] = useState<Dayjs>(dayjs())
  const [lines, setLines] = useState<LineDraft[]>([])
  const [deductions, setDeductions] = useState<DeductionLine[]>([])
  const [creditReservation, setCreditReservation] = useState(true)
  const [issued, setIssued] = useState<MoveInBill | null>(null)

  useEffect(() => {
    if (!open || !apartmentId) return
    let alive = true
    setLoading(true)
    moveInTemplateApi
      .fetch(apartmentId)
      .then((t) => {
        if (!alive) return
        if (!t) {
          modal.error({
            title: 'ยังไม่มีรูปแบบบิลแรกเข้า',
            content: 'กรุณาตั้งค่ารูปแบบบิลแรกเข้าก่อน',
            okText: 'ตกลง',
          })
          onClose()
          return
        }
        setTpl(t)
        setLines(t.items.map(buildLineDraft(room)))
        setDeductions(
          t.deductionItems
            .map((it) => ({
              itemId: it.id,
              label: it.label,
              amount: computeLineTotal(it, it.defaultQty),
            }))
            .filter((d) => d.amount > 0),
        )
      })
      .catch(() => {
        if (alive) void message.error('โหลดรูปแบบบิลแรกเข้าไม่สำเร็จ')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [open, apartmentId, message, modal, onClose, room])

  // Reset on close + prefill from room/reservation on open. Keyed on the
  // IDENTITIES involved, not on the objects: `reservation` gets a fresh object
  // every refreshReservations, and re-prefilling on that churn would silently
  // overwrite what the owner has already typed. Keying on the ids means a
  // reservation that finishes loading AFTER the modal opened still prefills
  // (its key goes 'none' → the real id), while a mere refresh does nothing.
  const prefillKeyRef = useRef<string | null>(null)
  useEffect(() => {
    const prefillKey = `${room?.id ?? 'none'}:${reservation?.id ?? 'none'}`
    if (!open) {
      prefillKeyRef.current = null
      setTenantName('')
      setTenantPhone('')
      setEmergencyName('')
      setEmergencyPhone('')
      setBillDate(dayjs())
      setMoveInDate(dayjs())
      setIssued(null)
      setCreditReservation(true)
      // Also drop the previous room's template state — otherwise a failed
      // template fetch on the next open would show this room's bill lines
      // (and stamp its deposit/keycards) under the next room's name.
      setTpl(null)
      setLines([])
      setDeductions([])
      return
    }
    if (prefillKeyRef.current === prefillKey) return
    prefillKeyRef.current = prefillKey
    if (room) {
      setTenantName(reservation?.prospectName ?? room.tenantName ?? '')
      setTenantPhone(reservation?.prospectPhone ?? room.tenantPhone ?? '')
      setEmergencyName(room.emergencyName ?? '')
      setEmergencyPhone(room.emergencyPhone ?? '')
    }
    if (reservation?.moveInTargetDate) {
      const d = dayjs(reservation.moveInTargetDate)
      if (d.isValid()) setMoveInDate(d)
    }
  }, [open, room, reservation])

  function updateLine(idx: number, patch: Partial<LineDraft>) {
    setLines((prev) =>
      prev.map((ln, i) => {
        if (i !== idx) return ln
        const merged = { ...ln, ...patch }
        if (merged.hasMeter) {
          merged.qty = Math.max(0, (merged.after ?? 0) - (merged.before ?? 0))
        }
        return merged
      }),
    )
  }

  const subtotal = useMemo(
    () =>
      lines.reduce(
        (s, ln) => s + computeLineTotal({ unitPrice: ln.unitPrice, minCharge: ln.minCharge }, ln.qty),
        0,
      ),
    [lines],
  )

  const reservationDeductionAmount = creditReservation && reservation ? reservation.total : 0
  const templateDeductionTotal = deductions.reduce((s, d) => s + d.amount, 0)
  const grandTotal = Math.max(0, subtotal - templateDeductionTotal - reservationDeductionAmount)

  async function handleSubmit() {
    if (!room || !apartmentId) return
    if (!tenantName.trim()) {
      void message.error('กรุณาระบุชื่อผู้เช่า')
      return
    }
    setSubmitting(true)
    try {
      const meterReadings = lines
        .filter((ln) => ln.hasMeter)
        .map((ln) => ({ itemId: ln.itemId, before: ln.before, after: ln.after }))
      const itemOverrides = lines.map((ln) => ({
        itemId: ln.itemId,
        qty: ln.qty,
        unitPrice: ln.unitPrice,
      }))
      // Send EVERY row — including ones the owner set to 0. The backend
      // treats rows keyed to a template item as overrides (0 = removed), so
      // filtering zeros out here would resurrect the template default.
      // The linked reservation total is still folded in server-side when
      // reservationId is set — never include it as an extra deduction.
      const extraDeductions = deductions

      const bill = await moveInBillsApi.create(apartmentId, {
        roomId: room.id,
        tenantName: tenantName.trim(),
        tenantPhone: tenantPhone.trim() || undefined,
        // Always sent (even '') — the backend stamps these unconditionally so
        // blanking the prefilled old contact truly clears it on turnover.
        emergencyName: emergencyName.trim(),
        emergencyPhone: emergencyPhone.trim(),
        billDate: billDate.format('YYYY-MM-DD'),
        moveInDate: moveInDate.format('YYYY-MM-DD'),
        meterReadings,
        itemOverrides,
        reservationId: creditReservation && reservation ? reservation.id : undefined,
        extraDeductions,
      })
      setIssued(bill)
      onIssued(bill)
      void message.success('สร้างบิลแรกเข้าเรียบร้อย')
    } catch (err: any) {
      void message.error(err?.message ?? 'สร้างบิลแรกเข้าไม่สำเร็จ')
    } finally {
      setSubmitting(false)
    }
  }

  if (issued) {
    return (
      <Modal
        open={open}
        footer={null}
        onCancel={onClose}
        width="100%"
        className="!m-0 !max-w-full !p-0"
        styles={{ body: { padding: 0, minHeight: '100vh', backgroundColor: '#f1f5f9' } }}
        destroyOnHidden
        closeIcon={null}
      >
        <MoveInBillPrintView bills={[issued]} onBack={onClose} />
      </Modal>
    )
  }

  return (
    <Modal
      open={open}
      onCancel={onClose}
      title={<span className="text-[#1e5a8a]">🏠 บิลแรกเข้า · ห้อง {room?.number ?? ''}</span>}
      footer={[
        <Button key="cancel" onClick={onClose} disabled={submitting}>
          ยกเลิก
        </Button>,
        <Button
          key="submit"
          type="primary"
          loading={submitting}
          disabled={loading || !tpl}
          onClick={handleSubmit}
        >
          ออกบิล · {thb.format(grandTotal)} ฿
        </Button>,
      ]}
      destroyOnHidden
      width={760}
    >
      {loading || !tpl ? (
        <Skeleton active paragraph={{ rows: 8 }} />
      ) : (
        <div className="space-y-4">
          {reservation && (
            <Alert
              type="info"
              showIcon
              message={`ห้องนี้มีใบจองค้างอยู่ — ${reservation.reservationNumber}`}
              description={
                <div className="text-xs">
                  <div>ผู้จอง: <strong>{reservation.prospectName}</strong> ({reservation.prospectPhone || '—'})</div>
                  <div>ค่าจอง: <strong>{thb.format(reservation.total)} ฿</strong></div>
                  <Checkbox
                    className="mt-1"
                    checked={creditReservation}
                    onChange={(e) => setCreditReservation(e.target.checked)}
                  >
                    หักค่าจองออกจากบิลแรกเข้า (จะปิดใบจองอัตโนมัติเมื่อสร้างบิล)
                  </Checkbox>
                </div>
              }
            />
          )}

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <Text type="secondary" className="text-xs">ชื่อผู้เช่า *</Text>
              <Input
                placeholder="ชื่อ-นามสกุล"
                value={tenantName}
                onChange={(e) => setTenantName(e.target.value)}
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">เบอร์ติดต่อ</Text>
              <Input
                placeholder="081-234-5678"
                value={tenantPhone}
                onChange={(e) => setTenantPhone(e.target.value)}
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">ชื่อผู้ติดต่อฉุกเฉิน</Text>
              <Input
                placeholder="เช่น ญาติหรือผู้ปกครอง"
                value={emergencyName}
                onChange={(e) => setEmergencyName(e.target.value)}
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">เบอร์ติดต่อฉุกเฉิน</Text>
              <Input
                placeholder="081-234-5678"
                value={emergencyPhone}
                onChange={(e) => setEmergencyPhone(e.target.value)}
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">วันที่ออกบิล</Text>
              <DatePicker
                value={billDate}
                onChange={(d) => d && setBillDate(d)}
                className="!w-full"
                format={(v) => `${v.format('DD/MM')}/${v.year() + 543}`}
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">วันที่ย้ายเข้า</Text>
              <DatePicker
                value={moveInDate}
                onChange={(d) => d && setMoveInDate(d)}
                className="!w-full"
                format={(v) => `${v.format('DD/MM')}/${v.year() + 543}`}
              />
            </div>
          </div>

          <div className="rounded-lg border border-slate-200">
            <div className="border-b border-slate-200 bg-slate-50 px-3 py-2">
              <Text strong className="text-sm">รายการ</Text>
            </div>
            <div className="space-y-3 p-3">
              {lines.map((ln, idx) => {
                const lineTotal = computeLineTotal({ unitPrice: ln.unitPrice, minCharge: ln.minCharge }, ln.qty)
                return (
                  <div key={ln.itemId} className="rounded border border-slate-100 bg-white p-2">
                    <div className="mb-1 flex flex-wrap items-center gap-2">
                      <Input
                        value={ln.label}
                        onChange={(e) => updateLine(idx, { label: e.target.value })}
                        className="!flex-1 !min-w-[160px]"
                      />
                      <Text strong className="!min-w-[90px] text-right text-[#1e5a8a]">
                        {thb.format(lineTotal)}
                      </Text>
                    </div>
                    <div className="flex flex-wrap items-center gap-2 text-xs">
                      {ln.hasMeter && (
                        <>
                          <Tooltip title="มิเตอร์ก่อน">
                            <InputNumber
                              min={0}
                              value={ln.before}
                              onChange={(v) => updateLine(idx, { before: v ?? 0 })}
                              size="small"
                              className="!w-[100px]"
                              placeholder="ก่อน"
                            />
                          </Tooltip>
                          <Tooltip title="มิเตอร์หลัง">
                            <InputNumber
                              min={0}
                              value={ln.after}
                              onChange={(v) => updateLine(idx, { after: v ?? 0 })}
                              size="small"
                              className="!w-[100px]"
                              placeholder="หลัง"
                            />
                          </Tooltip>
                        </>
                      )}
                      <Tooltip title="จำนวน">
                        <InputNumber
                          min={0}
                          value={ln.qty}
                          onChange={(v) => updateLine(idx, { qty: v ?? 0 })}
                          size="small"
                          className="!w-[80px]"
                          placeholder="จำนวน"
                          disabled={ln.hasMeter}
                        />
                      </Tooltip>
                      <Tooltip title="ราคาต่อหน่วย">
                        <InputNumber
                          min={0}
                          step={50}
                          value={ln.unitPrice}
                          onChange={(v) => updateLine(idx, { unitPrice: v ?? 0 })}
                          size="small"
                          className="!w-[120px]"
                          addonAfter="฿"
                        />
                      </Tooltip>
                    </div>
                  </div>
                )
              })}
            </div>
          </div>

          <div className="rounded-lg border border-amber-200 bg-amber-50/40 p-3 text-sm">
            <div className="mb-1 flex items-center justify-between">
              <Text strong className="text-amber-700">หัก</Text>
              <Text strong className="text-amber-700">
                −{thb.format(templateDeductionTotal + reservationDeductionAmount)} ฿
              </Text>
            </div>
            <div className="space-y-1 text-xs">
              {deductions.map((d, idx) => (
                <div key={d.itemId} className="flex items-center justify-between gap-2">
                  <span>{d.label}</span>
                  <InputNumber
                    min={0}
                    value={d.amount}
                    onChange={(v) =>
                      setDeductions((prev) =>
                        prev.map((x, i) => (i === idx ? { ...x, amount: v ?? 0 } : x)),
                      )
                    }
                    size="small"
                    className="!w-[120px]"
                    addonAfter="฿"
                  />
                </div>
              ))}
              {reservation && creditReservation && reservationDeductionAmount > 0 && (
                <div className="flex items-center justify-between gap-2 text-amber-800">
                  <span>ค่าจองห้อง (ใบจอง {reservation.reservationNumber})</span>
                  <strong>−{thb.format(reservationDeductionAmount)} ฿</strong>
                </div>
              )}
              {deductions.length === 0 && !reservation && (
                <div className="text-slate-400 italic">ไม่มีรายการหัก</div>
              )}
            </div>
          </div>

          <div className="rounded-lg bg-[#1e5a8a]/5 px-3 py-2 text-right">
            <Text type="secondary" className="mr-3 text-xs">รวมก่อนหัก {thb.format(subtotal)}</Text>
            <Text strong className="!text-base text-[#1e5a8a]">
              ยอดสุทธิ {thb.format(grandTotal)} ฿
            </Text>
          </div>

          <ul className="ml-5 list-disc text-xs text-slate-600">
            <li>ออก PDF บิลแรกเข้าให้ดาวน์โหลด</li>
            <li>บันทึกค่ามิเตอร์เริ่มต้น (ใช้ในบิลรายเดือนถัดไป)</li>
            <li>เพิ่มรายการ "ค่าแรกเข้า" ในรายรับ (สถานะ "ค้างชำระ")</li>
            <li>เปลี่ยนสถานะห้องเป็น "มีผู้เช่า" + ตั้งวันที่ย้ายเข้า</li>
            {reservation && creditReservation && <li>ปิดใบจอง {reservation.reservationNumber} (สถานะ "ใช้แล้ว")</li>}
          </ul>
        </div>
      )}
    </Modal>
  )
}

function buildLineDraft(room: Room | null) {
  return (item: BillItem): LineDraft => ({
    itemId: item.id,
    label: item.label,
    hasMeter: item.hasMeter,
    qty: item.defaultQty,
    unitPrice:
      item.id === 'rent' && room?.roomPrice != null
        ? room.roomPrice
        : item.unitPrice,
    before: 0,
    after: 0,
    minCharge: item.minCharge ?? undefined,
  })
}
