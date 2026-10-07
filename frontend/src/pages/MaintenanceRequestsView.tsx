import {
  CheckOutlined,
  CloseOutlined,
  HomeOutlined,
  PhoneOutlined,
  PictureOutlined,
  SearchOutlined,
  ToolOutlined,
  UserOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Empty,
  Grid,
  Image,
  Input,
  Segmented,
  Skeleton,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useEffect, useMemo, useState } from 'react'
import { useApartmentCtx } from '../lib/layoutCtx'
import { formatThaiDate } from '../lib/moveOutRequests'
import {
  maintenanceRequestsApi,
  type MaintenanceRequest,
  type MaintenanceStatus,
  type MaintenanceStatusFilter,
} from '../lib/maintenanceRequests'
import { matchesRoomSearch } from '../lib/roomSearch'

const { Paragraph, Text } = Typography

const STATUS_TAG: Record<MaintenanceStatus, { color: string; label: string }> = {
  pending: { color: 'orange', label: 'รอรับเรื่อง' },
  in_progress: { color: 'blue', label: 'กำลังดำเนินการ' },
  done: { color: 'green', label: 'เสร็จสิ้น' },
  rejected: { color: 'red', label: 'ปฏิเสธ' },
  cancelled: { color: 'default', label: 'ยกเลิก' },
}

/** Lazy photo gallery — fetches the request's images (bearer-authed) into
 *  object URLs and renders an AntD preview group. Revokes URLs on unmount. */
function MaintenanceImages({
  requestId,
  count,
  size = 56,
}: {
  requestId: string
  count: number
  size?: number
}) {
  const [imgs, setImgs] = useState<{ id: string; url: string }[] | null>(null)

  useEffect(() => {
    if (count <= 0) return
    let alive = true
    const created: string[] = []
    void (async () => {
      try {
        const metas = await maintenanceRequestsApi.listImages(requestId)
        const blobs = await Promise.all(
          metas.map((m) => maintenanceRequestsApi.fetchImage(requestId, m.id)),
        )
        if (!alive) return
        const built = blobs.map((b, i) => {
          const url = URL.createObjectURL(b)
          created.push(url)
          return { id: metas[i].id, url }
        })
        setImgs(built)
      } catch {
        if (alive) setImgs([])
      }
    })()
    return () => {
      alive = false
      created.forEach((u) => URL.revokeObjectURL(u))
    }
  }, [requestId, count])

  if (count <= 0) return <Text type="secondary">—</Text>
  if (imgs === null) {
    return <Skeleton.Image active style={{ width: size, height: size }} />
  }
  return (
    <Image.PreviewGroup>
      <div className="flex flex-wrap gap-1.5">
        {imgs.map((img) => (
          <Image
            key={img.id}
            src={img.url}
            width={size}
            height={size}
            style={{ objectFit: 'cover', borderRadius: 6 }}
          />
        ))}
      </div>
    </Image.PreviewGroup>
  )
}

/** The "แจ้งซ่อม" tab — owner works tenant maintenance reports through
 *  pending → in_progress → done (or rejects). */
export function MaintenanceRequestsView() {
  const { apartment } = useApartmentCtx()
  const apartmentId = apartment?.id ?? ''
  const { message, modal } = AntApp.useApp()
  const screens = Grid.useBreakpoint()
  const isMobile = screens.md === false

  const [statusFilter, setStatusFilter] = useState<MaintenanceStatusFilter>('pending')
  const [search, setSearch] = useState('')
  // Keyed-load pattern: the effect only setStates inside an async callback,
  // and refresh() just bumps a counter — keeps the set-state-in-effect rule
  // happy. `items` is null (loading) until the fetch for the current key lands.
  const [reloadKey, setReloadKey] = useState(0)
  const [data, setData] = useState<{ key: string; items: MaintenanceRequest[] } | null>(null)
  const loadKey = `${apartmentId}:${statusFilter}:${reloadKey}`
  const refresh = () => setReloadKey((k) => k + 1)

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    maintenanceRequestsApi
      .list(apartmentId, statusFilter)
      .then((list) => {
        if (alive) setData({ key: loadKey, items: list })
      })
      .catch((err: { message?: string }) => {
        if (!alive) return
        void message.error(err.message ?? 'โหลดรายการแจ้งซ่อมไม่สำเร็จ')
        setData({ key: loadKey, items: [] })
      })
    return () => {
      alive = false
    }
  }, [apartmentId, statusFilter, reloadKey, loadKey, message])

  const items = data?.key === loadKey ? data.items : null

  const counts = useMemo(() => {
    const c: Record<MaintenanceStatusFilter, number> = {
      all: 0,
      pending: 0,
      in_progress: 0,
      done: 0,
      rejected: 0,
      cancelled: 0,
    }
    if (items) {
      for (const r of items) c[r.status]++
      c.all = items.length
    }
    return c
  }, [items])

  const filtered = useMemo(
    () =>
      items?.filter((r) => matchesRoomSearch(search, r.roomNumber, r.tenantName, r.tenantPhone)) ??
      null,
    [items, search],
  )

  async function changeStatus(
    req: MaintenanceRequest,
    status: 'in_progress' | 'done' | 'rejected',
  ) {
    const verb =
      status === 'in_progress' ? 'รับเรื่อง' : status === 'done' ? 'ปิดงาน (เสร็จสิ้น)' : 'ปฏิเสธ'
    let note = ''
    const confirmed = await new Promise<boolean>((resolve) => {
      modal.confirm({
        title: `${verb} — แจ้งซ่อมห้อง ${req.roomNumber}`,
        content: (
          <div>
            <Paragraph className="!mb-2">{req.description}</Paragraph>
            <Text type="secondary" className="!text-xs">
              หมายเหตุถึงผู้เช่า (ถ้ามี — จะส่งให้ผู้เช่าทาง LINE):
            </Text>
            <Input.TextArea
              rows={3}
              onChange={(e) => {
                note = e.target.value
              }}
              placeholder={
                status === 'done'
                  ? 'เช่น "เปลี่ยนอะไหล่เรียบร้อยแล้วค่ะ"'
                  : status === 'in_progress'
                    ? 'เช่น "ช่างจะเข้าซ่อมพรุ่งนี้ช่วงบ่ายค่ะ"'
                    : 'เช่น "รบกวนติดต่อผู้จัดการหอโดยตรงค่ะ"'
              }
            />
          </div>
        ),
        okText: verb,
        cancelText: 'ยกเลิก',
        okButtonProps: status === 'rejected' ? { danger: true } : undefined,
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!confirmed) return

    try {
      await maintenanceRequestsApi.updateStatus(req.id, { status, ownerNote: note.trim() })
      void message.success(`${verb}แล้ว`)
      void refresh()
    } catch (err) {
      const apiErr = err as { message?: string }
      void message.error(apiErr.message ?? 'อัปเดตคำขอไม่สำเร็จ')
    }
  }

  function ActionButtons({ r, block = false }: { r: MaintenanceRequest; block?: boolean }) {
    if (r.status === 'pending') {
      return (
        <Space size="small" className={block ? 'w-full' : ''}>
          <Button
            type="primary"
            size={block ? 'middle' : 'small'}
            block={block}
            icon={<ToolOutlined />}
            onClick={() => changeStatus(r, 'in_progress')}
          >
            รับเรื่อง
          </Button>
          <Button
            danger
            size={block ? 'middle' : 'small'}
            block={block}
            icon={<CloseOutlined />}
            onClick={() => changeStatus(r, 'rejected')}
          >
            ปฏิเสธ
          </Button>
        </Space>
      )
    }
    if (r.status === 'in_progress') {
      return (
        <Space size="small" className={block ? 'w-full' : ''}>
          <Button
            type="primary"
            size={block ? 'middle' : 'small'}
            block={block}
            icon={<CheckOutlined />}
            onClick={() => changeStatus(r, 'done')}
            className="!bg-emerald-600 hover:!bg-emerald-500 !border-emerald-600"
          >
            เสร็จสิ้น
          </Button>
          <Button
            danger
            size={block ? 'middle' : 'small'}
            block={block}
            icon={<CloseOutlined />}
            onClick={() => changeStatus(r, 'rejected')}
          >
            ปฏิเสธ
          </Button>
        </Space>
      )
    }
    return (
      <span className="text-xs text-slate-400">
        {r.ownerNote ? `หมายเหตุ: ${r.ownerNote}` : '—'}
      </span>
    )
  }

  const columns: ColumnsType<MaintenanceRequest> = [
    {
      title: 'ห้อง',
      dataIndex: 'roomNumber',
      width: 80,
      render: (v: string) => <Tag color="blue" icon={<HomeOutlined />}>{v}</Tag>,
    },
    {
      title: 'ผู้เช่า',
      dataIndex: 'tenantName',
      width: 130,
      render: (v: string, r) => (
        <div className="leading-tight">
          <div>{v || <Text type="secondary">—</Text>}</div>
          {r.tenantPhone && <div className="text-xs text-slate-500">📞 {r.tenantPhone}</div>}
        </div>
      ),
    },
    {
      title: 'เรื่องที่แจ้ง',
      dataIndex: 'description',
      render: (v: string, r) => (
        <div>
          {r.category && <Tag color="geekblue" className="!mb-1">{r.category}</Tag>}
          <div className="text-slate-700">{v}</div>
        </div>
      ),
    },
    {
      title: 'รูป',
      key: 'images',
      width: 140,
      render: (_v, r) => <MaintenanceImages requestId={r.id} count={r.imageCount} />,
    },
    {
      title: 'สถานะ',
      dataIndex: 'status',
      width: 130,
      render: (s: MaintenanceStatus) => {
        const cfg = STATUS_TAG[s]
        return <Tag color={cfg.color}>{cfg.label}</Tag>
      },
    },
    {
      title: 'แจ้งเมื่อ',
      dataIndex: 'createdAt',
      width: 110,
      render: (v: string) => formatThaiDate(v),
    },
    {
      title: 'จัดการ',
      key: 'actions',
      width: 210,
      fixed: 'right',
      render: (_v, r) => <ActionButtons r={r} />,
    },
  ]

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center gap-3">
        <Segmented<MaintenanceStatusFilter>
          value={statusFilter}
          onChange={(v) => setStatusFilter(v)}
          options={[
            { label: `รอรับเรื่อง${counts.pending ? ` (${counts.pending})` : ''}`, value: 'pending' },
            { label: 'กำลังดำเนินการ', value: 'in_progress' },
            { label: 'เสร็จสิ้น', value: 'done' },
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
        <Card className="border-sky-900/10">
          <Skeleton active paragraph={{ rows: 5 }} />
        </Card>
      ) : filtered.length === 0 ? (
        <Card className="border-sky-900/10">
          <Empty
            description={
              search.trim()
                ? 'ไม่พบรายการที่ตรงกับคำค้นหา'
                : statusFilter === 'pending'
                  ? '🎉 ไม่มีรายการแจ้งซ่อมที่รอรับเรื่อง'
                  : 'ไม่มีรายการในสถานะนี้'
            }
          />
        </Card>
      ) : isMobile ? (
        <div className="space-y-3">
          {filtered.map((r) => {
            const cfg = STATUS_TAG[r.status]
            return (
              <Card key={r.id} size="small" className="border-sky-900/10" styles={{ body: { padding: 14 } }}>
                <div className="flex flex-wrap items-center gap-1.5">
                  <Tag color="blue" icon={<HomeOutlined />}>{r.roomNumber}</Tag>
                  <Tag color={cfg.color}>{cfg.label}</Tag>
                  {r.category && <Tag color="geekblue">{r.category}</Tag>}
                </div>
                <div className="mt-1.5 text-base text-slate-700">
                  <UserOutlined className="mr-1 text-slate-400" />
                  {r.tenantName || '—'}
                </div>
                {r.tenantPhone && (
                  <a href={`tel:${r.tenantPhone}`} className="text-sm text-slate-500">
                    <PhoneOutlined className="mr-1" />
                    {r.tenantPhone}
                  </a>
                )}

                <div className="mt-3 rounded bg-slate-50 px-3 py-2 text-sm">
                  <div className="text-slate-700">{r.description}</div>
                  <div className="mt-1 text-xs text-slate-400">แจ้งเมื่อ {formatThaiDate(r.createdAt)}</div>
                </div>

                {r.imageCount > 0 && (
                  <div className="mt-2">
                    <div className="mb-1 text-xs text-slate-500">
                      <PictureOutlined className="mr-1" />
                      รูปประกอบ
                    </div>
                    <MaintenanceImages requestId={r.id} count={r.imageCount} size={72} />
                  </div>
                )}

                {r.ownerNote && r.status !== 'pending' && r.status !== 'in_progress' && (
                  <div className="mt-2 rounded bg-amber-50 px-3 py-2 text-xs text-amber-800">
                    หมายเหตุของคุณ: {r.ownerNote}
                  </div>
                )}

                {(r.status === 'pending' || r.status === 'in_progress') && (
                  <div className="mt-3">
                    <ActionButtons r={r} block />
                  </div>
                )}
              </Card>
            )
          })}
        </div>
      ) : (
        <Card className="border-sky-900/10">
          <Table<MaintenanceRequest>
            dataSource={filtered}
            columns={columns}
            rowKey="id"
            size="middle"
            pagination={{ defaultPageSize: 20, showSizeChanger: false, showTotal: (t) => `ทั้งหมด ${t} รายการ` }}
            scroll={{ x: 1100 }}
          />
        </Card>
      )}
    </div>
  )
}
