import {
  FileTextOutlined,
  PrinterOutlined,
  ThunderboltOutlined,
  ExperimentOutlined,
  CheckCircleOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Col,
  Divider,
  InputNumber,
  Modal,
  Row,
  Select,
  Space,
  Spin,
  Tag,
  Typography,
} from 'antd'
import dayjs from 'dayjs'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { rooms as roomsApi, type Room } from '../lib/rooms'
import {
  billTemplateApi,
  billsApi,
  computeLineTotal,
  type BillTemplate,
  type GeneratedBill,
  type MeterReading,
  type CreateBillRequest,
} from '../lib/billTemplate'

const { Text, Title } = Typography

const THAI_MONTHS = [
  'มกราคม', 'กุมภาพันธ์', 'มีนาคม', 'เมษายน',
  'พฤษภาคม', 'มิถุนายน', 'กรกฎาคม', 'สิงหาคม',
  'กันยายน', 'ตุลาคม', 'พฤศจิกายน', 'ธันวาคม',
]

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

type MeterState = Record<string, { before: number; after: number }>
type QtyState = Record<string, number>

type Props = {
  open: boolean
  apartmentId: string
  tpl: BillTemplate | null
  onClose: () => void
  onGenerated: (bill: GeneratedBill) => void
}

export function GenerateBillModal({
  open,
  apartmentId,
  tpl,
  onClose,
  onGenerated,
}: Props) {
  const { message } = AntApp.useApp()

  const [roomList, setRoomList] = useState<Room[]>([])
  const [selectedRoom, setSelectedRoom] = useState<string | undefined>()
  const [month, setMonth] = useState<number>(dayjs().month() + 1)
  const [year, setYear] = useState<number>(dayjs().year())
  const [meters, setMeters] = useState<MeterState>({})
  const [quantities, setQuantities] = useState<QtyState>({})
  const [generating, setGenerating] = useState(false)
  const [loadingMeters, setLoadingMeters] = useState(false)
  const [autoFilled, setAutoFilled] = useState(false)

  // Load rooms
  useEffect(() => {
    if (!open || !apartmentId) return
    let alive = true
    roomsApi
      .list(apartmentId)
      .then((list) => {
        if (alive) setRoomList(list)
      })
      .catch(() => {
        if (alive) void message.error('โหลดรายชื่อห้องไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [open, apartmentId, message])

  // Reset state when opening
  useEffect(() => {
    if (open) {
      setSelectedRoom(undefined)
      setMonth(dayjs().month() + 1)
      setYear(dayjs().year())
      setMeters({})
      setQuantities({})
      setAutoFilled(false)
    }
  }, [open])

  // Initialize default quantities from template
  useEffect(() => {
    if (!tpl || !open) return
    const defaultQty: QtyState = {}
    tpl.items.forEach((item) => {
      defaultQty[item.id] = item.defaultQty
    })
    setQuantities(defaultQty)
  }, [tpl, open])

  // ─── Auto-fill meter readings from previous month ─────────────────────
  useEffect(() => {
    if (!open || !apartmentId || !selectedRoom || !tpl) return
    // Only fetch if there are metered items
    const hasMeteredItems = tpl.items.some((item) => item.hasMeter)
    if (!hasMeteredItems) return

    let alive = true
    setLoadingMeters(true)
    setAutoFilled(false)

    billsApi
      .getMeterReadings(apartmentId, selectedRoom, year, month)
      .then((readings) => {
        if (!alive) return
        if (readings.length > 0) {
          const newMeters: MeterState = {}
          readings.forEach((rd) => {
            newMeters[rd.itemId] = { before: rd.before, after: rd.after ?? 0 }
          })
          setMeters((prev) => ({ ...prev, ...newMeters }))
          setAutoFilled(true)
        } else {
          // No previous readings — reset to 0
          const emptyMeters: MeterState = {}
          tpl.items.forEach((item) => {
            if (item.hasMeter) {
              emptyMeters[item.id] = { before: 0, after: 0 }
            }
          })
          setMeters(emptyMeters)
          setAutoFilled(false)
        }
      })
      .catch(() => {
        // Silently fail — user can still enter manually
        if (alive) setAutoFilled(false)
      })
      .finally(() => {
        if (alive) setLoadingMeters(false)
      })

    return () => {
      alive = false
    }
  }, [open, apartmentId, selectedRoom, year, month, tpl])

  const selectedRoomObj = useMemo(
    () => roomList.find((r) => r.id === selectedRoom),
    [roomList, selectedRoom],
  )

  const updateMeter = useCallback(
    (itemId: string, field: 'before' | 'after', value: number) => {
      setMeters((prev) => ({
        ...prev,
        [itemId]: { ...(prev[itemId] ?? { before: 0, after: 0 }), [field]: value },
      }))
    },
    [],
  )

  const updateQty = useCallback(
    (itemId: string, value: number) => {
      setQuantities((prev) => ({ ...prev, [itemId]: value }))
    },
    [],
  )

  // Live total calculation
  const liveTotal = useMemo(() => {
    if (!tpl) return 0
    return tpl.items.reduce((sum, item) => {
      let qty = quantities[item.id] ?? item.defaultQty
      if (item.hasMeter && meters[item.id]) {
        qty = Math.max(0, (meters[item.id]?.after ?? 0) - (meters[item.id]?.before ?? 0))
      }
      return sum + computeLineTotal(item, qty)
    }, 0)
  }, [tpl, meters, quantities])

  const yearOptions = useMemo(() => {
    const current = dayjs().year()
    return Array.from({ length: 6 }, (_, i) => current - 2 + i).map((y) => ({
      value: y,
      label: `${y + 543} (${y})`,
    }))
  }, [])

  const monthOptions = useMemo(
    () => THAI_MONTHS.map((label, i) => ({ value: i + 1, label })),
    [],
  )

  async function handleGenerate() {
    if (!selectedRoomObj || !tpl) {
      void message.warning('กรุณาเลือกห้องก่อน')
      return
    }

    setGenerating(true)
    try {
      const meterReadings: MeterReading[] = tpl.items
        .filter((item) => item.hasMeter && meters[item.id])
        .map((item) => ({
          itemId: item.id,
          before: meters[item.id]?.before ?? 0,
          after: meters[item.id]?.after ?? 0,
        }))

      const itemOverrides = tpl.items
        .filter((item) => !item.hasMeter && quantities[item.id] !== item.defaultQty)
        .map((item) => ({
          itemId: item.id,
          qty: quantities[item.id],
        }))

      // Use the new bills API to create a persisted bill
      const req: CreateBillRequest = {
        roomId: selectedRoomObj.id,
        month,
        year,
        billDate: dayjs().format('YYYY-MM-DD'),
        meterReadings,
        itemOverrides,
      }

      const bill = await billsApi.create(apartmentId, req)

      // Convert persisted bill to GeneratedBill format for print view
      const generatedBill: GeneratedBill = {
        title: bill.templateSnapshot.title,
        businessName: bill.templateSnapshot.businessName,
        address: bill.templateSnapshot.address,
        contactLine: bill.templateSnapshot.contactLine,
        logoDataUrl: bill.templateSnapshot.logoDataUrl,
        bankAccountName: bill.templateSnapshot.bankAccountName,
        bankAccountNumber: bill.templateSnapshot.bankAccountNumber,
        bankName: bill.templateSnapshot.bankName,
        dueNotice: bill.templateSnapshot.dueNotice,
        lateFeeNotice: bill.templateSnapshot.lateFeeNotice,
        qrDataUrl: bill.templateSnapshot.qrDataUrl,
        qrCaption: bill.templateSnapshot.qrCaption,
        roomNumber: bill.roomNumber,
        tenantName: bill.tenantName,
        month: bill.month,
        year: bill.year,
        billDate: bill.billDate,
        billNumber: bill.billNumber,
        lines: bill.lines,
        grandTotal: bill.grandTotal,
      }

      void message.success('สร้างบิลสำเร็จ — บันทึกเข้าระบบแล้ว ✅')
      onGenerated(generatedBill)
      onClose()
    } catch (err: any) {
      void message.error(err.message ?? 'สร้างบิลไม่สำเร็จ')
    } finally {
      setGenerating(false)
    }
  }

  if (!tpl) return null

  return (
    <Modal
      open={open}
      title={
        <Space>
          <FileTextOutlined className="text-[#1e5a8a]" />
          <span>สร้างบิลใหม่</span>
        </Space>
      }
      width={720}
      onCancel={onClose}
      footer={[
        <Button key="cancel" onClick={onClose}>
          ยกเลิก
        </Button>,
        <Button
          key="generate"
          type="primary"
          icon={<PrinterOutlined />}
          loading={generating}
          onClick={handleGenerate}
          disabled={!selectedRoom}
          size="large"
        >
          สร้างบิล & พิมพ์
        </Button>,
      ]}
      destroyOnClose
    >
      <div className="space-y-5">
        {/* Room & Period Selection */}
        <div className="rounded-xl border border-slate-200 bg-gradient-to-r from-sky-50 to-white p-4">
          <Text strong className="mb-3 block text-sm">
            📋 เลือกห้อง & ประจำเดือน
          </Text>
          <Row gutter={[12, 12]}>
            <Col xs={24} sm={12}>
              <Text type="secondary" className="text-xs">
                ห้อง
              </Text>
              <Select
                className="!w-full"
                placeholder="เลือกห้อง..."
                value={selectedRoom}
                onChange={setSelectedRoom}
                showSearch
                optionFilterProp="label"
                options={roomList.map((r) => ({
                  value: r.id,
                  label: `${r.number}${r.tenantName ? ` — ${r.tenantName}` : ' (ว่าง)'}`,
                }))}
                size="large"
              />
            </Col>
            <Col xs={12} sm={6}>
              <Text type="secondary" className="text-xs">
                เดือน
              </Text>
              <Select
                className="!w-full"
                value={month}
                onChange={setMonth}
                options={monthOptions}
                size="large"
              />
            </Col>
            <Col xs={12} sm={6}>
              <Text type="secondary" className="text-xs">
                ปี
              </Text>
              <Select
                className="!w-full"
                value={year}
                onChange={setYear}
                options={yearOptions}
                size="large"
              />
            </Col>
          </Row>
          {selectedRoomObj && (
            <div className="mt-3 rounded-lg bg-white p-2 text-xs text-slate-600">
              <span className="mr-3">
                🏠 ห้อง <strong className="text-[#1e5a8a]">{selectedRoomObj.number}</strong>
              </span>
              {selectedRoomObj.tenantName && (
                <span>
                  👤 <strong>{selectedRoomObj.tenantName}</strong>
                </span>
              )}
            </div>
          )}
        </div>

        {/* Meter Readings & Quantities */}
        <div className="rounded-xl border border-slate-200 p-4">
          <div className="mb-3 flex items-center gap-2">
            <Text strong className="text-sm">
              ⚡ ข้อมูลรายการ
            </Text>
            {loadingMeters && <Spin size="small" />}
            {autoFilled && !loadingMeters && (
              <Tag icon={<CheckCircleOutlined />} color="success" className="!text-xs">
                ดึงค่ามิเตอร์เดือนก่อนอัตโนมัติ
              </Tag>
            )}
          </div>
          <div className="space-y-3">
            {tpl.items.map((item) => (
              <div
                key={item.id}
                className="rounded-lg border border-slate-100 bg-slate-50/60 p-3"
              >
                <div className="mb-2 flex items-center gap-2">
                  {item.hasMeter ? (
                    item.label.includes('ไฟ') ? (
                      <ThunderboltOutlined className="text-amber-500" />
                    ) : (
                      <ExperimentOutlined className="text-sky-500" />
                    )
                  ) : (
                    <FileTextOutlined className="text-slate-400" />
                  )}
                  <Text strong className="text-sm">
                    {item.label}
                  </Text>
                  <Text type="secondary" className="ml-auto text-xs">
                    {thb.format(item.unitPrice)} ฿/หน่วย
                  </Text>
                </div>
                <Row gutter={[8, 8]}>
                  {item.hasMeter ? (
                    <>
                      <Col xs={12} sm={8}>
                        <Text type="secondary" className="text-xs">
                          เลขก่อน
                          {autoFilled && meters[item.id]?.before > 0 && (
                            <span className="ml-1 text-green-600">(อัตโนมัติ)</span>
                          )}
                        </Text>
                        <InputNumber
                          min={0}
                          value={meters[item.id]?.before ?? 0}
                          onChange={(v) => updateMeter(item.id, 'before', v ?? 0)}
                          className="!w-full"
                          size="large"
                        />
                      </Col>
                      <Col xs={12} sm={8}>
                        <Text type="secondary" className="text-xs">
                          เลขหลัง
                        </Text>
                        <InputNumber
                          min={0}
                          value={meters[item.id]?.after ?? 0}
                          onChange={(v) => updateMeter(item.id, 'after', v ?? 0)}
                          className="!w-full"
                          size="large"
                        />
                      </Col>
                      <Col xs={24} sm={8}>
                        <Text type="secondary" className="text-xs">
                          จำนวนหน่วย
                        </Text>
                        <div className="flex h-10 items-center rounded-lg bg-white px-3 text-lg font-bold text-[#1e5a8a]">
                          {Math.max(
                            0,
                            (meters[item.id]?.after ?? 0) - (meters[item.id]?.before ?? 0),
                          )}
                        </div>
                      </Col>
                    </>
                  ) : (
                    <Col xs={12}>
                      <Text type="secondary" className="text-xs">
                        จำนวน
                      </Text>
                      <InputNumber
                        min={0}
                        step={1}
                        value={quantities[item.id] ?? item.defaultQty}
                        onChange={(v) => updateQty(item.id, v ?? 0)}
                        className="!w-full"
                        size="large"
                      />
                    </Col>
                  )}
                </Row>
                {item.minCharge != null && (
                  <Text type="secondary" className="mt-1 block text-xs">
                    ขั้นต่ำ {thb.format(item.minCharge)} บาท
                  </Text>
                )}
              </div>
            ))}
          </div>
        </div>

        {/* Live Total */}
        <Divider className="!my-2" />
        <div className="flex items-center justify-between rounded-xl bg-gradient-to-r from-[#1e5a8a] to-[#0f766e] px-5 py-4 text-white shadow-lg">
          <Title level={4} className="!mb-0 !text-white/90">
            รวมทั้งสิ้น
          </Title>
          <Title level={3} className="!mb-0 !text-white">
            {thb.format(liveTotal)} ฿
          </Title>
        </div>
      </div>
    </Modal>
  )
}
