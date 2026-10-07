import {
  ArrowRightOutlined,
  CalendarOutlined,
  CloseOutlined,
  InboxOutlined,
  LogoutOutlined,
  SafetyOutlined,
  SearchOutlined,
  ToolOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Empty,
  Input,
  Modal,
  Segmented,
  Skeleton,
  Tabs,
  Tag,
  Typography,
} from 'antd'
import dayjs from 'dayjs'
import { useEffect, useRef, useState } from 'react'
import { useApartmentCtx } from '../lib/layoutCtx'
import {
  dueDateRequestsApi,
  type DueDateChangeRequest,
  type DueDateStatusFilter,
} from '../lib/dueDateRequests'
import { moveOutRequestsApi } from '../lib/moveOutRequests'
import { maintenanceRequestsApi } from '../lib/maintenanceRequests'
import { matchesRoomSearch } from '../lib/roomSearch'
import { MoveOutRequestsPage } from './MoveOutRequestsPage'
import { MaintenanceRequestsView } from './MaintenanceRequestsView'

const { Title, Paragraph } = Typography

const MONTH_TH = [
  'ม.ค.', 'ก.พ.', 'มี.ค.', 'เม.ย.', 'พ.ค.', 'มิ.ย.',
  'ก.ค.', 'ส.ค.', 'ก.ย.', 'ต.ค.', 'พ.ย.', 'ธ.ค.',
]

function thaiDate(iso: string): string {
  const d = dayjs(iso)
  return d.isValid() ? d.format('D MMM BB') : iso
}

const DD_STATUS: Record<DueDateChangeRequest['status'], { label: string; color: string }> = {
  pending: { label: 'รออนุมัติ', color: 'gold' },
  approved: { label: 'อนุมัติแล้ว', color: 'green' },
  rejected: { label: 'ปฏิเสธ', color: 'red' },
  cancelled: { label: 'ยกเลิก', color: 'default' },
}

/** The "เลื่อนวันชำระ" tab — owner approves/rejects tenant due-date requests. */
function DueDateRequestsView() {
  const { message } = AntApp.useApp()
  const { apartment } = useApartmentCtx()
  const apartmentId = apartment?.id ?? ''

  const [filter, setFilter] = useState<DueDateStatusFilter>('pending')
  const [search, setSearch] = useState('')
  const [reloadKey, setReloadKey] = useState(0)
  const [data, setData] = useState<{ key: string; items: DueDateChangeRequest[] } | null>(null)
  const [busy, setBusy] = useState(false)
  const [rejecting, setRejecting] = useState<DueDateChangeRequest | null>(null)
  const [rejectNote, setRejectNote] = useState('')

  const loadKey = `${apartmentId}:${filter}:${reloadKey}`
  useEffect(() => {
    if (!apartmentId) return
    const key = `${apartmentId}:${filter}:${reloadKey}`
    let alive = true
    dueDateRequestsApi
      .list(apartmentId, filter)
      .then((list) => alive && setData({ key, items: list }))
      .catch(() => {
        if (!alive) return
        setData({ key, items: [] })
        void message.error('โหลดคำขอเลื่อนวันชำระไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [apartmentId, filter, reloadKey, message])

  const loading = !data || data.key !== loadKey
  const items = loading ? null : data.items
  const pendingCount = filter === 'pending' ? items?.length ?? 0 : 0
  const filtered =
    items?.filter((req) =>
      matchesRoomSearch(search, req.roomNumber, req.tenantName, req.tenantPhone),
    ) ?? null

  function approve(req: DueDateChangeRequest) {
    Modal.confirm({
      title: 'อนุมัติเลื่อนวันชำระ?',
      content: `บิลเดือน ${MONTH_TH[req.billMonth - 1] ?? req.billMonth} ${req.billYear + 543} จะเลื่อนวันครบกำหนดเป็น ${thaiDate(req.requestedDate)} และไม่คิดค่าปรับถึงวันนั้น`,
      okText: 'อนุมัติ & เลื่อนวันครบกำหนด',
      cancelText: 'ยกเลิก',
      onOk: async () => {
        try {
          await dueDateRequestsApi.decide(req.id, 'approved')
          void message.success('อนุมัติและเลื่อนวันครบกำหนดเรียบร้อยแล้ว')
          setReloadKey((k) => k + 1)
        } catch (err) {
          void message.error((err as { message?: string }).message ?? 'อนุมัติไม่สำเร็จ')
          throw err
        }
      },
    })
  }

  async function confirmReject() {
    if (!rejecting) return
    setBusy(true)
    try {
      await dueDateRequestsApi.decide(rejecting.id, 'rejected', rejectNote.trim())
      void message.success('ปฏิเสธคำขอเรียบร้อยแล้ว')
      setRejecting(null)
      setRejectNote('')
      setReloadKey((k) => k + 1)
    } catch (err) {
      void message.error((err as { message?: string }).message ?? 'ปฏิเสธไม่สำเร็จ')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <Segmented<DueDateStatusFilter>
          value={filter}
          onChange={(v) => setFilter(v)}
          options={[
            { label: `รออนุมัติ${pendingCount ? ` (${pendingCount})` : ''}`, value: 'pending' },
            { label: 'อนุมัติแล้ว', value: 'approved' },
            { label: 'ปฏิเสธ', value: 'rejected' },
            { label: 'ทั้งหมด', value: 'all' },
          ]}
        />
        <Input
          allowClear
          prefix={<SearchOutlined className="text-slate-400" />}
          placeholder="ค้นหาห้อง ชื่อผู้เช่า หรือเบอร์โทร"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          className="max-w-md"
          aria-label="ค้นหาห้อง"
        />
      </div>

      {filtered === null ? (
        <Card className="border-slate-200">
          <Skeleton active paragraph={{ rows: 3 }} />
        </Card>
      ) : filtered.length === 0 ? (
        <Card className="border-slate-200">
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={
              search.trim()
                ? 'ไม่พบรายการที่ตรงกับคำค้นหา'
                : filter === 'pending'
                  ? 'ไม่มีคำขอเลื่อนวันชำระที่รออนุมัติ'
                  : 'ไม่มีรายการ'
            }
          />
        </Card>
      ) : (
        <div className="space-y-4">
          {filtered.map((req) => {
            const meta = DD_STATUS[req.status]
            return (
              <Card key={req.id} className="border-slate-200 shadow-sm" styles={{ body: { padding: 16 } }}>
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div>
                    <div className="font-medium text-slate-800">
                      ห้อง {req.roomNumber} · {req.tenantName || 'ไม่ทราบชื่อ'}
                    </div>
                    <div className="text-xs text-slate-400">
                      บิลเดือน{MONTH_TH[req.billMonth - 1] ?? req.billMonth} {req.billYear + 543} · ผ่าน LINE AI
                    </div>
                  </div>
                  <Tag color={meta.color} className="!m-0">
                    {meta.label}
                  </Tag>
                </div>

                <div className="mt-3 flex flex-wrap items-center gap-3 rounded-xl bg-slate-50 px-3 py-2.5">
                  <div className="text-center">
                    <div className="text-[10px] text-slate-400">ครบกำหนดเดิม</div>
                    <div className="font-display tnum text-sm font-medium text-slate-700">
                      {thaiDate(req.currentDueDate)}
                    </div>
                  </div>
                  <ArrowRightOutlined className="text-[#1e5a8a]" />
                  <div className="text-center">
                    <div className="text-[10px] text-[#1e5a8a]">ขอเลื่อนเป็น</div>
                    <div className="font-display tnum text-sm font-semibold text-[#1e5a8a]">
                      {thaiDate(req.requestedDate)}
                    </div>
                  </div>
                  {req.status === 'pending' && (
                    <span className="ml-auto inline-flex items-center gap-1.5 rounded-full bg-emerald-50 px-2.5 py-1 text-xs text-emerald-700">
                      <SafetyOutlined /> ไม่คิดค่าปรับถึงวันใหม่
                    </span>
                  )}
                </div>

                {req.reason && (
                  <div className="mt-2.5 text-sm text-slate-600">เหตุผล: {req.reason}</div>
                )}
                {(req.status === 'rejected' || req.status === 'approved') && req.ownerNote && (
                  <div className="mt-1.5 text-xs text-slate-400">หมายเหตุ: {req.ownerNote}</div>
                )}

                {req.status === 'pending' && (
                  <div className="mt-3 flex flex-wrap justify-end gap-2">
                    <Button danger icon={<CloseOutlined />} onClick={() => setRejecting(req)}>
                      ปฏิเสธ
                    </Button>
                    <Button
                      type="primary"
                      icon={<CalendarOutlined />}
                      onClick={() => approve(req)}
                    >
                      อนุมัติ &amp; เลื่อนวันครบกำหนด
                    </Button>
                  </div>
                )}
              </Card>
            )
          })}
        </div>
      )}

      <Modal
        open={rejecting !== null}
        title="ปฏิเสธคำขอเลื่อนวันชำระ"
        okText="ปฏิเสธ"
        okButtonProps={{ danger: true }}
        cancelText="ยกเลิก"
        onOk={confirmReject}
        confirmLoading={busy}
        onCancel={() => {
          setRejecting(null)
          setRejectNote('')
        }}
      >
        <Paragraph className="!mb-2 text-sm text-slate-600">
          ผู้เช่าจะได้รับแจ้งผล ระบุเหตุผลเพิ่มเติมได้ (ไม่บังคับ)
        </Paragraph>
        <Input.TextArea
          rows={3}
          value={rejectNote}
          onChange={(e) => setRejectNote(e.target.value)}
          placeholder="เช่น เลื่อนได้ไม่เกินวันที่ 10 / ติดต่อผู้จัดการหอก่อน"
          maxLength={300}
        />
      </Modal>
    </div>
  )
}

export function TenantRequestsPage() {
  const { apartment } = useApartmentCtx()
  const apartmentId = apartment?.id ?? ''
  const [counts, setCounts] = useState<{
    moveOut: number
    dueDate: number
    maintenance: number
  } | null>(null)
  const [activeKey, setActiveKey] = useState('move-out')
  // Once the owner taps a tab, stop auto-selecting so we don't yank them away.
  const userPickedRef = useRef(false)

  // Default to the first tab that has pending requests (move-out wins ties).
  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    Promise.all([
      moveOutRequestsApi.list(apartmentId, 'pending').catch(() => []),
      dueDateRequestsApi.list(apartmentId, 'pending').catch(() => []),
      maintenanceRequestsApi.list(apartmentId, 'pending').catch(() => []),
    ]).then(([mo, dd, mt]) => {
      if (!alive) return
      setCounts({ moveOut: mo.length, dueDate: dd.length, maintenance: mt.length })
      if (!userPickedRef.current) {
        setActiveKey(
          mo.length ? 'move-out' : dd.length ? 'due-date' : mt.length ? 'maintenance' : 'move-out',
        )
      }
    })
    return () => {
      alive = false
    }
  }, [apartmentId])

  return (
    <div className="space-y-4">
      <div>
        <Title level={3} className="!mb-1 font-display">
          <InboxOutlined className="mr-2 text-[#1e5a8a]" />
          คำขอผู้เช่า
        </Title>
        <Paragraph className="!mb-0 text-slate-600">
          คำขอที่ผู้เช่าส่งผ่าน LINE — ตรวจสอบแล้วอนุมัติหรือปฏิเสธ
        </Paragraph>
      </div>

      {counts === null ? (
        <Card className="border-slate-200">
          <Skeleton active paragraph={{ rows: 3 }} />
        </Card>
      ) : (
        <Tabs
          activeKey={activeKey}
          onChange={(k) => {
            userPickedRef.current = true
            setActiveKey(k)
          }}
          items={[
            {
              key: 'move-out',
              label: (
                <span>
                  <LogoutOutlined /> ย้ายออก{counts.moveOut ? ` (${counts.moveOut})` : ''}
                </span>
              ),
              children: <MoveOutRequestsPage hideHeader />,
            },
            {
              key: 'due-date',
              label: (
                <span>
                  <CalendarOutlined /> เลื่อนวันชำระ{counts.dueDate ? ` (${counts.dueDate})` : ''}
                </span>
              ),
              children: <DueDateRequestsView />,
            },
            {
              key: 'maintenance',
              label: (
                <span>
                  <ToolOutlined /> แจ้งซ่อม{counts.maintenance ? ` (${counts.maintenance})` : ''}
                </span>
              ),
              children: <MaintenanceRequestsView />,
            },
          ]}
        />
      )}
    </div>
  )
}
