import {
  CalendarOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  DollarOutlined,
  ExclamationCircleOutlined,
  EyeOutlined,
  FileTextOutlined,
  FormOutlined,
  LoginOutlined,
  LogoutOutlined,
  MoreOutlined,
  PlusOutlined,
  PrinterOutlined,
  SearchOutlined,
  SendOutlined,
  SyncOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  DatePicker,
  Divider,
  Dropdown,
  Empty,
  Grid,
  Input,
  Modal,
  Segmented,
  Select,
  Space,
  Spin,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import dayjs from 'dayjs'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { BillPrintView } from '../components/BillPrintView'
import { MoveInBillPrintView } from '../components/MoveInBillPrintView'
import { MoveOutBillPrintView } from '../components/MoveOutBillPrintView'
import { ReservationPrintView } from '../components/ReservationPrintView'
import {
  billsApi,
  type Bill,
  type BillStatus,
  type GeneratedBill,
} from '../lib/billTemplate'
import { SendBillToLineModal } from '../components/SendBillToLineModal'
import { useApartmentCtx } from '../lib/layoutCtx'
import { moveInBillsApi, type MoveInBill } from '../lib/moveInTemplate'
import { moveOutBillsApi, type MoveOutBill } from '../lib/moveOutBills'
import {
  reservationsApi,
  type Reservation,
  type ReservationStatus,
} from '../lib/reservationTemplate'
import { matchesRoomSearch } from '../lib/roomSearch'

const { Title, Text } = Typography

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

const BILL_STATUS: Record<BillStatus, { color: string; label: string; icon: React.ReactNode }> = {
  pending: { color: 'orange', label: 'ค้างชำระ', icon: <SyncOutlined spin /> },
  paid: { color: 'green', label: 'ชำระแล้ว', icon: <CheckCircleOutlined /> },
  void: { color: 'red', label: 'ยกเลิก', icon: <CloseCircleOutlined /> },
}

/** Render the bill's status tag — replaces the plain BILL_STATUS lookup
 *  when the bill is in a special sub-state worth surfacing:
 *    - partial pay (status=pending, paidAmount > 0): "ชำระบางส่วน"
 *    - penalty waived (status=paid, penaltyWaived): green tag + "ยกเว้นค่าปรับ"
 *  Otherwise falls back to the plain status tag. */
function renderBillStatusTag(b: Bill) {
  const cfg = BILL_STATUS[b.status]
  if (b.status === 'pending' && (b.paidAmount ?? 0) > 0) {
    return (
      <Tag icon={cfg.icon} color="gold">
        ชำระบางส่วน
      </Tag>
    )
  }
  if (b.status === 'paid' && b.penaltyWaived) {
    return (
      <Space size={4} wrap>
        <Tag icon={cfg.icon} color={cfg.color}>{cfg.label}</Tag>
        <Tag color="purple" className="!text-[11px]">ยกเว้นค่าปรับ</Tag>
      </Space>
    )
  }
  return <Tag icon={cfg.icon} color={cfg.color}>{cfg.label}</Tag>
}

const RESERVATION_STATUS: Record<ReservationStatus, { color: string; label: string }> = {
  pending: { color: 'orange', label: 'รอย้ายเข้า' },
  converted: { color: 'green', label: 'ทำสัญญาแล้ว' },
  forfeited: { color: 'red', label: 'ยึดเงินประกัน' },
  cancelled: { color: 'default', label: 'ยกเลิก/คืนเงิน' },
}

const MOVE_OUT_STATUS: Record<BillStatus, { color: string; label: string; icon: React.ReactNode }> = {
  pending: { color: 'orange', label: 'รอดำเนินการ', icon: <SyncOutlined spin /> },
  paid: { color: 'green', label: 'เสร็จสิ้น', icon: <CheckCircleOutlined /> },
  void: { color: 'red', label: 'ยกเลิก', icon: <CloseCircleOutlined /> },
}

function formatThaiDate(value?: string | null) {
  if (!value) return '—'
  const d = dayjs(value)
  if (!d.isValid()) return '—'
  return `${d.format('DD/MM')}/${d.year() + 543}`
}

const thbNoDec = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 0,
  maximumFractionDigits: 0,
})

/** Render the bill's due-date cell. Adds a red "ค้าง N วัน" pill +
 *  late-fee amount when the bill is overdue. Returns "—" when the
 *  bill has no due date set (legacy data). */
function renderDueDateCell(b: Bill) {
  if (!b.dueDate) return <span className="text-slate-400">—</span>
  const overdue = (b.daysOverdue ?? 0) > 0 && b.status === 'pending'
  return (
    <div className="flex flex-col gap-0.5">
      <span className={overdue ? 'font-semibold text-red-600' : ''}>
        {formatThaiDate(b.dueDate)}
      </span>
      {overdue && (
        <Tooltip
          title={`ค่าปรับ ${thbNoDec.format(b.penaltyAmount ?? 0)} บาท (${
            b.daysOverdue
          } วัน × ${thbNoDec.format(b.penaltyPerDay ?? 0)})`}
        >
          <Tag
            icon={<ExclamationCircleOutlined />}
            color="red"
            className="!m-0 w-fit !text-[11px]"
          >
            ค้าง {b.daysOverdue} วัน +{thbNoDec.format(b.penaltyAmount ?? 0)} ฿
          </Tag>
        </Tooltip>
      )}
    </div>
  )
}

export function BillHistoryPage() {
  const { id: apartmentId } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { reloadUser, reloadApartment } = useApartmentCtx()
  // The header credit pill reads apartment.ownerCredits, so a LINE send
  // (which charges the owner wallet) must refresh the apartment too — not
  // just the profile — for the deduction to show in real time.
  const refreshBalance = useCallback(() => {
    reloadApartment()
    reloadUser()
  }, [reloadApartment, reloadUser])
  const { message, modal } = AntApp.useApp()
  const screens = Grid.useBreakpoint()
  const isMobile = screens.md === false

  // Deep-link support: the overview page's ค้างชำระ card lands here with
  // ?status=pending&period=all so the list shows every unpaid bill, matching
  // the card's all-periods count. Read once as initial state — after that the
  // on-page filters own the values.
  const [searchParams] = useSearchParams()
  const periodAll = searchParams.get('period') === 'all'

  const [tab, setTab] = useState<'monthly' | 'reservations' | 'moveIn' | 'moveOut'>('monthly')
  const [search, setSearch] = useState('')
  // year 0 = "ทุกปี": billsApi.list omits a falsy year and the backend skips
  // the filter for year <= 0, so 0 flows through as "no year filter".
  const [year, setYear] = useState(periodAll ? 0 : dayjs().year())
  // Default to the current calendar month so owners see the bills they
  // most likely care about. Clearing the filter (the X button on the Select)
  // sets this to undefined and falls through to "ทุกเดือน".
  const [monthFilter, setMonthFilter] = useState<number | undefined>(
    periodAll ? undefined : dayjs().month() + 1,
  )

  const [bills, setBills] = useState<Bill[]>([])
  const [billsLoading, setBillsLoading] = useState(false)
  // Status filter on the monthly bills tab. Defaults to "pending" because
  // unpaid bills are the action items owners care about most. Switching
  // tabs preserves it; "all" shows everything regardless.
  type BillStatusFilter = BillStatus | 'all'
  const statusParam = searchParams.get('status')
  const [statusFilter, setStatusFilter] = useState<BillStatusFilter>(
    statusParam === 'pending' || statusParam === 'paid' || statusParam === 'void' || statusParam === 'all'
      ? statusParam
      : 'pending',
  )
  // Bulk LINE send target. When set, opens BillPrintView with autoSendAll
  // enabled, which fires the existing confirmation + capture + push loop.
  const [bulkSendBills, setBulkSendBills] = useState<GeneratedBill[] | null>(null)
  const [reservations, setReservations] = useState<Reservation[]>([])
  const [reservationsLoading, setReservationsLoading] = useState(false)
  const [moveInBills, setMoveInBills] = useState<MoveInBill[]>([])
  const [moveInLoading, setMoveInLoading] = useState(false)
  const [moveOutBills, setMoveOutBills] = useState<MoveOutBill[]>([])
  const [moveOutLoading, setMoveOutLoading] = useState(false)

  const [previewBill, setPreviewBill] = useState<GeneratedBill | null>(null)
  const [previewReservation, setPreviewReservation] = useState<Reservation | null>(null)
  const [previewMoveIn, setPreviewMoveIn] = useState<MoveInBill | null>(null)
  const [previewMoveOut, setPreviewMoveOut] = useState<MoveOutBill | null>(null)

  // Edit-due-date modal — owners/managers can override a single bill's
  // due date here (e.g. when a tenant negotiates a late-payment extension).
  const [dueDateEditing, setDueDateEditing] = useState<Bill | null>(null)
  const [dueDateDraft, setDueDateDraft] = useState<string>('')
  const [dueDateSaving, setDueDateSaving] = useState(false)

  // Monthly bills — filtered by year/month.
  const fetchBills = useCallback(async () => {
    if (!apartmentId) return
    setBillsLoading(true)
    try {
      const data = await billsApi.list(apartmentId, year, monthFilter)
      setBills(data)
    } catch {
      void message.error('โหลดรายการบิลรายเดือนไม่สำเร็จ')
    } finally {
      setBillsLoading(false)
    }
  }, [apartmentId, year, monthFilter, message])

  const fetchReservations = useCallback(async () => {
    if (!apartmentId) return
    setReservationsLoading(true)
    try {
      const data = await reservationsApi.list(apartmentId)
      setReservations(data)
    } catch {
      void message.error('โหลดรายการใบจองไม่สำเร็จ')
    } finally {
      setReservationsLoading(false)
    }
  }, [apartmentId, message])

  const fetchMoveIn = useCallback(async () => {
    if (!apartmentId) return
    setMoveInLoading(true)
    try {
      const data = await moveInBillsApi.list(apartmentId)
      setMoveInBills(data)
    } catch {
      void message.error('โหลดรายการบิลแรกเข้าไม่สำเร็จ')
    } finally {
      setMoveInLoading(false)
    }
  }, [apartmentId, message])

  const fetchMoveOut = useCallback(async () => {
    if (!apartmentId) return
    setMoveOutLoading(true)
    try {
      const data = await moveOutBillsApi.list(apartmentId)
      setMoveOutBills(data)
    } catch {
      void message.error('โหลดรายการบิลย้ายออกไม่สำเร็จ')
    } finally {
      setMoveOutLoading(false)
    }
  }, [apartmentId, message])

  // Fetch all four lists eagerly so the tab labels show accurate counts
  // before the user clicks into them. Monthly bills re-fetch when the
  // year/month filter changes (handled by fetchBills' dependency array);
  // reservations + move-in/move-out bills are not period-filtered so they
  // only run on apartment change.
  useEffect(() => {
    void fetchBills()
  }, [fetchBills])

  useEffect(() => {
    void fetchReservations()
    void fetchMoveIn()
    void fetchMoveOut()
  }, [fetchReservations, fetchMoveIn, fetchMoveOut])

  // "ทุกปี" is value 0 (not undefined) so AntD Select round-trips it
  // reliably — same reason the month filter avoids an undefined option.
  const yearOptions = useMemo(() => {
    const current = dayjs().year()
    return [
      { value: 0, label: 'ทุกปี' },
      ...Array.from({ length: 6 }, (_, i) => current - 2 + i).map((y) => ({
        value: y,
        label: `${y + 543} (${y})`,
      })),
    ]
  }, [])

  // No explicit "ทุกเดือน" option — AntD Select doesn't reliably handle
  // an option whose `value` is `undefined`, so picking it from the dropdown
  // wouldn't actually clear the filter. Use the X button (allowClear) +
  // placeholder "ทุกเดือน" to express the unset state instead.
  const monthOptions = useMemo(
    () => THAI_MONTHS.slice(1).map((label, i) => ({ value: i + 1, label })),
    [],
  )

  // Room search applies to all four tabs. Tab-label counts stay on the
  // unfiltered lists (same convention as the rooms page's stat cards).
  const searchedBills = useMemo(
    () => bills.filter((b) => matchesRoomSearch(search, b.roomNumber, b.tenantName)),
    [bills, search],
  )
  const searchedReservations = useMemo(
    () =>
      reservations.filter((r) =>
        matchesRoomSearch(search, r.roomNumber, r.prospectName, r.prospectPhone),
      ),
    [reservations, search],
  )
  const searchedMoveInBills = useMemo(
    () => moveInBills.filter((b) => matchesRoomSearch(search, b.roomNumber, b.tenantName)),
    [moveInBills, search],
  )
  const searchedMoveOutBills = useMemo(
    () =>
      moveOutBills.filter((b) =>
        matchesRoomSearch(search, b.roomNumber, b.tenantName, b.tenantPhone),
      ),
    [moveOutBills, search],
  )

  function billToGeneratedBill(bill: Bill): GeneratedBill {
    return {
      // id is REQUIRED for the bulk LINE send. BillPrintView's
      // sendableBills filter rejects entries without an id, which silently
      // turns the bulk-send into a no-op (no confirm modal, nothing).
      id: bill.id,
      title: bill.templateSnapshot.title,
      businessName: bill.templateSnapshot.businessName,
      address: bill.templateSnapshot.address,
      contactLine: bill.templateSnapshot.contactLine,
      logoDataUrl: bill.templateSnapshot.logoDataUrl,
      logoSize: bill.templateSnapshot.logoSize,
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
      dueDate: bill.dueDate,
      // Live penalty (server-annotated) — flows into the totals breakdown
      // and the captured image sent to LINE.
      penaltyAmount: bill.penaltyAmount,
      daysOverdue: bill.daysOverdue,
      penaltyPerDay: bill.penaltyPerDay,
    }
  }

  async function handleBillStatusChange(bill: Bill, newStatus: BillStatus) {
    const labels: Record<BillStatus, string> = {
      paid: 'ชำระแล้ว',
      void: 'ยกเลิก',
      pending: 'ค้างชำระ',
    }
    const confirmed = await new Promise<boolean>((resolve) => {
      modal.confirm({
        title: `เปลี่ยนสถานะเป็น "${labels[newStatus]}"?`,
        content: newStatus === 'void'
          ? 'การยกเลิกบิลจะลบรายการรายได้ที่เชื่อมโยงด้วย'
          : `บิล ${bill.billNumber} จะถูกเปลี่ยนสถานะ`,
        okText: 'ยืนยัน',
        cancelText: 'ยกเลิก',
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!confirmed) return
    try {
      const updated = await billsApi.updateStatus(bill.id, newStatus)
      setBills((prev) => prev.map((b) => (b.id === updated.id ? updated : b)))
      void message.success(`อัปเดตสถานะ ${bill.billNumber} สำเร็จ`)
    } catch {
      void message.error('อัปเดตสถานะไม่สำเร็จ')
    }
  }

  async function handleWaivePenalty(bill: Bill) {
    const penaltyLabel = thbNoDec.format(bill.penaltyAmount ?? 0)
    const confirmed = await new Promise<boolean>((resolve) => {
      modal.confirm({
        title: 'ยืนยันยกเว้นค่าปรับ?',
        content: (
          <div className="space-y-1 text-sm">
            <div>
              บิล <Text strong>{bill.billNumber}</Text> · ห้อง{' '}
              <Text strong>{bill.roomNumber}</Text>
            </div>
            {(bill.penaltyAmount ?? 0) > 0 && (
              <div className="text-amber-700">
                ค่าปรับ {penaltyLabel} บาท จะถูกยกเว้น
              </div>
            )}
            <div className="text-xs text-slate-500">
              หากผู้เช่าชำระเงินตรงยอด {thbNoDec.format(bill.grandTotal)} บาท แล้ว ระบบจะปิดบิลให้อัตโนมัติ
            </div>
          </div>
        ),
        okText: 'ยกเว้นค่าปรับ',
        cancelText: 'ยกเลิก',
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!confirmed) return
    try {
      const updated = await billsApi.waivePenalty(bill.id)
      setBills((prev) => prev.map((b) => (b.id === updated.id ? updated : b)))
      void message.success('ยกเว้นค่าปรับสำเร็จ')
    } catch (err) {
      const apiErr = err as { message?: string }
      void message.error(apiErr.message ?? 'ยกเว้นค่าปรับไม่สำเร็จ')
    }
  }

  function openDueDateEditor(bill: Bill) {
    setDueDateEditing(bill)
    setDueDateDraft(bill.dueDate || '')
  }

  async function handleSaveDueDate() {
    if (!dueDateEditing || !dueDateDraft) {
      setDueDateEditing(null)
      return
    }
    setDueDateSaving(true)
    try {
      const updated = await billsApi.updateDueDate(dueDateEditing.id, dueDateDraft)
      setBills((prev) => prev.map((b) => (b.id === updated.id ? updated : b)))
      void message.success('ปรับวันครบกำหนดสำเร็จ')
      setDueDateEditing(null)
    } catch (err) {
      const apiErr = err as { message?: string }
      void message.error(apiErr.message ?? 'ปรับวันครบกำหนดไม่สำเร็จ')
    } finally {
      setDueDateSaving(false)
    }
  }

  async function handleMoveInStatusChange(bill: MoveInBill, newStatus: BillStatus) {
    try {
      const updated = await moveInBillsApi.updateStatus(bill.id, newStatus)
      setMoveInBills((prev) => prev.map((b) => (b.id === updated.id ? updated : b)))
      void message.success('อัปเดตสถานะแล้ว')
    } catch {
      void message.error('อัปเดตสถานะไม่สำเร็จ')
    }
  }

  async function handleMoveOutStatusChange(bill: MoveOutBill, newStatus: BillStatus) {
    try {
      const updated = await moveOutBillsApi.updateStatus(bill.id, newStatus)
      setMoveOutBills((prev) => prev.map((b) => (b.id === updated.id ? updated : b)))
      void message.success('อัปเดตสถานะแล้ว')
    } catch {
      void message.error('อัปเดตสถานะไม่สำเร็จ')
    }
  }

  // The send-to-LINE flow is now driven by a modal so the owner can preview
  // the rendered bill image and tweak the message before pushing.
  const [sendingBill, setSendingBill] = useState<
    | { kind: 'monthly'; data: Bill }
    | { kind: 'moveIn'; data: MoveInBill }
    | { kind: 'moveOut'; data: MoveOutBill }
    | null
  >(null)

  function handleSendMonthlyBillToLine(bill: Bill) {
    setSendingBill({ kind: 'monthly', data: bill })
  }

  function handleSendMoveInBillToLine(bill: MoveInBill) {
    setSendingBill({ kind: 'moveIn', data: bill })
  }

  function handleSendMoveOutBillToLine(bill: MoveOutBill) {
    setSendingBill({ kind: 'moveOut', data: bill })
  }

  async function handleReservationStatus(res: Reservation, status: ReservationStatus) {
    try {
      const updated = await reservationsApi.updateStatus(res.id, status)
      setReservations((prev) => prev.map((x) => (x.id === updated.id ? updated : x)))
      void message.success('อัปเดตใบจองแล้ว')
    } catch {
      void message.error('อัปเดตใบจองไม่สำเร็จ')
    }
  }

  // ─── Mobile card renderers ────────────────────────────────────────────────

  function renderBillCards(list: Bill[]) {
    if (list.length === 0) {
      return (
        <Empty
          description={
            <div className="space-y-1">
              <div className="font-medium text-slate-700">ยังไม่มีบิลรายเดือน</div>
              <div className="text-xs text-slate-500">
                บิลรายเดือนสร้างจากหน้าห้องพัก โดยกดปุ่ม "ออกบิลรายเดือน"
              </div>
            </div>
          }
          className="!my-8"
        >
          <Button
            type="primary"
            icon={<PrinterOutlined />}
            onClick={() => navigate(`/apartments/${apartmentId}/rooms`)}
          >
            ไปหน้าห้องพักเพื่อสร้างบิล
          </Button>
        </Empty>
      )
    }
    return (
      <div className="space-y-3">
        {list.map((b) => {
          const kebab: Array<
            { key: string; label: string; danger?: boolean; onClick: () => void } | { type: 'divider' }
          > = []
          if (b.status !== 'void') {
            kebab.push({
              key: 'send-line',
              label: 'ส่ง LINE',
              onClick: () => handleSendMonthlyBillToLine(b),
            })
          }
          if (b.status === 'pending') {
            kebab.push({
              key: 'mark-paid',
              label: 'ทำเครื่องหมายชำระ',
              onClick: () => handleBillStatusChange(b, 'paid'),
            })
          }
          if (b.status === 'paid') {
            kebab.push({
              key: 'mark-pending',
              label: 'เปลี่ยนเป็นค้างชำระ',
              onClick: () => handleBillStatusChange(b, 'pending'),
            })
          }
          if (b.status !== 'void') {
            kebab.push({
              key: 'edit-due-date',
              label: 'ปรับวันครบกำหนด',
              onClick: () => openDueDateEditor(b),
            })
          }
          if (
            b.status === 'pending' &&
            (b.penaltyAmount ?? 0) > 0 &&
            !b.penaltyWaived
          ) {
            kebab.push({
              key: 'waive-penalty',
              label: 'ยกเว้นค่าปรับล่าช้า',
              onClick: () => handleWaivePenalty(b),
            })
          }
          if (b.status !== 'void') {
            kebab.push({ type: 'divider' })
            kebab.push({
              key: 'void',
              label: 'ยกเลิกบิล',
              danger: true,
              onClick: () => handleBillStatusChange(b, 'void'),
            })
          }
          const overdue = (b.daysOverdue ?? 0) > 0 && b.status === 'pending'
          return (
            <Card
              key={b.id}
              size="small"
              className={`border-slate-200 ${b.status === 'void' ? 'opacity-50' : ''}`}
              styles={{ body: { padding: 14 } }}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Text strong className="text-[#1e5a8a]">{b.billNumber}</Text>
                    <Tag color="blue">{b.roomNumber}</Tag>
                    {renderBillStatusTag(b)}
                  </div>
                  <div className="mt-1.5 truncate text-base text-slate-700">
                    {b.tenantName || <span className="text-slate-400">—</span>}
                  </div>
                </div>
                {kebab.length > 0 && (
                  <Dropdown menu={{ items: kebab }} trigger={['click']} placement="bottomRight">
                    <Button type="text" icon={<MoreOutlined />} />
                  </Dropdown>
                )}
              </div>
              <Divider className="!my-3" />
              <dl className="grid grid-cols-[100px_1fr] gap-y-1.5 text-sm">
                <dt className="text-slate-500">ประจำเดือน</dt>
                <dd>{THAI_MONTHS[b.month]} {b.year + 543}</dd>
                <dt className="text-slate-500">ครบกำหนด</dt>
                <dd>{renderDueDateCell(b)}</dd>
                <dt className="text-slate-500">ยอดรวม</dt>
                <dd>
                  <Text strong>{thb.format(b.grandTotal)} ฿</Text>
                  {overdue && (
                    <span className="ml-2 text-xs text-red-600">
                      +{thbNoDec.format(b.penaltyAmount ?? 0)} ปรับ
                    </span>
                  )}
                </dd>
                {b.status === 'pending' && (b.paidAmount ?? 0) > 0 && (
                  <>
                    <dt className="text-slate-500">ชำระแล้ว</dt>
                    <dd className="text-green-700">{thb.format(b.paidAmount ?? 0)} ฿</dd>
                    <dt className="text-slate-500">เหลือต้องจ่าย</dt>
                    <dd>
                      <Text strong className="text-amber-700">
                        {thb.format(b.residual ?? 0)} ฿
                      </Text>
                    </dd>
                  </>
                )}
              </dl>
              <div className="mt-3 flex flex-col gap-2">
                <Button
                  block
                  type="primary"
                  icon={<EyeOutlined />}
                  onClick={() => setPreviewBill(billToGeneratedBill(b))}
                >
                  ดูบิล
                </Button>
                {b.status === 'pending' && (
                  <Button
                    block
                    icon={<DollarOutlined />}
                    onClick={() => handleBillStatusChange(b, 'paid')}
                    className="!bg-green-600 !border-green-600 !text-white hover:!bg-green-500"
                  >
                    ทำเครื่องหมายชำระ
                  </Button>
                )}
              </div>
            </Card>
          )
        })}
      </div>
    )
  }

  function renderReservationCards(list: Reservation[]) {
    if (list.length === 0) {
      return (
        <Empty
          description={
            <div className="space-y-1">
              <div className="font-medium text-slate-700">ยังไม่มีใบจองห้อง</div>
              <div className="text-xs text-slate-500">
                ใบจองสร้างจากหน้าห้องพัก โดยกดปุ่ม "จองห้อง" ที่ห้องว่าง
              </div>
            </div>
          }
          className="!my-8"
        >
          <Button
            type="primary"
            icon={<FormOutlined />}
            onClick={() => navigate(`/apartments/${apartmentId}/rooms`)}
          >
            ไปหน้าห้องพักเพื่อจองห้อง
          </Button>
        </Empty>
      )
    }
    return (
      <div className="space-y-3">
        {list.map((r) => {
          const cfg = RESERVATION_STATUS[r.status]
          const kebab: Array<
            { key: string; label: string; danger?: boolean; onClick: () => void }
          > = []
          if (r.status === 'pending') {
            kebab.push({
              key: 'forfeit',
              label: 'ยึดเงินประกัน',
              danger: true,
              onClick: () => handleReservationStatus(r, 'forfeited'),
            })
            kebab.push({
              key: 'cancel-refund',
              label: 'ยกเลิก / คืนเงิน',
              onClick: () => handleReservationStatus(r, 'cancelled'),
            })
          }
          return (
            <Card
              key={r.id}
              size="small"
              className="border-slate-200"
              styles={{ body: { padding: 14 } }}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Text strong className="text-[#1e5a8a]">{r.reservationNumber}</Text>
                    <Tag color="blue">{r.roomNumber}</Tag>
                    <Tag color={cfg.color}>{cfg.label}</Tag>
                  </div>
                  <div className="mt-1.5 truncate text-base text-slate-700">
                    {r.prospectName}
                  </div>
                </div>
                {kebab.length > 0 && (
                  <Dropdown menu={{ items: kebab }} trigger={['click']} placement="bottomRight">
                    <Button type="text" icon={<MoreOutlined />} />
                  </Dropdown>
                )}
              </div>
              <Divider className="!my-3" />
              <dl className="grid grid-cols-[100px_1fr] gap-y-1.5 text-sm">
                <dt className="text-slate-500">วันที่ออก</dt>
                <dd>{formatThaiDate(r.reservationDate)}</dd>
                <dt className="text-slate-500">วันย้ายเข้า</dt>
                <dd>{formatThaiDate(r.moveInTargetDate)}</dd>
                <dt className="text-slate-500">ยอดมัดจำ</dt>
                <dd><Text strong>{thb.format(r.total)} ฿</Text></dd>
              </dl>
              <div className="mt-3">
                <Button
                  block
                  type="primary"
                  icon={<EyeOutlined />}
                  onClick={() => setPreviewReservation(r)}
                >
                  ดูใบจอง
                </Button>
              </div>
            </Card>
          )
        })}
      </div>
    )
  }

  function renderMoveInCards(list: MoveInBill[]) {
    if (list.length === 0) {
      return (
        <Empty
          description={
            <div className="space-y-1">
              <div className="font-medium text-slate-700">ยังไม่มีบิลแรกเข้า</div>
              <div className="text-xs text-slate-500">
                บิลแรกเข้าสร้างจากหน้าห้องพัก เมื่อมีผู้เช่าย้ายเข้า
              </div>
            </div>
          }
          className="!my-8"
        >
          <Button
            type="primary"
            icon={<LoginOutlined />}
            onClick={() => navigate(`/apartments/${apartmentId}/rooms`)}
          >
            ไปหน้าห้องพัก
          </Button>
        </Empty>
      )
    }
    return (
      <div className="space-y-3">
        {list.map((b) => {
          const cfg = BILL_STATUS[b.status]
          const kebab: Array<
            { key: string; label: string; danger?: boolean; onClick: () => void } | { type: 'divider' }
          > = []
          if (b.status !== 'void') {
            kebab.push({
              key: 'send-line',
              label: 'ส่ง LINE',
              onClick: () => handleSendMoveInBillToLine(b),
            })
          }
          if (b.status === 'pending') {
            kebab.push({
              key: 'mark-paid',
              label: 'ทำเครื่องหมายชำระ',
              onClick: () => handleMoveInStatusChange(b, 'paid'),
            })
          }
          if (b.status !== 'void') {
            kebab.push({ type: 'divider' })
            kebab.push({
              key: 'void',
              label: 'ยกเลิกบิล',
              danger: true,
              onClick: () => handleMoveInStatusChange(b, 'void'),
            })
          }
          return (
            <Card
              key={b.id}
              size="small"
              className={`border-slate-200 ${b.status === 'void' ? 'opacity-50' : ''}`}
              styles={{ body: { padding: 14 } }}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Text strong className="text-[#1e5a8a]">{b.billNumber}</Text>
                    <Tag color="blue">{b.roomNumber}</Tag>
                    <Tag icon={cfg.icon} color={cfg.color}>{cfg.label}</Tag>
                  </div>
                  <div className="mt-1.5 truncate text-base text-slate-700">
                    {b.tenantName || <span className="text-slate-400">—</span>}
                  </div>
                </div>
                {kebab.length > 0 && (
                  <Dropdown menu={{ items: kebab }} trigger={['click']} placement="bottomRight">
                    <Button type="text" icon={<MoreOutlined />} />
                  </Dropdown>
                )}
              </div>
              <Divider className="!my-3" />
              <dl className="grid grid-cols-[100px_1fr] gap-y-1.5 text-sm">
                <dt className="text-slate-500">ย้ายเข้า</dt>
                <dd>{formatThaiDate(b.moveInDate)}</dd>
                <dt className="text-slate-500">ก่อนหัก</dt>
                <dd>{thb.format(b.subtotal)} ฿</dd>
                {b.deductionTotal > 0 && (
                  <>
                    <dt className="text-slate-500">หัก</dt>
                    <dd className="text-amber-700">−{thb.format(b.deductionTotal)} ฿</dd>
                  </>
                )}
                <dt className="text-slate-500">ยอดสุทธิ</dt>
                <dd><Text strong>{thb.format(b.grandTotal)} ฿</Text></dd>
              </dl>
              <div className="mt-3 flex flex-col gap-2">
                <Button
                  block
                  type="primary"
                  icon={<EyeOutlined />}
                  onClick={() => setPreviewMoveIn(b)}
                >
                  ดูบิล
                </Button>
                {b.status === 'pending' && (
                  <Button
                    block
                    icon={<DollarOutlined />}
                    onClick={() => handleMoveInStatusChange(b, 'paid')}
                    className="!bg-green-600 !border-green-600 !text-white hover:!bg-green-500"
                  >
                    ทำเครื่องหมายชำระ
                  </Button>
                )}
              </div>
            </Card>
          )
        })}
      </div>
    )
  }

  function renderMoveOutCards(list: MoveOutBill[]) {
    if (list.length === 0) {
      return (
        <Empty
          description={
            <div className="space-y-1">
              <div className="font-medium text-slate-700">ยังไม่มีบิลย้ายออก</div>
              <div className="text-xs text-slate-500">
                บิลย้ายออกสร้างจากหน้าห้องพัก เมื่อมีผู้เช่าย้ายออก
              </div>
            </div>
          }
          className="!my-8"
        >
          <Button
            type="primary"
            icon={<LogoutOutlined />}
            onClick={() => navigate(`/apartments/${apartmentId}/rooms`)}
          >
            ไปหน้าห้องพัก
          </Button>
        </Empty>
      )
    }
    return (
      <div className="space-y-3">
        {list.map((b) => {
          const cfg = MOVE_OUT_STATUS[b.status]
          const paidLabel = b.dueAmount > 0 ? 'บันทึกว่าเก็บเงินแล้ว' : 'บันทึกว่าคืนเงินแล้ว'
          const kebab: Array<
            { key: string; label: string; danger?: boolean; onClick: () => void } | { type: 'divider' }
          > = []
          if (b.status !== 'void' && b.lineUserId) {
            kebab.push({
              key: 'send-line',
              label: 'ส่ง LINE',
              onClick: () => handleSendMoveOutBillToLine(b),
            })
          }
          if (b.status === 'pending') {
            kebab.push({
              key: 'mark-paid',
              label: paidLabel,
              onClick: () => handleMoveOutStatusChange(b, 'paid'),
            })
            kebab.push({ type: 'divider' })
          }
          if (b.status !== 'void') {
            kebab.push({
              key: 'void',
              label: 'ยกเลิกบิล',
              danger: true,
              onClick: () => handleMoveOutStatusChange(b, 'void'),
            })
          }
          return (
            <Card
              key={b.id}
              size="small"
              className={`border-slate-200 ${b.status === 'void' ? 'opacity-50' : ''}`}
              styles={{ body: { padding: 14 } }}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Text strong className="text-[#1e5a8a]">{b.billNumber}</Text>
                    <Tag color="blue">{b.roomNumber}</Tag>
                    <Tag icon={cfg.icon} color={cfg.color}>{cfg.label}</Tag>
                  </div>
                  <div className="mt-1.5 truncate text-base text-slate-700">
                    {b.tenantName || <span className="text-slate-400">—</span>}
                  </div>
                </div>
                {kebab.length > 0 && (
                  <Dropdown menu={{ items: kebab }} trigger={['click']} placement="bottomRight">
                    <Button type="text" icon={<MoreOutlined />} />
                  </Dropdown>
                )}
              </div>
              <Divider className="!my-3" />
              <dl className="grid grid-cols-[100px_1fr] gap-y-1.5 text-sm">
                <dt className="text-slate-500">ย้ายออก</dt>
                <dd>{formatThaiDate(b.moveOutDate)}</dd>
                <dt className="text-slate-500">เงินประกัน</dt>
                <dd>{thb.format(b.deposit)} ฿</dd>
                {(b.keyDeposit ?? 0) > 0 && (
                  <>
                    <dt className="text-slate-500">มัดจำกุญแจ</dt>
                    <dd>{thb.format(b.keyDeposit)} ฿</dd>
                  </>
                )}
                {(b.extraRefundTotal ?? 0) > 0 && (
                  <>
                    <dt className="text-slate-500">คืนเพิ่มเติม</dt>
                    <dd className="text-emerald-700">+{thb.format(b.extraRefundTotal ?? 0)} ฿</dd>
                  </>
                )}
                {(b.subtotal ?? 0) > 0 && (
                  <>
                    <dt className="text-slate-500">ค่าน้ำ-ไฟ</dt>
                    <dd className="text-amber-700">−{thb.format(b.subtotal ?? 0)} ฿</dd>
                  </>
                )}
                {b.deductionTotal > 0 && (
                  <>
                    <dt className="text-slate-500">หักอื่น ๆ</dt>
                    <dd className="text-amber-700">−{thb.format(b.deductionTotal)} ฿</dd>
                  </>
                )}
                <dt className="text-slate-500">ยอดสุทธิ</dt>
                <dd>
                  {b.dueAmount > 0 ? (
                    <Text strong className="text-red-600">เก็บเพิ่ม +{thb.format(b.dueAmount)} ฿</Text>
                  ) : (
                    <Text strong className="text-emerald-600">คืน {thb.format(b.refundAmount)} ฿</Text>
                  )}
                </dd>
              </dl>
              <div className="mt-3 flex flex-col gap-2">
                <Button
                  block
                  type="primary"
                  icon={<EyeOutlined />}
                  onClick={() => setPreviewMoveOut(b)}
                >
                  ดูบิล
                </Button>
                {b.status === 'pending' && (
                  <Button
                    block
                    icon={<DollarOutlined />}
                    onClick={() => handleMoveOutStatusChange(b, 'paid')}
                    className="!bg-green-600 !border-green-600 !text-white hover:!bg-green-500"
                  >
                    {paidLabel}
                  </Button>
                )}
              </div>
            </Card>
          )
        })}
      </div>
    )
  }

  // ─── Columns ──────────────────────────────────────────────────────────────

  const billColumns: ColumnsType<Bill> = [
    {
      title: 'เลขบิล',
      dataIndex: 'billNumber',
      key: 'billNumber',
      render: (v: string) => <Text strong className="text-[#1e5a8a]">{v}</Text>,
    },
    { title: 'ห้อง', dataIndex: 'roomNumber', width: 90, render: (v: string) => <Tag color="blue">{v}</Tag> },
    {
      title: 'ผู้เช่า',
      dataIndex: 'tenantName',
      ellipsis: true,
      render: (v: string) => v || <Text type="secondary">—</Text>,
    },
    {
      title: 'ประจำเดือน',
      width: 140,
      render: (_: unknown, r: Bill) => `${THAI_MONTHS[r.month]} ${r.year + 543}`,
    },
    {
      title: 'ครบกำหนด',
      width: 150,
      render: (_: unknown, r: Bill) => renderDueDateCell(r),
    },
    {
      title: 'ยอดรวม',
      dataIndex: 'grandTotal',
      width: 130,
      align: 'right',
      render: (v: number, r: Bill) => {
        const overdue = (r.daysOverdue ?? 0) > 0 && r.status === 'pending'
        if (!overdue) return <Text strong>{thb.format(v)} ฿</Text>
        return (
          <div className="flex flex-col items-end leading-tight">
            <Text strong>{thb.format(v)} ฿</Text>
            <span className="text-[11px] text-red-600">
              +{thbNoDec.format(r.penaltyAmount ?? 0)} ปรับ
            </span>
          </div>
        )
      },
    },
    {
      title: 'สถานะ',
      dataIndex: 'status',
      width: 160,
      render: (_: unknown, r: Bill) => (
        <div className="flex flex-col gap-1">
          {renderBillStatusTag(r)}
          {r.status === 'pending' && (r.paidAmount ?? 0) > 0 && (
            <div className="text-[11px] leading-tight text-slate-500">
              ชำระแล้ว {thbNoDec.format(r.paidAmount ?? 0)} ฿
              <br />
              เหลือ {thbNoDec.format(r.residual ?? 0)} ฿
            </div>
          )}
        </div>
      ),
    },
    {
      title: 'จัดการ',
      key: 'actions',
      width: 176,
      fixed: 'right',
      render: (_: unknown, record: Bill) => {
        // Slim column: ดู + (ชำระ when pending) stay as buttons; the rest move
        // into the ⋮ menu so rows don't wrap into a wall of buttons.
        const items: Array<
          | { key: string; label: string; icon?: React.ReactNode; danger?: boolean; onClick: () => void }
          | { type: 'divider' }
        > = []
        if (record.status !== 'void') {
          items.push({ key: 'send-line', icon: <SendOutlined />, label: 'ส่ง LINE', onClick: () => handleSendMonthlyBillToLine(record) })
          items.push({ key: 'edit-due-date', icon: <CalendarOutlined />, label: 'ปรับวันครบกำหนด', onClick: () => openDueDateEditor(record) })
        }
        if (record.status === 'paid') {
          items.push({ key: 'mark-pending', icon: <SyncOutlined />, label: 'เปลี่ยนเป็นค้างชำระ', onClick: () => handleBillStatusChange(record, 'pending') })
        }
        if (record.status === 'pending' && (record.penaltyAmount ?? 0) > 0 && !record.penaltyWaived) {
          items.push({ key: 'waive-penalty', label: 'ยกเว้นค่าปรับล่าช้า', onClick: () => handleWaivePenalty(record) })
        }
        if (record.status !== 'void') {
          items.push({ type: 'divider' })
          items.push({ key: 'void', icon: <CloseCircleOutlined />, label: 'ยกเลิกบิล', danger: true, onClick: () => handleBillStatusChange(record, 'void') })
        }
        return (
          <div className="flex flex-nowrap items-center justify-end gap-1">
            <Button size="small" icon={<EyeOutlined />} onClick={() => setPreviewBill(billToGeneratedBill(record))}>ดู</Button>
            {record.status === 'pending' && (
              <Button
                size="small"
                type="primary"
                icon={<DollarOutlined />}
                onClick={() => handleBillStatusChange(record, 'paid')}
                className="!bg-green-600 !border-green-600 hover:!bg-green-500"
              >
                ชำระ
              </Button>
            )}
            {items.length > 0 && (
              <Dropdown menu={{ items }} trigger={['click']} placement="bottomRight">
                <Button type="text" size="small" icon={<MoreOutlined />} aria-label="ตัวเลือกเพิ่มเติม" />
              </Dropdown>
            )}
          </div>
        )
      },
    },
  ]

  const reservationColumns: ColumnsType<Reservation> = [
    {
      title: 'เลขใบจอง',
      dataIndex: 'reservationNumber',
      render: (v: string) => <Text strong className="text-[#1e5a8a]">{v}</Text>,
    },
    { title: 'ห้อง', dataIndex: 'roomNumber', width: 90, render: (v: string) => <Tag color="blue">{v}</Tag> },
    { title: 'ผู้จอง', dataIndex: 'prospectName', ellipsis: true },
    {
      title: 'วันที่ออก',
      dataIndex: 'reservationDate',
      width: 130,
      render: formatThaiDate,
    },
    {
      title: 'วันที่ย้ายเข้า',
      dataIndex: 'moveInTargetDate',
      width: 130,
      render: formatThaiDate,
    },
    {
      title: 'ยอด',
      dataIndex: 'total',
      width: 110,
      align: 'right',
      render: (v: number) => <Text strong>{thb.format(v)} ฿</Text>,
    },
    {
      title: 'สถานะ',
      dataIndex: 'status',
      width: 130,
      render: (s: ReservationStatus) => {
        const cfg = RESERVATION_STATUS[s]
        return <Tag color={cfg.color}>{cfg.label}</Tag>
      },
    },
    {
      title: 'จัดการ',
      key: 'actions',
      width: 220,
      render: (_: unknown, record: Reservation) => (
        <Space size="small" wrap>
          <Button size="small" icon={<EyeOutlined />} onClick={() => setPreviewReservation(record)}>ดู</Button>
          {record.status === 'pending' && (
            <>
              <Button size="small" danger onClick={() => handleReservationStatus(record, 'forfeited')}>ยึดเงิน</Button>
              <Button size="small" onClick={() => handleReservationStatus(record, 'cancelled')}>คืนเงิน</Button>
            </>
          )}
        </Space>
      ),
    },
  ]

  const moveInColumns: ColumnsType<MoveInBill> = [
    {
      title: 'เลขบิล',
      dataIndex: 'billNumber',
      render: (v: string) => <Text strong className="text-[#1e5a8a]">{v}</Text>,
    },
    { title: 'ห้อง', dataIndex: 'roomNumber', width: 90, render: (v: string) => <Tag color="blue">{v}</Tag> },
    { title: 'ผู้เช่า', dataIndex: 'tenantName', ellipsis: true },
    {
      title: 'วันที่ย้ายเข้า',
      dataIndex: 'moveInDate',
      width: 140,
      render: formatThaiDate,
    },
    {
      title: 'ก่อนหัก',
      dataIndex: 'subtotal',
      width: 110,
      align: 'right',
      render: (v: number) => thb.format(v),
    },
    {
      title: 'หัก',
      dataIndex: 'deductionTotal',
      width: 100,
      align: 'right',
      render: (v: number) => (v > 0 ? <Text className="text-amber-700">−{thb.format(v)}</Text> : '—'),
    },
    {
      title: 'ยอดสุทธิ',
      dataIndex: 'grandTotal',
      width: 120,
      align: 'right',
      render: (v: number) => <Text strong>{thb.format(v)} ฿</Text>,
    },
    {
      title: 'สถานะ',
      dataIndex: 'status',
      width: 130,
      render: (s: BillStatus) => {
        const cfg = BILL_STATUS[s]
        return <Tag icon={cfg.icon} color={cfg.color}>{cfg.label}</Tag>
      },
    },
    {
      title: 'จัดการ',
      key: 'actions',
      width: 176,
      fixed: 'right',
      render: (_: unknown, record: MoveInBill) => {
        const items: Array<
          | { key: string; label: string; icon?: React.ReactNode; danger?: boolean; onClick: () => void }
          | { type: 'divider' }
        > = []
        if (record.status !== 'void') {
          items.push({ key: 'send-line', icon: <SendOutlined />, label: 'ส่ง LINE', onClick: () => handleSendMoveInBillToLine(record) })
          items.push({ type: 'divider' })
          items.push({ key: 'void', icon: <CloseCircleOutlined />, label: 'ยกเลิกบิล', danger: true, onClick: () => handleMoveInStatusChange(record, 'void') })
        }
        return (
          <div className="flex flex-nowrap items-center justify-end gap-1">
            <Button size="small" icon={<EyeOutlined />} onClick={() => setPreviewMoveIn(record)}>ดู</Button>
            {record.status === 'pending' && (
              <Button
                size="small"
                type="primary"
                icon={<DollarOutlined />}
                onClick={() => handleMoveInStatusChange(record, 'paid')}
                className="!bg-green-600 !border-green-600 hover:!bg-green-500"
              >
                ชำระ
              </Button>
            )}
            {items.length > 0 && (
              <Dropdown menu={{ items }} trigger={['click']} placement="bottomRight">
                <Button type="text" size="small" icon={<MoreOutlined />} aria-label="ตัวเลือกเพิ่มเติม" />
              </Dropdown>
            )}
          </div>
        )
      },
    },
  ]

  const moveOutColumns: ColumnsType<MoveOutBill> = [
    {
      title: 'เลขที่บิล',
      dataIndex: 'billNumber',
      render: (v: string) => <Text strong className="text-[#1e5a8a]">{v}</Text>,
    },
    { title: 'ห้อง', dataIndex: 'roomNumber', width: 90, render: (v: string) => <Tag color="blue">{v}</Tag> },
    { title: 'ผู้เช่า', dataIndex: 'tenantName', ellipsis: true },
    {
      title: 'วันที่ย้ายออก',
      dataIndex: 'moveOutDate',
      width: 140,
      render: formatThaiDate,
    },
    {
      title: 'เงินประกัน',
      key: 'deposits',
      width: 110,
      align: 'right',
      render: (_: unknown, r: MoveOutBill) =>
        thb.format(r.deposit + (r.keyDeposit ?? 0) + (r.extraRefundTotal ?? 0)),
    },
    {
      title: 'หัก',
      key: 'charges',
      width: 110,
      align: 'right',
      render: (_: unknown, r: MoveOutBill) => {
        const total = (r.subtotal ?? 0) + r.deductionTotal
        return total > 0 ? <Text className="text-amber-700">−{thb.format(total)}</Text> : '—'
      },
    },
    {
      title: 'ยอดสุทธิ',
      width: 150,
      align: 'right',
      render: (_: unknown, r: MoveOutBill) =>
        r.dueAmount > 0 ? (
          <Text strong className="text-red-600">เก็บเพิ่ม +{thb.format(r.dueAmount)} ฿</Text>
        ) : (
          <Text strong className="text-emerald-600">คืน {thb.format(r.refundAmount)} ฿</Text>
        ),
    },
    {
      title: 'สถานะ',
      dataIndex: 'status',
      width: 130,
      render: (s: BillStatus) => {
        const cfg = MOVE_OUT_STATUS[s]
        return <Tag icon={cfg.icon} color={cfg.color}>{cfg.label}</Tag>
      },
    },
    {
      title: 'จัดการ',
      key: 'actions',
      width: 176,
      fixed: 'right',
      render: (_: unknown, record: MoveOutBill) => {
        const items: Array<
          | { key: string; label: string; icon?: React.ReactNode; danger?: boolean; onClick: () => void }
          | { type: 'divider' }
        > = []
        if (record.status !== 'void' && record.lineUserId) {
          items.push({ key: 'send-line', icon: <SendOutlined />, label: 'ส่ง LINE', onClick: () => handleSendMoveOutBillToLine(record) })
        }
        if (record.status === 'pending') {
          items.push({
            key: 'mark-paid',
            icon: <DollarOutlined />,
            label: record.dueAmount > 0 ? 'บันทึกว่าเก็บเงินแล้ว' : 'บันทึกว่าคืนเงินแล้ว',
            onClick: () => handleMoveOutStatusChange(record, 'paid'),
          })
          items.push({ type: 'divider' })
        }
        if (record.status !== 'void') {
          items.push({ key: 'void', icon: <CloseCircleOutlined />, label: 'ยกเลิกบิล', danger: true, onClick: () => handleMoveOutStatusChange(record, 'void') })
        }
        return (
          <div className="flex flex-nowrap items-center justify-end gap-1">
            <Button size="small" icon={<EyeOutlined />} onClick={() => setPreviewMoveOut(record)}>ดู</Button>
            {items.length > 0 && (
              <Dropdown menu={{ items }} trigger={['click']} placement="bottomRight">
                <Button type="text" size="small" icon={<MoreOutlined />} aria-label="ตัวเลือกเพิ่มเติม" />
              </Dropdown>
            )}
          </div>
        )
      },
    },
  ]

  return (
    <>
      <div className="space-y-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <Space>
            <FileTextOutlined className="text-2xl text-[#1e5a8a]" />
            <Title level={3} className="!mb-0">ประวัติเอกสาร</Title>
          </Space>
          <Button
            type="primary"
            icon={<PlusOutlined />}
            size="large"
            onClick={() => navigate(`/apartments/${apartmentId}/bill-template?tab=generate`)}
            style={{
              background: 'linear-gradient(135deg, #1677ff 0%, #0958d9 100%)',
              boxShadow: '0 4px 14px rgba(22, 119, 255, 0.35)',
              border: 'none',
              fontWeight: 600,
            }}
          >
            สร้างบิลรอบใหม่
          </Button>
        </div>

        <Card className="!rounded-xl !border-slate-200">
          <Input
            allowClear
            prefix={<SearchOutlined className="text-slate-400" />}
            placeholder="ค้นหาห้อง ชื่อผู้เช่า หรือเบอร์โทร"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="!mb-3 max-w-md"
            aria-label="ค้นหาห้อง"
          />
          <Tabs
            activeKey={tab}
            onChange={(k) => setTab(k as typeof tab)}
            items={[
              {
                key: 'reservations',
                label: <span><FormOutlined /> สัญญาจอง ({reservations.length})</span>,
                children: reservationsLoading ? (
                  <div className="flex justify-center py-12"><Spin size="large" /></div>
                ) : searchedReservations.length === 0 ? (
                  // Same friendly empty state on both desktop and mobile.
                  renderReservationCards(searchedReservations)
                ) : isMobile ? (
                  renderReservationCards(searchedReservations)
                ) : (
                  <Table
                    dataSource={searchedReservations}
                    columns={reservationColumns}
                    rowKey="id"
                    pagination={{ pageSize: 20, showSizeChanger: false, showTotal: (t) => `ทั้งหมด ${t} รายการ` }}
                    scroll={{ x: 1040 }}
                  />
                ),
              },
              {
                key: 'moveIn',
                label: <span><LoginOutlined /> บิลแรกเข้า ({moveInBills.length})</span>,
                children: moveInLoading ? (
                  <div className="flex justify-center py-12"><Spin size="large" /></div>
                ) : searchedMoveInBills.length === 0 ? (
                  renderMoveInCards(searchedMoveInBills)
                ) : isMobile ? (
                  renderMoveInCards(searchedMoveInBills)
                ) : (
                  <Table
                    dataSource={searchedMoveInBills}
                    columns={moveInColumns}
                    rowKey="id"
                    pagination={{ pageSize: 20, showSizeChanger: false, showTotal: (t) => `ทั้งหมด ${t} รายการ` }}
                    scroll={{ x: 1040 }}
                    rowClassName={(r) => (r.status === 'void' ? 'opacity-50' : '')}
                  />
                ),
              },
              {
                key: 'moveOut',
                label: <span><LogoutOutlined /> บิลย้ายออก ({moveOutBills.length})</span>,
                children: moveOutLoading ? (
                  <div className="flex justify-center py-12"><Spin size="large" /></div>
                ) : searchedMoveOutBills.length === 0 ? (
                  renderMoveOutCards(searchedMoveOutBills)
                ) : isMobile ? (
                  renderMoveOutCards(searchedMoveOutBills)
                ) : (
                  <Table
                    dataSource={searchedMoveOutBills}
                    columns={moveOutColumns}
                    rowKey="id"
                    pagination={{ pageSize: 20, showSizeChanger: false, showTotal: (t) => `ทั้งหมด ${t} รายการ` }}
                    scroll={{ x: 1040 }}
                    rowClassName={(r) => (r.status === 'void' ? 'opacity-50' : '')}
                  />
                ),
              },
              {
                key: 'monthly',
                label: <span><PrinterOutlined /> บิลรายเดือน ({bills.length})</span>,
                children: (() => {
                  // Counts derived from the year/month-filtered list (so
                  // "X pending" only counts bills the owner is currently
                  // looking at the period of). The bulk-send button uses
                  // these — only fires for currently-visible pending bills.
                  const pendingCount = bills.filter((b) => b.status === 'pending').length
                  const paidCount = bills.filter((b) => b.status === 'paid').length
                  const voidCount = bills.filter((b) => b.status === 'void').length
                  const filteredBills =
                    statusFilter === 'all'
                      ? searchedBills
                      : searchedBills.filter((b) => b.status === statusFilter)
                  return (
                    // Filters live INSIDE the monthly tab so it's obvious
                    // they only affect monthly bills (reservations + move-in
                    // bills aren't period-scoped).
                    <div className="space-y-3">
                      {/* Period filter (year/month) */}
                      <div className="flex flex-wrap items-center gap-2 rounded-lg bg-slate-50 px-3 py-2 text-sm">
                        <Text type="secondary" className="!text-xs">งวด:</Text>
                        <Select
                          value={year}
                          onChange={setYear}
                          options={yearOptions}
                          style={{ width: 140 }}
                          size="small"
                        />
                        <Select
                          value={monthFilter}
                          onChange={(v) => setMonthFilter(v ?? undefined)}
                          options={monthOptions}
                          style={{ width: 140 }}
                          placeholder="ทุกเดือน"
                          allowClear
                          size="small"
                        />
                      </div>

                      {/* Status filter + bulk LINE send. Single row to keep
                          the action close to the count it acts on. */}
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <Segmented<BillStatusFilter>
                          value={statusFilter}
                          onChange={(v) => setStatusFilter(v)}
                          size={isMobile ? 'small' : 'middle'}
                          options={[
                            {
                              label: `ค้างชำระ${pendingCount > 0 ? ` (${pendingCount})` : ''}`,
                              value: 'pending',
                            },
                            {
                              label: `ชำระแล้ว${paidCount > 0 ? ` (${paidCount})` : ''}`,
                              value: 'paid',
                            },
                            {
                              label: `ยกเลิก${voidCount > 0 ? ` (${voidCount})` : ''}`,
                              value: 'void',
                            },
                            { label: 'ทั้งหมด', value: 'all' },
                          ]}
                        />
                        {pendingCount > 0 && (
                          <Button
                            type="primary"
                            icon={<SendOutlined />}
                            onClick={() => {
                              const list = bills
                                .filter((b) => b.status === 'pending')
                                .map(billToGeneratedBill)
                              setBulkSendBills(list)
                            }}
                            className="!bg-[#06c755] !border-[#06c755] hover:!bg-[#05b84d]"
                          >
                            ส่ง LINE ค้างชำระ ({pendingCount})
                          </Button>
                        )}
                      </div>

                    {billsLoading ? (
                      <div className="flex justify-center py-12"><Spin size="large" /></div>
                    ) : filteredBills.length === 0 ? (
                      // Empty state respects the active filter — different
                      // copy for "no pending" vs "no bills at all" so owners
                      // know whether to clear the filter or create a bill.
                      bills.length === 0 ? (
                        renderBillCards(filteredBills)
                      ) : (
                        <Empty
                          description={
                            <span className="text-slate-600">
                              {statusFilter === 'pending'
                                ? '🎉 ไม่มีบิลค้างชำระในช่วงเวลานี้'
                                : statusFilter === 'paid'
                                  ? 'ไม่มีบิลที่ชำระแล้วในช่วงเวลานี้'
                                  : statusFilter === 'void'
                                    ? 'ไม่มีบิลที่ยกเลิกในช่วงเวลานี้'
                                    : 'ไม่มีบิลในช่วงเวลานี้'}
                            </span>
                          }
                          className="!my-8"
                        />
                      )
                    ) : isMobile ? (
                      renderBillCards(filteredBills)
                    ) : (
                      <Table
                        dataSource={filteredBills}
                        columns={billColumns}
                        rowKey="id"
                        pagination={{ pageSize: 20, showSizeChanger: false, showTotal: (t) => `ทั้งหมด ${t} รายการ` }}
                        scroll={{ x: 1040 }}
                        rowClassName={(r) => (r.status === 'void' ? 'opacity-50' : '')}
                      />
                    )}
                    </div>
                  )
                })(),
              },
            ]}
          />
        </Card>
      </div>

      {/* Preview modals */}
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
          <BillPrintView
            bills={[previewBill]}
            onBack={() => setPreviewBill(null)}
            onCreditsChanged={refreshBalance}
          />
        )}
      </Modal>

      {/* Bulk send — render BillPrintView completely off-screen. The
          owner never sees the preview chrome; only the confirm modal
          and progress modal (both portaled to body via AntApp) are
          visible. autoSendAll triggers the capture + push loop on mount.
          The fixed 210mm width matches the design width of .pdf-page so
          inner layout (table columns, padding) renders correctly when
          html2canvas clones it. */}
      {bulkSendBills && (
        <div
          aria-hidden
          style={{
            position: 'fixed',
            left: '-99999px',
            top: 0,
            width: '210mm',
            pointerEvents: 'none',
          }}
        >
          <BillPrintView
            bills={bulkSendBills}
            autoSendAll
            onCreditsChanged={refreshBalance}
            onBack={() => {
              setBulkSendBills(null)
              void fetchBills()
            }}
          />
        </div>
      )}

      <Modal
        open={previewReservation !== null}
        footer={null}
        onCancel={() => setPreviewReservation(null)}
        width="100%"
        className="!m-0 !max-w-full !p-0"
        styles={{ body: { padding: 0, minHeight: '100vh', backgroundColor: '#f1f5f9' } }}
        destroyOnClose
        closeIcon={null}
      >
        {previewReservation && (
          <ReservationPrintView reservations={[previewReservation]} onBack={() => setPreviewReservation(null)} />
        )}
      </Modal>

      <Modal
        open={previewMoveIn !== null}
        footer={null}
        onCancel={() => setPreviewMoveIn(null)}
        width="100%"
        className="!m-0 !max-w-full !p-0"
        styles={{ body: { padding: 0, minHeight: '100vh', backgroundColor: '#f1f5f9' } }}
        destroyOnClose
        closeIcon={null}
      >
        {previewMoveIn && (
          <MoveInBillPrintView bills={[previewMoveIn]} onBack={() => setPreviewMoveIn(null)} />
        )}
      </Modal>

      <Modal
        open={previewMoveOut !== null}
        footer={null}
        onCancel={() => setPreviewMoveOut(null)}
        width="100%"
        className="!m-0 !max-w-full !p-0"
        styles={{ body: { padding: 0, minHeight: '100vh', backgroundColor: '#f1f5f9' } }}
        destroyOnClose
        closeIcon={null}
      >
        {previewMoveOut && (
          <MoveOutBillPrintView bills={[previewMoveOut]} onBack={() => setPreviewMoveOut(null)} />
        )}
      </Modal>

      <SendBillToLineModal
        open={sendingBill !== null}
        apartmentId={apartmentId ?? ''}
        bill={sendingBill}
        onClose={() => setSendingBill(null)}
        onSent={refreshBalance}
      />

      {/* Edit due-date — for admins to push a single bill's due date
          forward (or back, as long as it doesn't predate the period). */}
      <Modal
        open={dueDateEditing !== null}
        title={
          dueDateEditing
            ? `ปรับวันครบกำหนด — ${dueDateEditing.billNumber}`
            : 'ปรับวันครบกำหนด'
        }
        okText="บันทึก"
        cancelText="ยกเลิก"
        onCancel={() => setDueDateEditing(null)}
        onOk={handleSaveDueDate}
        confirmLoading={dueDateSaving}
        okButtonProps={{ disabled: !dueDateDraft }}
        destroyOnClose
      >
        {dueDateEditing && (
          <div className="space-y-3">
            <div className="text-sm text-slate-600">
              ห้อง <Text strong>{dueDateEditing.roomNumber}</Text> · งวด{' '}
              {THAI_MONTHS[dueDateEditing.month]} {dueDateEditing.year + 543}
            </div>
            <DatePicker
              className="!w-full"
              value={dueDateDraft ? dayjs(dueDateDraft) : null}
              onChange={(d) => setDueDateDraft(d ? d.format('YYYY-MM-DD') : '')}
              format="DD/MM/YYYY"
              placeholder="เลือกวันที่ครบกำหนด"
              disabledDate={(d) =>
                d.isBefore(
                  dayjs(`${dueDateEditing.year}-${String(dueDateEditing.month).padStart(2, '0')}-01`),
                  'day',
                )
              }
            />
            <div className="text-xs text-slate-500">
              ค่าปรับ {thbNoDec.format(dueDateEditing.penaltyPerDay ?? 0)} บาท/วัน
              {(dueDateEditing.penaltyEnabled ?? true)
                ? ''
                : ' (ปิดอยู่ — ไม่คิดค่าปรับ)'}
            </div>
          </div>
        )}
      </Modal>
    </>
  )
}
