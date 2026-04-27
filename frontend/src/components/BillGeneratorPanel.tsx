/**
 * BillGeneratorPanel — batch or single-room bill generation.
 *
 * Shows ALL rooms in a table with meter-reading inputs (water before/after,
 * electric before/after). The user can fill everything at once, then generate
 * bills for selected rooms. Draft data is persisted in localStorage so it
 * survives page navigation.
 */

import {
  CheckCircleOutlined,
  ExperimentOutlined,
  EyeOutlined,
  PrinterOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Checkbox,
  Col,
  InputNumber,
  Row,
  Select,
  Skeleton,
  Space,
  Tag,
  Typography,
  Modal,
} from 'antd'
import dayjs from 'dayjs'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { rooms as roomsApi, type Room } from '../lib/rooms'
import {
  billTemplateApi,
  computeLineTotal,
  type BillTemplate,
  type GeneratedBill,
  type GenerateBillRequest,
  type MeterReading,
  type ItemOverride,
} from '../lib/billTemplate'
import { BillPrintView } from './BillPrintView'

const { Text } = Typography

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

// ─── Draft persistence ──────────────────────────────────────────────────────

const DRAFT_PREFIX = 'sabuyhor.billDraft.'

type RoomMeterDraft = {
  waterBefore: number
  waterAfter: number
  electricBefore: number
  electricAfter: number
  roomPrice?: number
}

type DraftState = {
  month: number
  year: number
  rooms: Record<string, RoomMeterDraft>
}

function draftKey(apartmentId: string) {
  return `${DRAFT_PREFIX}${apartmentId}`
}

function loadDraft(apartmentId: string): DraftState | null {
  try {
    const raw = localStorage.getItem(draftKey(apartmentId))
    return raw ? (JSON.parse(raw) as DraftState) : null
  } catch {
    return null
  }
}

function saveDraft(apartmentId: string, draft: DraftState) {
  try {
    localStorage.setItem(draftKey(apartmentId), JSON.stringify(draft))
  } catch { /* quota exceeded — non-fatal */ }
}

function clearDraft(apartmentId: string) {
  try {
    localStorage.removeItem(draftKey(apartmentId))
  } catch { /* non-fatal */ }
}

// ─── Component ──────────────────────────────────────────────────────────────

type Props = {
  apartmentId: string
  tpl: BillTemplate | null
  onGenerated: (bills: GeneratedBill[]) => void
}

export function BillGeneratorPanel({ apartmentId, tpl, onGenerated }: Props) {
  const { message } = AntApp.useApp()

  const [roomList, setRoomList] = useState<Room[] | null>(null)
  const [month, setMonth] = useState<number>(dayjs().month() + 1)
  const [year, setYear] = useState<number>(dayjs().year())
  const [meterData, setMeterData] = useState<Record<string, RoomMeterDraft>>({})
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [lastSelectedIdx, setLastSelectedIdx] = useState<number | null>(null)
  const [generating, setGenerating] = useState<string | null>(null) // roomId being generated
  const [generatedRooms, setGeneratedRooms] = useState<Set<string>>(new Set())
  const [previewBill, setPreviewBill] = useState<GeneratedBill | null>(null)

  // Load rooms
  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    roomsApi
      .list(apartmentId)
      .then((list) => {
        if (!alive) return
        const sorted = list.sort((a, b) => a.number.localeCompare(b.number, 'th', { numeric: true }))
        setRoomList(sorted)

        // Restore draft
        const draft = loadDraft(apartmentId)
        if (draft) {
          setMonth(draft.month)
          setYear(draft.year)
          setMeterData(draft.rooms)
        }

        // Select ALL rooms by default
        setSelected(new Set(sorted.map((r) => r.id)))
      })
      .catch(() => {
        if (alive) void message.error('โหลดรายชื่อห้องไม่สำเร็จ')
      })
    return () => { alive = false }
  }, [apartmentId, message])

  // Persist draft whenever data changes
  useEffect(() => {
    if (!apartmentId || !roomList) return
    saveDraft(apartmentId, { month, year, rooms: meterData })
  }, [apartmentId, month, year, meterData, roomList])

  const updateMeter = useCallback(
    (roomId: string, field: keyof RoomMeterDraft, value: number) => {
      setMeterData((prev) => {
        const existing = prev[roomId] ?? {
          waterBefore: 0,
          waterAfter: 0,
          electricBefore: 0,
          electricAfter: 0,
        }
        return {
          ...prev,
          [roomId]: { ...existing, [field]: value },
        }
      })
    },
    [],
  )

  const toggleRoom = useCallback(
    (roomId: string, index: number, checked: boolean, shiftKey: boolean) => {
      setSelected((prev) => {
        const next = new Set(prev)
        if (shiftKey && lastSelectedIdx !== null && roomList) {
          const start = Math.min(lastSelectedIdx, index)
          const end = Math.max(lastSelectedIdx, index)
          for (let i = start; i <= end; i++) {
            if (checked) next.add(roomList[i].id)
            else next.delete(roomList[i].id)
          }
        } else {
          if (checked) next.add(roomId)
          else next.delete(roomId)
        }
        return next
      })
      setLastSelectedIdx(index)
    },
    [roomList, lastSelectedIdx]
  )

  const selectAll = useCallback(() => {
    if (!roomList) return
    setSelected(new Set(roomList.map((r) => r.id)))
  }, [roomList])

  const selectNone = useCallback(() => {
    setSelected(new Set())
  }, [])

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

  const waterItem = useMemo(() => tpl?.items.find((i) => i.hasMeter && i.label.includes('น้ำ')), [tpl])
  const electricItem = useMemo(() => tpl?.items.find((i) => i.hasMeter && i.label.includes('ไฟ')), [tpl])
  const rentItem = useMemo(() => tpl?.items.find((i) => i.id === 'rent' || i.label.includes('เช่า')), [tpl])

  function roomTotal(room: Room): number {
    if (!tpl) return 0
    const m = meterData[room.id] ?? { waterBefore: 0, waterAfter: 0, electricBefore: 0, electricAfter: 0 }
    return tpl.items.reduce((sum, item) => {
      let qty = item.defaultQty
      let unitPrice = item.unitPrice

      if (item.hasMeter) {
        if (waterItem && item.id === waterItem.id) {
          qty = Math.max(0, (m.waterAfter ?? 0) - (m.waterBefore ?? 0))
        } else if (electricItem && item.id === electricItem.id) {
          qty = Math.max(0, (m.electricAfter ?? 0) - (m.electricBefore ?? 0))
        }
      }

      if (rentItem && item.id === rentItem.id) {
        if (m.roomPrice !== undefined && m.roomPrice >= 0) {
          unitPrice = m.roomPrice
        } else if (room.roomPrice != null && room.roomPrice >= 0) {
          unitPrice = room.roomPrice
        }
      }

      return sum + computeLineTotal({ ...item, unitPrice }, qty)
    }, 0)
  }

  async function handleGenerate(room: Room, previewOnly = false) {
    if (!tpl) return null
    setGenerating(room.id)
    try {
      const m = meterData[room.id] ?? { waterBefore: 0, waterAfter: 0, electricBefore: 0, electricAfter: 0 }
      const meterReadings: MeterReading[] = []
      if (waterItem) {
        meterReadings.push({ itemId: waterItem.id, before: m.waterBefore, after: m.waterAfter })
      }
      if (electricItem) {
        meterReadings.push({ itemId: electricItem.id, before: m.electricBefore, after: m.electricAfter })
      }

      const itemOverrides: ItemOverride[] = []
      if (rentItem) {
        let rentPrice = rentItem.unitPrice
        if (m.roomPrice !== undefined && m.roomPrice >= 0) {
          rentPrice = m.roomPrice
        } else if (room.roomPrice != null && room.roomPrice >= 0) {
          rentPrice = room.roomPrice
        }
        if (rentPrice !== rentItem.unitPrice) {
          itemOverrides.push({ itemId: rentItem.id, unitPrice: rentPrice })
        }
      }

      const req: GenerateBillRequest = {
        roomNumber: room.number,
        tenantName: room.tenantName || '',
        month,
        year,
        billDate: dayjs().format('YYYY-MM-DD'),
        meterReadings,
        itemOverrides,
      }

      const bill = await billTemplateApi.generate(apartmentId, req)
      if (previewOnly) {
        return bill
      }
      setGeneratedRooms((prev) => new Set(prev).add(room.id))
      return bill
    } catch (err: any) {
      void message.error(err.message ?? 'สร้างบิลไม่สำเร็จ')
      return null
    } finally {
      setGenerating(null)
    }
  }

  async function handleGenerateSelected() {
    if (!roomList || !tpl) return
    const rooms = roomList.filter((r) => selected.has(r.id))
    const bills: GeneratedBill[] = []
    for (const room of rooms) {
      const bill = await handleGenerate(room)
      if (bill) bills.push(bill)
    }
    if (bills.length > 0) {
      void message.success(`สร้างบิลสำเร็จ ${bills.length} ห้อง`)
      onGenerated(bills)
    }
  }

  function handleClearDraft() {
    clearDraft(apartmentId)
    setMeterData({})
    setGeneratedRooms(new Set())
    void message.info('ล้างข้อมูลเรียบร้อย')
  }

  if (!tpl) return null

  if (!roomList) {
    return <Skeleton active paragraph={{ rows: 6 }} />
  }

  return (
    <div className="space-y-4">
      {/* Period & Controls */}
      <Card size="small" className="border-sky-900/10">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <Text strong>📅 ประจำเดือน:</Text>
            <Select
              value={month}
              onChange={setMonth}
              options={monthOptions}
              className="!min-w-[130px]"
            />
            <Select
              value={year}
              onChange={setYear}
              options={yearOptions}
              className="!min-w-[140px]"
            />
          </div>
          <Space wrap>
            <Button size="small" onClick={selectAll}>เลือกทั้งหมด</Button>
            <Button size="small" onClick={selectNone}>ยกเลิกทั้งหมด</Button>
            <Button size="small" danger onClick={handleClearDraft}>ล้างข้อมูล</Button>
          </Space>
        </div>
      </Card>

      {/* All Rooms Table */}
      <div className="space-y-2">
        {/* Header */}
        <div 
          className="hidden rounded-t-xl bg-[#1e5a8a] px-4 py-2.5 text-xs font-medium text-white sm:grid sm:gap-2"
          style={{ gridTemplateColumns: '32px 2fr 1.5fr 1fr 1fr 1fr 1fr 110px' }}
        >
          <div></div>
          <div>ห้อง / ผู้เช่า</div>
          <div className="text-center">ค่าเช่า</div>
          <div className="text-center">
            <ExperimentOutlined className="mr-1" />น้ำ ก่อน
          </div>
          <div className="text-center">
            <ExperimentOutlined className="mr-1" />น้ำ หลัง
          </div>
          <div className="text-center">
            <ThunderboltOutlined className="mr-1" />ไฟ ก่อน
          </div>
          <div className="text-center">
            <ThunderboltOutlined className="mr-1" />ไฟ หลัง
          </div>
          <div className="text-right">รวม</div>
        </div>

        {/* Room Rows */}
        {roomList.map((room, idx) => {
          const m = meterData[room.id] ?? { waterBefore: 0, waterAfter: 0, electricBefore: 0, electricAfter: 0 }
          const total = roomTotal(room)
          const isSelected = selected.has(room.id)
          const isDone = generatedRooms.has(room.id)

          return (
            <div
              key={room.id}
              className={`rounded-lg border p-3 transition-all sm:grid sm:items-center sm:gap-2 sm:p-2 ${
                isDone
                  ? 'border-emerald-200 bg-emerald-50/50'
                  : isSelected
                    ? 'border-sky-200 bg-sky-50/30'
                    : 'border-slate-200 bg-white'
              } ${idx % 2 === 1 ? 'sm:bg-slate-50/40' : ''}`}
              style={{ gridTemplateColumns: '32px 2fr 1.5fr 1fr 1fr 1fr 1fr 110px' }}
            >
              {/* Select checkbox */}
              <div className="mb-2 sm:mb-0">
                <Checkbox
                  checked={isSelected}
                  onChange={(e) => toggleRoom(room.id, idx, e.target.checked, (e.nativeEvent as PointerEvent).shiftKey)}
                />
              </div>

              {/* Room info */}
              <div className="mb-2 min-w-0 sm:mb-0">
                <div className="flex items-center gap-2">
                  <Text strong className="truncate text-[#1e5a8a]">{room.number}</Text>
                  {isDone && <CheckCircleOutlined className="text-emerald-500 flex-shrink-0" />}
                </div>
                <div className="truncate text-xs text-slate-500">
                  {room.tenantName || <span className="italic text-slate-400">ว่าง</span>}
                </div>
              </div>

              {/* Rent Input */}
              <div className="mb-1 sm:mb-0">
                <div className="mb-0.5 text-[10px] text-slate-500 sm:hidden">
                  ค่าเช่า
                </div>
                <InputNumber
                  min={0}
                  value={m.roomPrice ?? room.roomPrice ?? rentItem?.unitPrice ?? 0}
                  onChange={(v) => updateMeter(room.id, 'roomPrice', v ?? 0)}
                  className="!w-full"
                  size="small"
                />
              </div>

              {/* Mobile labels + inputs */}
              <div className="mb-1 sm:mb-0">
                <div className="mb-0.5 text-[10px] text-slate-500 sm:hidden">
                  <ExperimentOutlined className="text-sky-500" /> น้ำ ก่อน
                </div>
                <InputNumber
                  min={0}
                  value={m.waterBefore}
                  onChange={(v) => updateMeter(room.id, 'waterBefore', v ?? 0)}
                  className="!w-full"
                  size="small"
                />
              </div>

              <div className="mb-1 sm:mb-0">
                <div className="mb-0.5 text-[10px] text-slate-500 sm:hidden">
                  <ExperimentOutlined className="text-sky-500" /> น้ำ หลัง
                </div>
                <InputNumber
                  min={0}
                  value={m.waterAfter}
                  onChange={(v) => updateMeter(room.id, 'waterAfter', v ?? 0)}
                  className="!w-full"
                  size="small"
                />
              </div>

              <div className="mb-1 sm:mb-0">
                <div className="mb-0.5 text-[10px] text-slate-500 sm:hidden">
                  <ThunderboltOutlined className="text-amber-500" /> ไฟ ก่อน
                </div>
                <InputNumber
                  min={0}
                  value={m.electricBefore}
                  onChange={(v) => updateMeter(room.id, 'electricBefore', v ?? 0)}
                  className="!w-full"
                  size="small"
                />
              </div>

              <div className="mb-1 sm:mb-0">
                <div className="mb-0.5 text-[10px] text-slate-500 sm:hidden">
                  <ThunderboltOutlined className="text-amber-500" /> ไฟ หลัง
                </div>
                <InputNumber
                  min={0}
                  value={m.electricAfter}
                  onChange={(v) => updateMeter(room.id, 'electricAfter', v ?? 0)}
                  className="!w-full"
                  size="small"
                />
              </div>

              {/* Total + Generate */}
              <div className="mt-2 flex items-center justify-between sm:mt-0 sm:flex-col sm:items-end sm:justify-center sm:gap-1">
                <Text strong className="text-sm text-[#1e5a8a]">{thb.format(total)}</Text>
                <div className="flex gap-2">
                  <Button
                    type="link"
                    size="small"
                    icon={<EyeOutlined />}
                    loading={generating === room.id}
                    onClick={async () => {
                      const bill = await handleGenerate(room, true)
                      if (bill) setPreviewBill(bill)
                    }}
                    className="!px-0 !text-xs"
                    title="ดูตัวอย่าง"
                  />
                  <Button
                    type="link"
                    size="small"
                    icon={<PrinterOutlined />}
                    loading={generating === room.id}
                    onClick={async () => {
                      const bill = await handleGenerate(room)
                      if (bill) onGenerated([bill])
                    }}
                    className="!px-0 !text-xs"
                    title="พิมพ์"
                  />
                </div>
              </div>
            </div>
          )
        })}
      </div>

      {/* Bottom action bar */}
      <div className="sticky bottom-0 z-10 rounded-xl border border-sky-200 bg-white/95 p-4 shadow-lg backdrop-blur">
        <Row gutter={[12, 12]} align="middle">
          <Col xs={24} sm={12}>
            <div className="flex items-center gap-3">
              <Tag color="blue" className="!text-sm">
                เลือก {selected.size}/{roomList.length} ห้อง
              </Tag>
              {generatedRooms.size > 0 && (
                <Tag color="green" className="!text-sm">
                  <CheckCircleOutlined /> สร้างแล้ว {generatedRooms.size} ห้อง
                </Tag>
              )}
            </div>
          </Col>
          <Col xs={24} sm={12} className="sm:text-right">
            <Button
              type="primary"
              size="large"
              icon={<PrinterOutlined />}
              onClick={handleGenerateSelected}
              disabled={selected.size === 0}
              loading={generating !== null}
            >
              สร้างบิลที่เลือก ({selected.size} ห้อง)
            </Button>
          </Col>
        </Row>
      </div>
      {/* Preview Modal */}
      <Modal
        open={previewBill !== null}
        footer={null}
        onCancel={() => setPreviewBill(null)}
        width="100%"
        className="!m-0 !max-w-full !p-0"
        styles={{ body: { padding: 0, minHeight: '100vh', backgroundColor: '#f1f5f9' } }}
        destroyOnClose
        closeIcon={null}
      >
        {previewBill && (
          <BillPrintView bills={[previewBill]} onBack={() => setPreviewBill(null)} />
        )}
      </Modal>
    </div>
  )
}
