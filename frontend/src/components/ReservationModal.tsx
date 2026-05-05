import {
  Alert,
  App as AntApp,
  Button,
  DatePicker,
  Input,
  InputNumber,
  Modal,
  Skeleton,
  Space,
  Typography,
} from 'antd'
import dayjs, { type Dayjs } from 'dayjs'
import { useEffect, useState } from 'react'
import {
  reservationTemplateApi,
  reservationsApi,
  type Reservation,
  type ReservationLine,
  type ReservationTemplate,
} from '../lib/reservationTemplate'
import { type Room } from '../lib/rooms'
import { ReservationPrintView } from './ReservationPrintView'

const { Text } = Typography

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

type Props = {
  open: boolean
  apartmentId: string
  room: Room | null
  onClose: () => void
  onIssued: (reservation: Reservation) => void
}

export function ReservationModal({ open, apartmentId, room, onClose, onIssued }: Props) {
  const { message, modal } = AntApp.useApp()
  const [tpl, setTpl] = useState<ReservationTemplate | null>(null)
  const [loading, setLoading] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  const [prospectName, setProspectName] = useState('')
  const [prospectPhone, setProspectPhone] = useState('')
  const [reservationDate, setReservationDate] = useState<Dayjs>(dayjs())
  const [moveInTargetDate, setMoveInTargetDate] = useState<Dayjs>(dayjs().add(7, 'day'))
  const [items, setItems] = useState<ReservationLine[]>([])
  const [issued, setIssued] = useState<Reservation | null>(null)

  useEffect(() => {
    if (!open || !apartmentId) return
    let alive = true
    setLoading(true)
    reservationTemplateApi
      .fetch(apartmentId)
      .then((t) => {
        if (!alive) return
        if (!t) {
          modal.error({
            title: 'ยังไม่มีเทมเพลตใบจอง',
            content: 'กรุณาตั้งค่าเทมเพลตใบจองก่อนสร้างใบจอง',
            okText: 'ตกลง',
          })
          onClose()
          return
        }
        setTpl(t)
        setItems(
          t.items.map((it) => ({
            itemId: it.id,
            label: it.label,
            qty: it.defaultQty,
            unitPrice: it.unitPrice,
            amount: it.unitPrice * it.defaultQty,
          })),
        )
      })
      .catch(() => {
        if (alive) void message.error('โหลดเทมเพลตใบจองไม่สำเร็จ')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [open, apartmentId, message, modal, onClose])

  // Reset form whenever room changes / modal closes.
  // For advance bookings (room is occupied), default move-in to the current
  // tenant's move-out + 1 day so the timeline lines up automatically.
  useEffect(() => {
    if (!open) {
      setProspectName('')
      setProspectPhone('')
      setReservationDate(dayjs())
      setMoveInTargetDate(dayjs().add(7, 'day'))
      setIssued(null)
      return
    }
    if (room?.tenantName?.trim()) {
      const out = room.moveOutAt ? dayjs(room.moveOutAt) : null
      setMoveInTargetDate(out && out.isValid() ? out.add(1, 'day') : dayjs().add(30, 'day'))
    } else {
      setMoveInTargetDate(dayjs().add(7, 'day'))
    }
  }, [open, room])

  function updateItem(idx: number, patch: Partial<ReservationLine>) {
    setItems((prev) =>
      prev.map((it, i) => {
        if (i !== idx) return it
        const merged = { ...it, ...patch }
        merged.amount = (merged.qty ?? 0) * (merged.unitPrice ?? 0)
        return merged
      }),
    )
  }

  const total = items.reduce((s, it) => s + it.amount, 0)

  async function handleSubmit() {
    if (!room || !apartmentId) return
    if (!prospectName.trim()) {
      void message.error('กรุณาระบุชื่อผู้จอง')
      return
    }
    setSubmitting(true)
    try {
      const reservation = await reservationsApi.create(apartmentId, {
        roomId: room.id,
        prospectName: prospectName.trim(),
        prospectPhone: prospectPhone.trim() || undefined,
        reservationDate: reservationDate.format('YYYY-MM-DD'),
        moveInTargetDate: moveInTargetDate.format('YYYY-MM-DD'),
        items,
      })
      setIssued(reservation)
      onIssued(reservation)
      void message.success('สร้างใบจองเรียบร้อย')
    } catch (err: any) {
      void message.error(err?.message ?? 'สร้างใบจองไม่สำเร็จ')
    } finally {
      setSubmitting(false)
    }
  }

  // After issue, swap modal contents to the print view.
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
        <ReservationPrintView reservations={[issued]} onBack={onClose} />
      </Modal>
    )
  }

  return (
    <Modal
      open={open}
      onCancel={onClose}
      title={
        <span className="text-[#1e5a8a]">
          {room?.tenantName?.trim()
            ? `📅 จองล่วงหน้า · ห้อง ${room.number}`
            : `📝 จองห้อง ${room?.number ?? ''}`}
        </span>
      }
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
          ออกใบจอง · {thb.format(total)} ฿
        </Button>,
      ]}
      destroyOnClose
      width={640}
    >
      {loading || !tpl ? (
        <Skeleton active paragraph={{ rows: 6 }} />
      ) : (
        <div className="space-y-4">
          {room?.tenantName?.trim() ? (
            <Alert
              type={room.moveOutAt ? 'info' : 'warning'}
              showIcon
              message={
                <span>
                  <Text strong>ห้อง {room.number}</Text> มีผู้เช่าปัจจุบัน:{' '}
                  <Text strong>{room.tenantName}</Text>
                  {room.moveOutAt
                    ? <> · ย้ายออก: <Text strong>{dayjs(room.moveOutAt).format('DD/MM/')}{dayjs(room.moveOutAt).year() + 543}</Text></>
                    : null}
                </span>
              }
              description={
                room.moveOutAt
                  ? 'วันที่ย้ายเข้าด้านล่างถูกตั้งให้สอดคล้องกับวันย้ายออกของผู้เช่าปัจจุบัน — ปรับได้ตามต้องการ'
                  : 'ผู้เช่าปัจจุบันยังไม่กำหนดวันย้ายออก กรุณาตั้งวันที่ย้ายเข้าของผู้จองให้เหมาะสม'
              }
            />
          ) : (
            <div className="rounded-lg bg-sky-50 p-3 text-sm">
              <Text strong>ห้อง {room?.number}</Text>
              <span className="ml-2 text-slate-500">— สถานะ: ว่าง</span>
            </div>
          )}

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <Text type="secondary" className="text-xs">ชื่อผู้จอง *</Text>
              <Input
                placeholder="ชื่อ-นามสกุล"
                value={prospectName}
                onChange={(e) => setProspectName(e.target.value)}
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">เบอร์ติดต่อ</Text>
              <Input
                placeholder="เช่น 081-234-5678"
                value={prospectPhone}
                onChange={(e) => setProspectPhone(e.target.value)}
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">วันที่ออกใบจอง</Text>
              <DatePicker
                value={reservationDate}
                onChange={(d) => d && setReservationDate(d)}
                className="!w-full"
                format={(v) => `${v.format('DD/MM')}/${v.year() + 543}`}
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">วันที่ย้ายเข้า</Text>
              <DatePicker
                value={moveInTargetDate}
                onChange={(d) => d && setMoveInTargetDate(d)}
                className="!w-full"
                format={(v) => `${v.format('DD/MM')}/${v.year() + 543}`}
              />
            </div>
          </div>

          <div className="rounded-lg border border-slate-200">
            <div className="flex items-center justify-between border-b border-slate-200 bg-slate-50 px-3 py-2">
              <Text strong className="text-sm">รายการ</Text>
              <Text type="secondary" className="text-xs">รวม {thb.format(total)} ฿</Text>
            </div>
            <div className="space-y-2 p-3">
              {items.map((it, idx) => (
                <div key={it.itemId} className="flex flex-wrap items-center gap-2">
                  <Input
                    value={it.label}
                    onChange={(e) => updateItem(idx, { label: e.target.value })}
                    className="!flex-1 !min-w-[160px]"
                  />
                  <InputNumber
                    min={0}
                    value={it.qty}
                    onChange={(v) => updateItem(idx, { qty: v ?? 0 })}
                    className="!w-[80px]"
                    placeholder="จำนวน"
                  />
                  <InputNumber
                    min={0}
                    step={50}
                    value={it.unitPrice}
                    onChange={(v) => updateItem(idx, { unitPrice: v ?? 0 })}
                    className="!w-[120px]"
                    placeholder="ราคา"
                    addonAfter="฿"
                  />
                  <Text strong className="!ml-1 !min-w-[80px] text-right text-[#1e5a8a]">
                    {thb.format(it.amount)}
                  </Text>
                </div>
              ))}
              {items.length === 0 && (
                <div className="py-2 text-center text-sm text-slate-400">
                  ยังไม่มีรายการ — แก้ไขเทมเพลตเพื่อเพิ่ม
                </div>
              )}
            </div>
          </div>

          {tpl.notice && (
            <div className="rounded bg-red-50 px-3 py-2 text-xs text-red-700">
              ⚠ {tpl.notice}
            </div>
          )}

          <Space size="small" className="text-xs text-slate-500">
            <span>เมื่อสร้างใบจอง ระบบจะ:</span>
          </Space>
          <ul className="ml-5 list-disc text-xs text-slate-600">
            <li>ออก PDF ใบเสร็จมัดจำให้ดาวน์โหลด</li>
            <li>เพิ่มรายการ "ค่ามัดจำ" ในรายรับ (สถานะ "ค้างชำระ")</li>
            {room?.tenantName?.trim() ? (
              <li>เพิ่มคิวจองล่วงหน้าให้ห้องนี้ — เมื่อผู้เช่าปัจจุบันย้ายออก ระบบจะเชื่อมโยงกับบิลแรกเข้าให้อัตโนมัติ</li>
            ) : (
              <li>ทำเครื่องหมายห้องนี้ว่า "จองแล้ว"</li>
            )}
          </ul>
        </div>
      )}
    </Modal>
  )
}
