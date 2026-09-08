import {
  BellFilled,
  BellOutlined,
  DeleteOutlined,
  DownOutlined,
  EditOutlined,
  FileTextOutlined,
  FormOutlined,
  HistoryOutlined,
  HomeOutlined,
  LoginOutlined,
  LogoutOutlined,
  MoreOutlined,
  PlusOutlined,
  PrinterOutlined,
  SearchOutlined,
  ThunderboltOutlined,
  UserOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Alert,
  Badge,
  Button,
  Card,
  Divider,
  Dropdown,
  Empty,
  Grid,
  Input,
  Modal,
  Segmented,
  Skeleton,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import dayjs from 'dayjs'
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
} from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { LineLinkCodeModal } from '../components/LineLinkCodeModal'
import { MoveInBillModal } from '../components/MoveInBillModal'
import { MoveOutBillModal } from '../components/MoveOutBillModal'
import { ReservationModal } from '../components/ReservationModal'
import { ReservationPrintView } from '../components/ReservationPrintView'
import { RoomBulkModal } from '../components/RoomBulkModal'
import { RoomEditModal } from '../components/RoomEditModal'
import { apartments, apartmentRole, type Apartment } from '../lib/apartments'
import { authStorage } from '../lib/authStorage'
import { rooms as roomsApi, type Room } from '../lib/rooms'
import { roomMatchesFilter, type RoomFilter } from '../lib/roomFilters'
import { reservationsApi, type Reservation } from '../lib/reservationTemplate'
import { moveOutRequestsApi } from '../lib/moveOutRequests'
import { lineSettingsApi, type LineSettings } from '../lib/lineSettings'

const { Title, Paragraph } = Typography

const thb = new Intl.NumberFormat('th-TH', {
  style: 'currency',
  currency: 'THB',
  maximumFractionDigits: 0,
})

function formatDate(value?: string | null) {
  if (!value) return '—'
  const d = dayjs(value)
  if (!d.isValid()) return '—'
  // Thai Buddhist calendar (BE = CE + 543)
  return `${d.format('DD/MM')}/${d.year() + 543}`
}

/** A stat card that doubles as a status filter for the list below it, mirroring
 *  the Segmented chips: clicking selects that bucket, and re-clicking the
 *  selected one does nothing (use ทั้งหมด to clear), so the two controls for
 *  the same state never disagree.
 *
 *  AntD's Card only ever renders a div, so button semantics are added by hand —
 *  hence the explicit role/tabIndex and the Enter/Space handler a native
 *  <button> would provide for free. `disabled` drops all of it, for when
 *  there's no list to filter yet. */
function StatCard({
  title,
  value,
  valueStyle,
  prefix,
  active,
  disabled,
  onSelect,
}: {
  title: string
  value: number
  valueStyle?: CSSProperties
  prefix?: ReactNode
  active: boolean
  disabled?: boolean
  onSelect: () => void
}) {
  const interactive = !disabled
  return (
    <Card
      role={interactive ? 'button' : undefined}
      tabIndex={interactive ? 0 : undefined}
      // aria-current, not aria-pressed: selecting an already-selected card is
      // a no-op, so the toggle-button contract ("Enter un-presses it") would be
      // a lie. These are several views of one selection, like nav links.
      aria-current={interactive && active ? 'true' : undefined}
      // Named explicitly: the prefix icons render as role="img" with an English
      // aria-label, which would otherwise land inside this Thai button's name.
      aria-label={interactive ? `${title} ${value}` : undefined}
      onClick={interactive ? onSelect : undefined}
      onKeyDown={
        interactive
          ? (e) => {
              // Space would scroll the page; both keys must act like a click.
              // e.repeat guards against a held key firing a burst of selects.
              if ((e.key === 'Enter' || e.key === ' ') && !e.repeat) {
                e.preventDefault()
                onSelect()
              }
            }
          : undefined
      }
      className={`${interactive ? 'sbh-focus cursor-pointer transition-shadow hover:shadow-md' : ''} ${
        active && interactive
          ? '!border-[#1e5a8a] ring-1 ring-[#1e5a8a]/30'
          : 'border-sky-900/10'
      }`}
    >
      <Statistic title={title} value={value} valueStyle={valueStyle} prefix={prefix} />
    </Card>
  )
}

export function RoomsPage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message, modal } = AntApp.useApp()
  const screens = Grid.useBreakpoint()
  // Below md (~768px): swap the wide table for a vertical card list. Tablets
  // (md and above) keep the desktop table — it's easier to scan many rows.
  const isMobile = screens.md === false

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [items, setItems] = useState<Room[] | null>(null)
  // Free-text filter across room number / tenant / phone / backup code /
  // queued-reservation name. Empty string = show everything.
  const [search, setSearch] = useState('')
  // Which room view is selected (see RoomFilter). Combines with `search`
  // (AND); every count on the stat cards mirrors one of these views.
  // Deep-link support: the overview page's ห้องว่าง card lands here with
  // ?filter=vacant. Read once as initial state — after that the on-page
  // chip owns the value (same pattern as BillHistoryPage's ?status).
  const [searchParams] = useSearchParams()
  const filterParam = searchParams.get('filter')
  const [statusFilter, setStatusFilter] = useState<RoomFilter>(
    filterParam === 'vacant' ||
      filterParam === 'occupied' ||
      filterParam === 'reserved' ||
      filterParam === 'movingOut'
      ? filterParam
      : 'all',
  )
  const [bulkOpen, setBulkOpen] = useState(false)
  // Delete-ALL-rooms is a PLATFORM-ADMIN tool (owner's decision: too
  // destructive for general availability) — hidden unless the signed-in
  // user is on the admin allowlist AND the founding owner. The server
  // enforces both independently.
  const [wipeOpen, setWipeOpen] = useState(false)
  const [wipeConfirm, setWipeConfirm] = useState('')
  const [wiping, setWiping] = useState(false)
  const [editing, setEditing] = useState<Room | null>(null)
  const [creating, setCreating] = useState(false)

  // Active reservations for this apartment, keyed by roomId.
  const [reservationsByRoom, setReservationsByRoom] = useState<Record<string, Reservation>>({})
  const [reservingRoom, setReservingRoom] = useState<Room | null>(null)
  const [movingInRoom, setMovingInRoom] = useState<Room | null>(null)
  const [movingOutRoom, setMovingOutRoom] = useState<Room | null>(null)
  const [previewReservation, setPreviewReservation] = useState<Reservation | null>(null)
  const [lineLinkRoom, setLineLinkRoom] = useState<Room | null>(null)
  // Pending move-out requests count, surfaced as a badge on the menu so
  // owners notice tenant-submitted requests without polling the page.
  const [moveOutPendingCount, setMoveOutPendingCount] = useState(0)
  // LINE bot health for the header status pill. null = not yet loaded /
  // not visible. Fetched lazily; failures keep it null (silent).
  const [lineStatus, setLineStatus] = useState<LineSettings | null>(null)

  const refreshReservations = useCallback(async () => {
    if (!apartmentId) return
    try {
      const active = await reservationsApi.listActive(apartmentId)
      const map: Record<string, Reservation> = {}
      for (const r of active) map[r.roomId] = r
      setReservationsByRoom(map)
    } catch {
      // non-fatal — reservations layer is optional
    }
  }, [apartmentId])

  const refreshMoveOutPending = useCallback(async () => {
    if (!apartmentId) return
    try {
      const list = await moveOutRequestsApi.list(apartmentId, 'pending')
      setMoveOutPendingCount(list.length)
    } catch {
      // non-fatal — feature is optional, badge just won't render
    }
  }, [apartmentId])

  const refreshLineStatus = useCallback(async () => {
    if (!apartmentId) return
    try {
      const s = await lineSettingsApi.fetch(apartmentId)
      setLineStatus(s)
    } catch {
      // non-fatal — apartment may not have settings yet
    }
  }, [apartmentId])

  // Which apartment the current search/status filters belong to. Lets the
  // load effect reset them only when SWITCHING apartments — never on the
  // first load, which may carry a seeded ?filter deep link.
  const filtersForRef = useRef<string | null>(null)

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    Promise.all([apartments.get(apartmentId), roomsApi.list(apartmentId)])
      .then(([ap, list]) => {
        if (!alive) return
        setApartment(ap)
        setItems(list)
        if (filtersForRef.current !== null && filtersForRef.current !== apartmentId) {
          setSearch('')
          setStatusFilter('all')
        }
        filtersForRef.current = apartmentId
        void refreshReservations()
        void refreshMoveOutPending()
        void refreshLineStatus()
      })
      .catch((err: { status?: number; message?: string }) => {
        if (!alive) return
        if (err.status === 404) {
          void message.error('ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง')
          navigate('/apartments', { replace: true })
          return
        }
        setItems([])
        void message.error(err.message ?? 'โหลดข้อมูลห้องไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [apartmentId, message, navigate, refreshReservations, refreshMoveOutPending, refreshLineStatus])

  // Derive a room's lifecycle state. An occupied room can also have an
  // advance reservation queued for when the current tenant moves out.
  type RoomStatus = 'occupied' | 'occupiedQueued' | 'reserved' | 'vacant'
  // Stable across renders (only re-created when reservations change) so it can
  // sit in the filteredItems memo deps without invalidating it every render.
  const statusOf = useCallback(
    (r: Room): RoomStatus => {
      const hasReservation = !!reservationsByRoom[r.id]
      if (r.tenantName.trim() !== '') return hasReservation ? 'occupiedQueued' : 'occupied'
      if (hasReservation) return 'reserved'
      return 'vacant'
    },
    [reservationsByRoom],
  )

  async function handleCancelReservation(room: Room) {
    const res = reservationsByRoom[room.id]
    if (!res) return
    const choice = await new Promise<'refund' | 'forfeit' | null>((resolve) => {
      modal.confirm({
        title: `ยกเลิกใบจอง ${res.reservationNumber}?`,
        content: (
          <div>
            <Paragraph>
              เลือกวิธีจัดการเงินมัดจำ {res.total.toLocaleString()} บาทของผู้จอง
              <strong> {res.prospectName}</strong>:
            </Paragraph>
            <ul className="ml-5 list-disc text-xs">
              <li><strong>คืนเงิน</strong> — ลบรายการรายรับออก</li>
              <li><strong>ยึดเงินประกัน</strong> — เก็บเป็นรายรับ "ค่ามัดจำริบ"</li>
            </ul>
          </div>
        ),
        okText: 'ยึดเงินประกัน',
        cancelText: 'คืนเงิน',
        onOk: () => resolve('forfeit'),
        onCancel: () => resolve('refund'),
        closable: true,
        afterClose: () => resolve(null),
      })
    })
    if (!choice) return
    try {
      await reservationsApi.updateStatus(
        res.id,
        choice === 'forfeit' ? 'forfeited' : 'cancelled',
      )
      void message.success(choice === 'forfeit' ? 'ยึดเงินประกันแล้ว' : 'ยกเลิกและคืนเงินแล้ว')
      void refreshReservations()
    } catch (err: any) {
      void message.error(err?.message ?? 'อัปเดตใบจองไม่สำเร็จ')
    }
  }

  // Search + status filter narrow the rendered rows only; the stats cards
  // above stay scoped to the whole apartment so the totals don't jump around
  // while filtering. The two filters combine (AND).
  const filteredItems = useMemo<Room[]>(() => {
    const list = items ?? []
    const q = search.trim().toLowerCase()
    return list.filter((r) => {
      // Same predicate the stat cards count with, so a card's number always
      // equals the rows it reveals.
      if (!roomMatchesFilter(r, statusFilter, !!reservationsByRoom[r.id])) return false
      if (!q) return true
      const queued = reservationsByRoom[r.id]
      const haystack = [
        r.number,
        r.tenantName,
        r.tenantPhone,
        r.emergencyName,
        r.emergencyPhone,
        r.backupCode,
        queued?.prospectName,
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
      return haystack.includes(q)
    })
  }, [items, search, statusFilter, reservationsByRoom])

  // Counted through the same predicate the list filters with (roomFilters.ts),
  // so the cards overlap honestly: a room occupied with a booking queued
  // behind the sitting tenant is counted under BOTH มีผู้เช่า and จองแล้ว, and
  // any room with a move-out date is counted under ย้ายออก as well.
  const stats = useMemo(() => {
    const list = items ?? []
    const count = (f: RoomFilter) =>
      list.filter((r) => roomMatchesFilter(r, f, !!reservationsByRoom[r.id])).length
    return {
      total: list.length,
      occupied: count('occupied'),
      reserved: count('reserved'),
      vacant: count('vacant'),
      movingOut: count('movingOut'),
    }
  }, [items, reservationsByRoom])

  async function handleDelete(r: Room) {
    try {
      await roomsApi.remove(r.id)
      setItems((prev) => (prev ? prev.filter((x) => x.id !== r.id) : prev))
      void message.success(`ลบห้อง ${r.number} เรียบร้อยแล้ว`)
    } catch (err) {
      const apiErr = err as { message?: string }
      void message.error(apiErr.message ?? 'ลบห้องไม่สำเร็จ')
    }
  }

  // Used from the mobile kebab menu where a Popconfirm-on-button doesn't
  // render cleanly inside an antd Dropdown.
  function confirmDelete(r: Room) {
    modal.confirm({
      title: `ลบห้อง ${r.number}?`,
      content: 'ข้อมูลผู้เช่าจะถูกลบไปพร้อมกัน',
      okText: 'ลบ',
      cancelText: 'ยกเลิก',
      okButtonProps: { danger: true },
      onOk: () => handleDelete(r),
    })
  }

  function handleBulkDone(result: { created: number; duplicates: string[] | null; rooms: Room[] | null }) {
    const duplicates = result.duplicates ?? []
    const rooms = result.rooms ?? []
    setItems(rooms)
    if (result.created > 0) {
      void message.success(`สร้าง ${result.created} ห้องสำเร็จ`)
    }
    if (duplicates.length > 0) {
      modal.info({
        title: 'พบหมายเลขห้องที่ซ้ำ',
        content: (
          <div>
            <Paragraph>หมายเลขต่อไปนี้มีอยู่แล้ว จึงไม่ได้สร้างซ้ำ:</Paragraph>
            <div className="max-h-40 overflow-auto rounded bg-slate-50 p-2 font-mono text-xs">
              {duplicates.join(', ')}
            </div>
          </div>
        ),
      })
    }
  }

  const columns: ColumnsType<Room> = [
    {
      title: 'หมายเลขห้อง',
      dataIndex: 'number',
      key: 'number',
      fixed: 'left',
      sorter: (a, b) => a.number.localeCompare(b.number, 'en', { numeric: true }),
      render: (v: string, record) => {
        const s = statusOf(record)
        return (
          <Space>
            <span className="font-semibold text-slate-800">{v}</span>
            {s === 'occupied' && <Tag color="geekblue">มีผู้เช่า</Tag>}
            {s === 'occupiedQueued' && (
              <>
                <Tag color="geekblue">มีผู้เช่า</Tag>
                <Tag color="purple">📅 จองล่วงหน้า</Tag>
              </>
            )}
            {s === 'reserved' && <Tag color="orange">จองแล้ว</Tag>}
            {s === 'vacant' && <Tag color="default">ว่าง</Tag>}
          </Space>
        )
      },
    },
    {
      title: 'ชื่อผู้เช่า',
      dataIndex: 'tenantName',
      key: 'tenantName',
      render: (v: string, record) => {
        const queued = reservationsByRoom[record.id]
        const queueOverdue = queued
          ? !!record.tenantName.trim() &&
          !!queued.moveInTargetDate &&
          dayjs(queued.moveInTargetDate).isBefore(dayjs(), 'day')
          : false
        return (
          <div className="leading-tight">
            {v ? (
              <div>{v}</div>
            ) : (
              <span className="text-slate-400">—</span>
            )}
            {queued && record.tenantName.trim() !== '' && (
              <div className={queueOverdue ? 'text-xs text-red-600' : 'text-xs text-purple-700'}>
                📅 {queued.prospectName} · เข้า {formatDate(queued.moveInTargetDate)}
                {queueOverdue && <span className="ml-1 font-semibold">(เลยกำหนด)</span>}
              </div>
            )}
          </div>
        )
      },
    },
    {
      title: 'เบอร์ติดต่อ',
      dataIndex: 'tenantPhone',
      key: 'tenantPhone',
      // Emergency contact rides along as a subline instead of its own column —
      // the table already scrolls at this width.
      render: (v: string, r: Room) => (
        <div>
          {v ? <span>{v}</span> : <span className="text-slate-400">—</span>}
          {(r.emergencyName || r.emergencyPhone) && (
            <div className="text-xs text-slate-400">
              ฉุกเฉิน: {[r.emergencyName, r.emergencyPhone].filter(Boolean).join(' ')}
            </div>
          )}
        </div>
      ),
    },
    {
      title: 'วันที่เข้าพัก',
      dataIndex: 'moveInAt',
      key: 'moveInAt',
      render: (v: string | null) => <span>{formatDate(v)}</span>,
    },
    {
      title: 'วันที่ย้ายออก',
      dataIndex: 'moveOutAt',
      key: 'moveOutAt',
      render: (v: string | null) => <span>{formatDate(v)}</span>,
    },
    {
      title: 'คีย์การ์ด',
      dataIndex: 'keyCards',
      key: 'keyCards',
      align: 'right',
      width: 100,
    },
    {
      title: 'ค่าเช่า',
      dataIndex: 'roomPrice',
      key: 'roomPrice',
      align: 'right',
      render: (v: number | undefined) =>
        v != null && v >= 0 ? (
          <span className="font-semibold text-sky-700">{thb.format(v)}</span>
        ) : (
          <span className="text-slate-400 italic">
            {apartment?.monthlyRate ? thb.format(apartment.monthlyRate) : '—'}
          </span>
        ),
    },
    {
      title: 'เงินมัดจำ',
      dataIndex: 'deposit',
      key: 'deposit',
      align: 'right',
      render: (v: number) =>
        v > 0 ? thb.format(v) : <span className="text-slate-400">—</span>,
    },
    {
      title: 'รหัสสำรอง',
      dataIndex: 'backupCode',
      key: 'backupCode',
      render: (v: string) =>
        v ? (
          <code className="rounded bg-slate-100 px-2 py-0.5 text-xs">{v}</code>
        ) : (
          <span className="text-slate-400">—</span>
        ),
    },
    {
      title: 'จัดการ',
      key: 'actions',
      fixed: 'right',
      width: 168,
      render: (_v, record) => {
        const s = statusOf(record)
        // One state-specific primary action stays visible; everything else
        // moves into the ⋮ menu so this column never crowds the data.
        const primary =
          s === 'vacant' ? (
            <Button size="small" type="primary" icon={<FormOutlined />} onClick={() => setReservingRoom(record)}>
              จองห้อง
            </Button>
          ) : s === 'reserved' ? (
            <Button size="small" type="primary" icon={<LoginOutlined />} onClick={() => setMovingInRoom(record)}>
              ออกบิลแรกเข้า
            </Button>
          ) : s === 'occupied' ? (
            <Button size="small" icon={<FormOutlined />} onClick={() => setReservingRoom(record)}>
              จองล่วงหน้า
            </Button>
          ) : (
            <Button
              size="small"
              icon={<FormOutlined />}
              onClick={() => {
                const r = reservationsByRoom[record.id]
                if (r) setPreviewReservation(r)
              }}
            >
              ดูคิวจอง
            </Button>
          )

        const items: Array<
          | { key: string; label: ReactNode; icon?: ReactNode; danger?: boolean; onClick: () => void }
          | { type: 'divider' }
        > = []
        if (s === 'vacant' || s === 'occupied') {
          items.push({
            key: 'move-in-now',
            icon: <LoginOutlined />,
            label: 'ให้เช่าทันที (ออกบิลแรกเข้า)',
            onClick: () => setMovingInRoom(record),
          })
        }
        if (s === 'reserved' || s === 'occupiedQueued') {
          items.push({
            key: 'cancel-reservation',
            label: 'ยกเลิกจอง',
            danger: true,
            onClick: () => handleCancelReservation(record),
          })
        }
        if (s === 'occupied' || s === 'occupiedQueued') {
          items.push({
            key: 'move-out',
            icon: <LogoutOutlined />,
            label: 'ย้ายออก / คืนเงินประกัน',
            danger: true,
            onClick: () => setMovingOutRoom(record),
          })
        }
        items.push({ type: 'divider' })
        items.push({
          key: 'line-link',
          label: <span><span className="mr-2 text-[#06c755]">●</span>เชื่อม LINE</span>,
          onClick: () => setLineLinkRoom(record),
        })
        items.push({
          key: 'edit',
          icon: <EditOutlined />,
          label: 'แก้ไขข้อมูลห้อง',
          onClick: () => setEditing(record),
        })
        items.push({
          key: 'delete',
          icon: <DeleteOutlined />,
          label: 'ลบห้อง',
          danger: true,
          onClick: () => confirmDelete(record),
        })

        return (
          <div className="flex flex-nowrap items-center justify-end gap-1">
            {primary}
            <Dropdown menu={{ items }} trigger={['click']} placement="bottomRight">
              <Button type="text" size="small" icon={<MoreOutlined />} aria-label="ตัวเลือกเพิ่มเติม" />
            </Dropdown>
          </div>
        )
      },
    },
  ]

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <Title level={3} className="!mb-1">
            <HomeOutlined className="mr-2 text-[#1e5a8a]" />
            ห้องพัก
          </Title>
          <div className="flex flex-wrap items-center gap-2">
            <Paragraph className="!mb-0 text-slate-600">
              จัดการรายชื่อห้องและผู้เช่าภายในหอพักของคุณ
            </Paragraph>
            {/* LINE bot health pill — click to navigate to settings.
                  Three states: green (live), amber (configured but
                  disabled), gray (not configured yet). Hidden until the
                  status fetch completes so the layout doesn't flicker. */}
            {lineStatus && (
              <Tag
                color={
                  !lineStatus.hasAccessToken || !lineStatus.hasChannelSecret
                    ? 'default'
                    : lineStatus.enabled
                      ? 'green'
                      : 'gold'
                }
                className="!cursor-pointer !m-0"
                onClick={() => navigate(`/apartments/${apartmentId}/line-settings`)}
                title="คลิกเพื่อไปตั้งค่า LINE"
              >
                <span className="mr-1">●</span>
                LINE:{' '}
                {!lineStatus.hasAccessToken || !lineStatus.hasChannelSecret
                  ? 'ยังไม่ได้ตั้งค่า'
                  : lineStatus.enabled
                    ? 'พร้อมใช้งาน'
                    : 'ตั้งค่าแล้ว (ปิดอยู่)'}
              </Tag>
            )}
          </div>
        </div>
        <Space wrap>
          {/* Tenant requests inbox — prominent bell with red badge when
              there are items to review. Always visible, both desktop and
              mobile, because action items are the highest-priority button. */}
          <Badge
            count={moveOutPendingCount}
            offset={[-4, 4]}
            size={isMobile ? 'small' : 'default'}
          >
            <Button
              icon={moveOutPendingCount > 0 ? <BellFilled /> : <BellOutlined />}
              size={isMobile ? 'middle' : 'large'}
              onClick={() => navigate(`/apartments/${apartmentId}/move-out-requests`)}
              type={moveOutPendingCount > 0 ? 'primary' : 'default'}
              className={
                moveOutPendingCount > 0
                  ? '!bg-amber-500 !border-amber-500 hover:!bg-amber-400 hover:!border-amber-400'
                  : ''
              }
            >
              คำขอผู้เช่า
            </Button>
          </Badge>

          {/* PRIMARY action: create monthly bills. The most frequent
              owner task — promoted with a gradient + glow so it
              dominates the header visually. Desktop only; mobile keeps
              this in the overflow menu to save space. */}
          {!isMobile && (
            <Button
              type="primary"
              icon={<PlusOutlined />}
              size="large"
              onClick={() =>
                navigate(`/apartments/${apartmentId}/bill-template?tab=generate`)
              }
              style={{
                background: 'linear-gradient(135deg, #1677ff 0%, #0958d9 100%)',
                boxShadow: '0 4px 14px rgba(22, 119, 255, 0.35)',
                border: 'none',
                fontWeight: 600,
              }}
            >
              สร้างบิล
            </Button>
          )}

          {/* Mobile: collapse everything else into a single overflow menu
              so the header doesn't wrap to 3 rows. Desktop keeps them
              visible since horizontal space allows it. */}
          {isMobile ? (
            <>
              {/* Mobile: primary CTA stays out as its own button
                  (smaller size) so the main action is one tap. */}
              <Button
                type="primary"
                icon={<PlusOutlined />}
                size="middle"
                onClick={() =>
                  navigate(`/apartments/${apartmentId}/bill-template?tab=generate`)
                }
                style={{
                  background: 'linear-gradient(135deg, #1677ff 0%, #0958d9 100%)',
                  boxShadow: '0 3px 10px rgba(22, 119, 255, 0.35)',
                  border: 'none',
                  fontWeight: 600,
                }}
              >
                สร้างบิล
              </Button>
              <Dropdown
                menu={{
                  items: [
                    {
                      key: 'history',
                      icon: <HistoryOutlined />,
                      label: 'ประวัติเอกสาร',
                      onClick: () => navigate(`/apartments/${apartmentId}/bills`),
                    },
                    { type: 'divider' },
                    {
                      key: 'add-single',
                      icon: <PlusOutlined />,
                      label: 'เพิ่มห้องเดี่ยว',
                      onClick: () => setCreating(true),
                    },
                    {
                      key: 'add-bulk',
                      icon: <ThunderboltOutlined />,
                      label: 'เพิ่มหลายห้องพร้อมกัน',
                      onClick: () => setBulkOpen(true),
                    },
                    ...(authStorage.getUser()?.isAdmin && apartmentRole.isOwnerOrCoOwner(apartment)
                      ? [
                          { type: 'divider' as const },
                          {
                            key: 'delete-all',
                            icon: <DeleteOutlined />,
                            danger: true,
                            label: 'ลบห้องทั้งหมด…',
                            onClick: () => { setWipeConfirm(''); setWipeOpen(true) },
                          },
                        ]
                      : []),
                    { type: 'divider' },
                    {
                      key: 'reservation',
                      icon: <FormOutlined />,
                      label: 'ตั้งค่าใบจอง',
                      onClick: () => navigate(`/apartments/${apartmentId}/reservation-template`),
                    },
                    {
                      key: 'move-in',
                      icon: <LoginOutlined />,
                      label: 'ตั้งค่าบิลแรกเข้า',
                      onClick: () => navigate(`/apartments/${apartmentId}/move-in-template`),
                    },
                    {
                      key: 'monthly',
                      icon: <PrinterOutlined />,
                      label: 'ตั้งค่าบิลรายเดือน',
                      onClick: () => navigate(`/apartments/${apartmentId}/bill-template`),
                    },
                    { type: 'divider' },
                    {
                      key: 'line-settings',
                      label: <span><span className="mr-1 text-[#06c755]">●</span>ตั้งค่า LINE</span>,
                      onClick: () => navigate(`/apartments/${apartmentId}/line-settings`),
                    },
                    {
                      key: 'line-users',
                      label: <span><span className="mr-1 text-[#06c755]">●</span>ผู้ใช้ LINE</span>,
                      onClick: () => navigate(`/apartments/${apartmentId}/line-users`),
                    },
                  ],
                }}
                trigger={['click']}
              >
                <Button icon={<MoreOutlined />} size="middle" />
              </Dropdown>
            </>
          ) : (
            <>
              {/* Secondary: bill history. Frequent lookup action. */}
              <Button
                icon={<HistoryOutlined />}
                size="large"
                onClick={() => navigate(`/apartments/${apartmentId}/bills`)}
              >
                ประวัติเอกสาร
              </Button>

              {/* Room management — single + bulk add unified under one
                  dropdown. Most owners use this rarely (setup phase),
                  so de-emphasised relative to สร้างบิล. */}
              <Dropdown
                trigger={['click']}
                menu={{
                  items: [
                    {
                      key: 'single',
                      icon: <PlusOutlined />,
                      label: 'เพิ่มห้องเดี่ยว',
                      onClick: () => setCreating(true),
                    },
                    {
                      key: 'bulk',
                      icon: <ThunderboltOutlined />,
                      label: 'เพิ่มหลายห้องพร้อมกัน',
                      onClick: () => setBulkOpen(true),
                    },
                    ...(authStorage.getUser()?.isAdmin && apartmentRole.isOwnerOrCoOwner(apartment)
                      ? [
                          { type: 'divider' as const },
                          {
                            key: 'delete-all',
                            icon: <DeleteOutlined />,
                            danger: true,
                            label: 'ลบห้องทั้งหมด…',
                            onClick: () => { setWipeConfirm(''); setWipeOpen(true) },
                          },
                        ]
                      : []),
                  ],
                }}
              >
                <Button icon={<PlusOutlined />} size="large">
                  เพิ่มห้อง <DownOutlined />
                </Button>
              </Dropdown>

              {/* Config dropdown — templates + LINE. Owners rarely touch
                  these after setup. */}
              <Dropdown
                menu={{
                  items: [
                    {
                      key: 'reservation',
                      icon: <FormOutlined />,
                      label: 'ตั้งค่าใบจอง',
                      onClick: () => navigate(`/apartments/${apartmentId}/reservation-template`),
                    },
                    {
                      key: 'move-in',
                      icon: <LoginOutlined />,
                      label: 'ตั้งค่าบิลแรกเข้า',
                      onClick: () => navigate(`/apartments/${apartmentId}/move-in-template`),
                    },
                    {
                      key: 'monthly',
                      icon: <PrinterOutlined />,
                      label: 'ตั้งค่าบิลรายเดือน',
                      onClick: () => navigate(`/apartments/${apartmentId}/bill-template`),
                    },
                    { type: 'divider' },
                    {
                      key: 'line-settings',
                      label: <span><span className="mr-1 text-[#06c755]">●</span>ตั้งค่า LINE</span>,
                      onClick: () => navigate(`/apartments/${apartmentId}/line-settings`),
                    },
                    {
                      key: 'line-users',
                      label: <span><span className="mr-1 text-[#06c755]">●</span>ผู้ใช้ LINE</span>,
                      onClick: () => navigate(`/apartments/${apartmentId}/line-users`),
                    },
                  ],
                }}
              >
                <Button icon={<FileTextOutlined />} size="large">
                  ตั้งค่าบิล/LINE <DownOutlined />
                </Button>
              </Dropdown>
            </>
          )}
        </Space>
      </div>

      {/* The cards are the big-target twin of the Segmented chips below: each
          one selects its view. Inert until there are rooms to filter. A CSS
          grid rather than antd's 24-column Row, because five equal columns
          don't divide into 24. */}
      <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 xl:grid-cols-5">
        <StatCard
          title="ห้องทั้งหมด"
          value={stats.total}
          prefix={<HomeOutlined className="text-[#1e5a8a]" />}
          active={statusFilter === 'all'}
          disabled={!items || items.length === 0}
          onSelect={() => setStatusFilter('all')}
        />
        <StatCard
          title="มีผู้เช่า"
          value={stats.occupied}
          valueStyle={{ color: '#0f766e' }}
          prefix={<UserOutlined />}
          active={statusFilter === 'occupied'}
          disabled={!items || items.length === 0}
          onSelect={() => setStatusFilter('occupied')}
        />
        <StatCard
          title="จองแล้ว"
          value={stats.reserved}
          valueStyle={{ color: '#d97706' }}
          prefix={<FormOutlined />}
          active={statusFilter === 'reserved'}
          disabled={!items || items.length === 0}
          onSelect={() => setStatusFilter('reserved')}
        />
        <StatCard
          title="ย้ายออก"
          value={stats.movingOut}
          valueStyle={{ color: '#be123c' }}
          prefix={<LogoutOutlined />}
          active={statusFilter === 'movingOut'}
          disabled={!items || items.length === 0}
          onSelect={() => setStatusFilter('movingOut')}
        />
        <StatCard
          title="ห้องว่าง"
          value={stats.vacant}
          valueStyle={{ color: '#b45309' }}
          prefix={<Badge status="warning" />}
          active={statusFilter === 'vacant'}
          disabled={!items || items.length === 0}
          onSelect={() => setStatusFilter('vacant')}
        />
      </div>

      {items === null ? (
        <Card className="border-sky-900/10">
          <Skeleton active paragraph={{ rows: 6 }} />
        </Card>
      ) : items.length === 0 ? (
        <Card className="border-sky-900/10">
          <Empty description="ยังไม่มีห้องพักในหอพักนี้">
            <Space>
              <Button icon={<PlusOutlined />} onClick={() => setCreating(true)}>
                เพิ่มห้องเดี่ยว
              </Button>
              <Button
                type="primary"
                icon={<ThunderboltOutlined />}
                onClick={() => setBulkOpen(true)}
              >
                สร้างหลายห้องพร้อมกัน
              </Button>
            </Space>
          </Empty>
          <Alert
            className="mt-4"
            type="info"
            showIcon
            message="ใช้ 'สร้างหลายห้อง' เพื่อสร้างห้องจากรูปแบบเช่น 101-110, 201-210 หรือ A01-A20 ได้ทีเดียว"
          />
        </Card>
      ) : (
        <div className="space-y-4">
          <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
            <Input
              allowClear
              size={isMobile ? 'middle' : 'large'}
              prefix={<SearchOutlined className="text-slate-400" />}
              placeholder="ค้นหาห้อง ชื่อผู้เช่า หรือเบอร์โทร"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="lg:max-w-md"
              aria-label="ค้นหาห้อง"
            />
            {/* Status filter. overflow-x-auto keeps it from widening the page
                on narrow screens if the labels don't all fit. */}
            <div className="max-w-full overflow-x-auto">
              <Segmented
                size={isMobile ? 'small' : 'middle'}
                value={statusFilter}
                onChange={(v) => setStatusFilter(v as typeof statusFilter)}
                options={[
                  { label: `ทั้งหมด ${stats.total}`, value: 'all' },
                  { label: `ว่าง ${stats.vacant}`, value: 'vacant' },
                  { label: `มีผู้เช่า ${stats.occupied}`, value: 'occupied' },
                  { label: `จองแล้ว ${stats.reserved}`, value: 'reserved' },
                  { label: `ย้ายออก ${stats.movingOut}`, value: 'movingOut' },
                ]}
              />
            </div>
          </div>
          {(search.trim() !== '' || statusFilter !== 'all') && (
            <div className="text-sm text-slate-500">
              พบ {filteredItems.length} จาก {items.length} ห้อง
            </div>
          )}

          {filteredItems.length === 0 ? (
            <Card className="border-sky-900/10">
              <Empty
                description={
                  search.trim() !== ''
                    ? `ไม่พบห้องที่ตรงกับ "${search.trim()}"`
                    : 'ไม่พบห้องในสถานะที่เลือก'
                }
              >
                <Button
                  onClick={() => {
                    setSearch('')
                    setStatusFilter('all')
                  }}
                >
                  ล้างตัวกรอง
                </Button>
              </Empty>
            </Card>
          ) : isMobile ? (
            <div className="space-y-3">
              {filteredItems.map((record) => {
                const s = statusOf(record)
                const queued = reservationsByRoom[record.id]
                const queueOverdue = !!(
                  queued &&
                  record.tenantName.trim() !== '' &&
                  queued.moveInTargetDate &&
                  dayjs(queued.moveInTargetDate).isBefore(dayjs(), 'day')
                )

                // Kebab menu items: state-dependent danger actions first, then
                // always-present link/edit/delete.
                const kebabItems: Array<
                  | { key: string; label: ReactNode; danger?: boolean; onClick: () => void }
                  | { type: 'divider' }
                > = []
                if (s === 'reserved' || s === 'occupiedQueued') {
                  kebabItems.push({
                    key: 'cancel-reservation',
                    label: 'ยกเลิกจอง',
                    danger: true,
                    onClick: () => handleCancelReservation(record),
                  })
                  kebabItems.push({ type: 'divider' })
                }
                if (s === 'occupied') {
                  kebabItems.push({
                    key: 'move-in-now',
                    label: 'ให้เช่าทันที (ออกบิลแรกเข้า)',
                    onClick: () => setMovingInRoom(record),
                  })
                  kebabItems.push({ type: 'divider' })
                }
                if (s === 'occupied' || s === 'occupiedQueued') {
                  kebabItems.push({
                    key: 'move-out',
                    label: 'ย้ายออก / คืนเงินประกัน',
                    danger: true,
                    onClick: () => setMovingOutRoom(record),
                  })
                  kebabItems.push({ type: 'divider' })
                }
                kebabItems.push({
                  key: 'line-link',
                  label: <span><span className="mr-2 text-[#06c755]">●</span>เชื่อม LINE</span>,
                  onClick: () => setLineLinkRoom(record),
                })
                kebabItems.push({
                  key: 'edit',
                  label: 'แก้ไขข้อมูลห้อง',
                  onClick: () => setEditing(record),
                })
                kebabItems.push({
                  key: 'delete',
                  label: 'ลบห้อง',
                  danger: true,
                  onClick: () => confirmDelete(record),
                })

                return (
                  <Card
                    key={record.id}
                    size="small"
                    className="border-sky-900/10"
                    styles={{ body: { padding: 14 } }}
                  >
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="text-lg font-bold text-slate-800">
                            {record.number}
                          </span>
                          {s === 'occupied' && <Tag color="geekblue">มีผู้เช่า</Tag>}
                          {s === 'occupiedQueued' && (
                            <>
                              <Tag color="geekblue">มีผู้เช่า</Tag>
                              <Tag color="purple">📅 จองล่วงหน้า</Tag>
                            </>
                          )}
                          {s === 'reserved' && <Tag color="orange">จองแล้ว</Tag>}
                          {s === 'vacant' && <Tag color="default">ว่าง</Tag>}
                        </div>
                        {record.tenantName && (
                          <div className="mt-1.5 truncate text-base text-slate-700">
                            {record.tenantName}
                          </div>
                        )}
                        {record.tenantPhone && (
                          <a
                            href={`tel:${record.tenantPhone}`}
                            className="text-sm text-slate-500"
                          >
                            📞 {record.tenantPhone}
                          </a>
                        )}
                      </div>
                      <Dropdown
                        menu={{ items: kebabItems }}
                        trigger={['click']}
                        placement="bottomRight"
                      >
                        <Button type="text" icon={<MoreOutlined />} />
                      </Dropdown>
                    </div>

                    {queued && record.tenantName.trim() !== '' && (
                      <div
                        className={`mt-2 rounded px-2 py-1.5 text-xs ${queueOverdue
                          ? 'bg-red-50 text-red-700'
                          : 'bg-purple-50 text-purple-700'
                          }`}
                      >
                        📅 คิวต่อไป: <strong>{queued.prospectName}</strong>
                        {queued.moveInTargetDate && (
                          <> · เข้า {formatDate(queued.moveInTargetDate)}</>
                        )}
                        {queueOverdue && (
                          <span className="ml-1 font-semibold">(เลยกำหนด)</span>
                        )}
                      </div>
                    )}

                    <Divider className="!my-3" />

                    <dl className="grid grid-cols-[88px_1fr] gap-y-1.5 text-sm">
                      <dt className="text-slate-500">เข้าพัก</dt>
                      <dd>{formatDate(record.moveInAt)}</dd>
                      <dt className="text-slate-500">ย้ายออก</dt>
                      <dd>{formatDate(record.moveOutAt)}</dd>
                      <dt className="text-slate-500">ค่าเช่า</dt>
                      <dd>
                        {record.roomPrice != null && record.roomPrice >= 0 ? (
                          <span className="font-semibold text-sky-700">
                            {thb.format(record.roomPrice)}
                          </span>
                        ) : (
                          <span className="text-slate-400 italic">
                            {apartment?.monthlyRate
                              ? thb.format(apartment.monthlyRate)
                              : '—'}
                          </span>
                        )}
                      </dd>
                      <dt className="text-slate-500">มัดจำ</dt>
                      <dd>
                        {record.deposit > 0 ? (
                          thb.format(record.deposit)
                        ) : (
                          <span className="text-slate-400">—</span>
                        )}
                      </dd>
                      <dt className="text-slate-500">คีย์การ์ด</dt>
                      <dd>{record.keyCards}</dd>
                      {(record.emergencyName || record.emergencyPhone) && (
                        <>
                          <dt className="text-slate-500">ฉุกเฉิน</dt>
                          <dd>
                            {record.emergencyName}
                            {record.emergencyName && record.emergencyPhone && ' · '}
                            {record.emergencyPhone && (
                              <a href={`tel:${record.emergencyPhone}`}>
                                📞 {record.emergencyPhone}
                              </a>
                            )}
                          </dd>
                        </>
                      )}
                      {record.backupCode && (
                        <>
                          <dt className="text-slate-500">รหัสสำรอง</dt>
                          <dd>
                            <code className="rounded bg-slate-100 px-2 py-0.5 text-xs">
                              {record.backupCode}
                            </code>
                          </dd>
                        </>
                      )}
                    </dl>

                    <div className="mt-3 flex flex-col gap-2">
                      {s === 'vacant' && (
                        <>
                          <Button
                            block
                            type="primary"
                            icon={<FormOutlined />}
                            onClick={() => setReservingRoom(record)}
                          >
                            จองห้อง
                          </Button>
                          <Button
                            block
                            icon={<LoginOutlined />}
                            onClick={() => setMovingInRoom(record)}
                          >
                            ให้เช่าทันที
                          </Button>
                        </>
                      )}
                      {s === 'reserved' && (
                        <Button
                          block
                          type="primary"
                          icon={<LoginOutlined />}
                          onClick={() => setMovingInRoom(record)}
                        >
                          ออกบิลแรกเข้า
                        </Button>
                      )}
                      {s === 'occupied' && (
                        <Button
                          block
                          icon={<FormOutlined />}
                          onClick={() => setReservingRoom(record)}
                        >
                          จองล่วงหน้า
                        </Button>
                      )}
                      {s === 'occupiedQueued' && (
                        <Button
                          block
                          icon={<FormOutlined />}
                          onClick={() => {
                            const r = reservationsByRoom[record.id]
                            if (r) setPreviewReservation(r)
                          }}
                        >
                          ดูคิวจอง
                        </Button>
                      )}
                    </div>
                  </Card>
                )
              })}
            </div>
          ) : (
            <Card className="border-sky-900/10">
              <Table<Room>
                dataSource={filteredItems}
                columns={columns}
                rowKey="id"
                size="middle"
                pagination={{
                  defaultPageSize: 20,
                  showSizeChanger: true,
                  pageSizeOptions: [10, 20, 50, 100],
                  showTotal: (total) => `ทั้งหมด ${total} ห้อง`,
                }}
                scroll={{ x: 1040 }}
              />
            </Card>
          )}
        </div>
      )}

      {/* Delete ALL rooms — the most destructive action on this page.
          Server re-verifies both gates (owner role + exact name), this
          modal just makes the human confirm knowingly. */}
      <Modal
        open={wipeOpen}
        onCancel={() => setWipeOpen(false)}
        title={<span className="text-rose-600">ลบห้องทั้งหมดของ {apartment?.name}</span>}
        okText={`ลบทั้งหมด ${items?.length ?? 0} ห้อง`}
        okButtonProps={{ danger: true, disabled: wipeConfirm.trim() !== (apartment?.name ?? '').trim(), loading: wiping }}
        cancelText="ยกเลิก"
        onOk={async () => {
          if (!apartment) return
          setWiping(true)
          try {
            const res = await roomsApi.removeAll(apartmentId, wipeConfirm.trim())
            setWipeOpen(false)
            void message.success(`ลบห้องทั้งหมดแล้ว (${res.deletedRooms} ห้อง)`)
            const [ap, list] = await Promise.all([apartments.get(apartmentId), roomsApi.list(apartmentId)])
            setApartment(ap)
            setItems(list)
          } catch (err) {
            const e = err as { code?: string; message?: string }
            void message.error(
              e.code === 'forbidden'
                ? 'เฉพาะเจ้าของหอเท่านั้นที่ลบห้องทั้งหมดได้'
                : e.code === 'confirm_mismatch'
                  ? 'พิมพ์ชื่อหอพักไม่ตรง — ยังไม่ได้ลบ'
                  : (e.message ?? 'ลบห้องไม่สำเร็จ'),
            )
          } finally {
            setWiping(false)
          }
        }}
      >
        <div className="space-y-3 text-sm">
          <Alert
            type="error"
            showIcon
            message="การลบนี้ย้อนกลับไม่ได้"
            description={
              <ul className="mb-0 list-disc pl-5">
                <li>ห้องทั้งหมด {items?.length ?? 0} ห้อง รวมข้อมูลผู้เช่าในห้อง จะถูกลบ</li>
                <li>การเชื่อม LINE ของผู้เช่าและรหัสเชื่อม 6 หลักจะถูกลบ — ผู้เช่าจะคุยกับบอทไม่ได้จนกว่าจะเชื่อมใหม่</li>
                <li>บิล การเงิน และประวัติมิเตอร์ <b>ไม่ถูกลบ</b> (เก็บเป็นประวัติ)</li>
              </ul>
            }
          />
          <div>
            พิมพ์ชื่อหอพักให้ตรงทุกตัวอักษรเพื่อยืนยัน: <b>{apartment?.name}</b>
          </div>
          <Input
            value={wipeConfirm}
            onChange={(e) => setWipeConfirm(e.target.value)}
            placeholder={apartment?.name}
            status={wipeConfirm && wipeConfirm.trim() !== (apartment?.name ?? '').trim() ? 'error' : undefined}
          />
        </div>
      </Modal>

      <RoomBulkModal
        open={bulkOpen}
        apartmentId={apartmentId}
        onClose={() => setBulkOpen(false)}
        onCreated={handleBulkDone}
      />

      <RoomEditModal
        open={creating || editing !== null}
        apartmentId={apartmentId}
        room={editing}
        mode={editing ? 'edit' : 'create'}
        onClose={() => {
          setEditing(null)
          setCreating(false)
        }}
        onSaved={(r, mode) => {
          setItems((prev) => {
            if (!prev) return prev
            if (mode === 'create') return [...prev, r].sort((a, b) => a.number.localeCompare(b.number, 'en', { numeric: true }))
            return prev.map((x) => (x.id === r.id ? r : x))
          })
        }}
      />

      <ReservationModal
        open={reservingRoom !== null}
        apartmentId={apartmentId}
        room={reservingRoom}
        onClose={() => setReservingRoom(null)}
        onIssued={() => {
          void refreshReservations()
        }}
      />

      <MoveInBillModal
        open={movingInRoom !== null}
        apartmentId={apartmentId}
        room={movingInRoom}
        reservation={movingInRoom ? reservationsByRoom[movingInRoom.id] ?? null : null}
        onClose={() => setMovingInRoom(null)}
        onIssued={() => {
          // Move-in bill flips reservation → converted and stamps the room as
          // occupied; refetch both to reflect that.
          void refreshReservations()
          if (apartmentId) {
            void roomsApi.list(apartmentId).then(setItems).catch(() => undefined)
          }
        }}
      />

      <MoveOutBillModal
        open={movingOutRoom !== null}
        apartmentId={apartmentId}
        room={movingOutRoom}
        onClose={() => setMovingOutRoom(null)}
        onIssued={() => {
          // Move-out bill vacates the room server-side (clears tenant data,
          // unlinks LINE); refetch both to reflect that.
          void refreshReservations()
          if (apartmentId) {
            void roomsApi.list(apartmentId).then(setItems).catch(() => undefined)
          }
        }}
      />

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
          <ReservationPrintView
            reservations={[previewReservation]}
            onBack={() => setPreviewReservation(null)}
          />
        )}
      </Modal>

      <LineLinkCodeModal
        open={lineLinkRoom !== null}
        apartmentId={apartmentId}
        room={lineLinkRoom}
        onClose={() => setLineLinkRoom(null)}
      />
    </div>
  )
}
