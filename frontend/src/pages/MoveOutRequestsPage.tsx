import {
  ArrowLeftOutlined,
  CheckOutlined,
  CloseOutlined,
  HomeOutlined,
  LogoutOutlined,
  PhoneOutlined,
  UserOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Breadcrumb,
  Button,
  Card,
  Empty,
  Grid,
  Input,
  Segmented,
  Skeleton,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { apartments, type Apartment } from '../lib/apartments'
import {
  formatThaiDate,
  moveOutRequestsApi,
  type MoveOutRequest,
  type MoveOutRequestStatus,
} from '../lib/moveOutRequests'

const { Title, Paragraph, Text } = Typography

type StatusFilter = MoveOutRequestStatus | 'all'

const STATUS_TAG: Record<MoveOutRequestStatus, { color: string; label: string }> = {
  pending: { color: 'orange', label: 'รออนุมัติ' },
  approved: { color: 'green', label: 'อนุมัติแล้ว' },
  rejected: { color: 'red', label: 'ปฏิเสธ' },
  cancelled: { color: 'default', label: 'ยกเลิก' },
}

export function MoveOutRequestsPage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message, modal } = AntApp.useApp()
  const screens = Grid.useBreakpoint()
  const isMobile = screens.md === false

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [items, setItems] = useState<MoveOutRequest[] | null>(null)
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('pending')

  const refresh = useCallback(async () => {
    if (!apartmentId) return
    try {
      const list = await moveOutRequestsApi.list(apartmentId, statusFilter)
      setItems(list)
    } catch (err) {
      const apiErr = err as { message?: string }
      void message.error(apiErr.message ?? 'โหลดคำขอย้ายออกไม่สำเร็จ')
      setItems([])
    }
  }, [apartmentId, statusFilter, message])

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    apartments
      .get(apartmentId)
      .then((a) => {
        if (alive) setApartment(a)
      })
      .catch((err: { status?: number; message?: string }) => {
        if (!alive) return
        if (err.status === 404) {
          void message.error('ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง')
          navigate('/apartments', { replace: true })
        } else {
          void message.error(err.message ?? 'โหลดข้อมูลหอพักไม่สำเร็จ')
        }
      })
    void refresh()
    return () => {
      alive = false
    }
  }, [apartmentId, message, navigate, refresh])

  // Counts per status (for the segmented control labels). Uses the
  // current `items` for the active filter; the others are best-effort.
  const counts = useMemo(() => {
    const c: Record<StatusFilter, number> = {
      all: 0,
      pending: 0,
      approved: 0,
      rejected: 0,
      cancelled: 0,
    }
    if (items) {
      for (const r of items) c[r.status]++
      c.all = items.length
    }
    return c
  }, [items])

  async function handleDecision(req: MoveOutRequest, approve: boolean) {
    let note = ''
    const confirmed = await new Promise<boolean>((resolve) => {
      modal.confirm({
        title: approve
          ? `อนุมัติคำขอย้ายออกห้อง ${req.roomNumber}?`
          : `ปฏิเสธคำขอย้ายออกห้อง ${req.roomNumber}?`,
        content: (
          <div>
            <Paragraph className="!mb-2">
              {approve
                ? 'ระบบจะอัปเดตวันย้ายออกของห้องเป็น '
                : 'คำขอจะถูกปฏิเสธและบันทึกประวัติ — '}
              <strong>{formatThaiDate(req.requestedDate)}</strong>
              {!approve && ' ยังคงอยู่ในห้องตามเดิม'}
            </Paragraph>
            <Text type="secondary" className="!text-xs">
              บันทึกเหตุผล (ถ้ามี — แสดงในประวัติ ไม่ส่งให้ผู้เช่าโดยอัตโนมัติ):
            </Text>
            <Input.TextArea
              rows={3}
              defaultValue=""
              onChange={(e) => {
                note = e.target.value
              }}
              placeholder={approve ? 'เช่น "คืนเงินมัดจำพร้อมรับกุญแจวันออก"' : 'เช่น "ขอแจ้งล่วงหน้าอย่างน้อย 30 วัน"'}
            />
          </div>
        ),
        okText: approve ? 'อนุมัติ' : 'ปฏิเสธ',
        cancelText: 'ยกเลิก',
        okButtonProps: approve ? undefined : { danger: true },
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!confirmed) return

    try {
      await moveOutRequestsApi.updateStatus(req.id, {
        status: approve ? 'approved' : 'rejected',
        ownerNote: note.trim(),
      })
      void message.success(approve ? 'อนุมัติแล้ว' : 'ปฏิเสธแล้ว')
      void refresh()
    } catch (err) {
      const apiErr = err as { message?: string }
      void message.error(apiErr.message ?? 'อัปเดตคำขอไม่สำเร็จ')
    }
  }

  const columns: ColumnsType<MoveOutRequest> = [
    {
      title: 'ห้อง',
      dataIndex: 'roomNumber',
      width: 90,
      render: (v: string) => <Tag color="blue" icon={<HomeOutlined />}>{v}</Tag>,
    },
    {
      title: 'ผู้เช่า',
      dataIndex: 'tenantName',
      render: (v: string, r) => (
        <div className="leading-tight">
          <div>{v || <Text type="secondary">—</Text>}</div>
          {r.tenantPhone && (
            <div className="text-xs text-slate-500">📞 {r.tenantPhone}</div>
          )}
        </div>
      ),
    },
    {
      title: 'วันย้ายออกที่ขอ',
      dataIndex: 'requestedDate',
      width: 160,
      render: (v: string) => <strong>{formatThaiDate(v)}</strong>,
    },
    {
      title: 'เหตุผล',
      dataIndex: 'reason',
      ellipsis: true,
      render: (v: string) => v || <Text type="secondary">—</Text>,
    },
    {
      title: 'สถานะ',
      dataIndex: 'status',
      width: 130,
      render: (s: MoveOutRequestStatus) => {
        const cfg = STATUS_TAG[s]
        return <Tag color={cfg.color}>{cfg.label}</Tag>
      },
    },
    {
      title: 'ส่งคำขอเมื่อ',
      dataIndex: 'createdAt',
      width: 130,
      render: (v: string) => formatThaiDate(v),
    },
    {
      title: 'จัดการ',
      key: 'actions',
      width: 220,
      fixed: 'right',
      render: (_v, r) =>
        r.status === 'pending' ? (
          <Space size="small">
            <Button
              type="primary"
              size="small"
              icon={<CheckOutlined />}
              onClick={() => handleDecision(r, true)}
              className="!bg-emerald-600 hover:!bg-emerald-500 !border-emerald-600"
            >
              อนุมัติ
            </Button>
            <Button
              danger
              size="small"
              icon={<CloseOutlined />}
              onClick={() => handleDecision(r, false)}
            >
              ปฏิเสธ
            </Button>
          </Space>
        ) : (
          <span className="text-xs text-slate-400">
            {r.ownerNote ? `หมายเหตุ: ${r.ownerNote}` : '—'}
          </span>
        ),
    },
  ]

  return (
    <div className="space-y-6">
      <Breadcrumb
        items={[
          { title: <Link to="/">หน้าหลัก</Link> },
          { title: <Link to="/apartments">หอพักของฉัน</Link> },
          {
            title: (
              <Link to={`/apartments/${apartmentId}/rooms`}>
                {apartment?.name ?? '...'}
              </Link>
            ),
          },
          { title: 'คำขอย้ายออก' },
        ]}
      />

      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex items-start gap-3">
          <Button
            icon={<ArrowLeftOutlined />}
            onClick={() => navigate(`/apartments/${apartmentId}/rooms`)}
          />
          <div>
            <Title level={3} className="!mb-1">
              <LogoutOutlined className="mr-2 text-rose-600" />
              คำขอย้ายออก · {apartment?.name ?? '...'}
            </Title>
            <Paragraph className="!mb-0 text-slate-600">
              คำขอที่ผู้เช่าส่งผ่าน LINE — ตรวจสอบแล้วอนุมัติหรือปฏิเสธ การอนุมัติจะอัปเดตวันย้ายออกของห้องโดยอัตโนมัติ
            </Paragraph>
          </div>
        </div>
        <Segmented<StatusFilter>
          value={statusFilter}
          onChange={(v) => setStatusFilter(v)}
          options={[
            { label: `รออนุมัติ${counts.pending ? ` (${counts.pending})` : ''}`, value: 'pending' },
            { label: 'อนุมัติแล้ว', value: 'approved' },
            { label: 'ปฏิเสธ', value: 'rejected' },
            { label: 'ยกเลิก', value: 'cancelled' },
            { label: 'ทั้งหมด', value: 'all' },
          ]}
        />
      </div>

      {items === null ? (
        <Card className="border-sky-900/10">
          <Skeleton active paragraph={{ rows: 5 }} />
        </Card>
      ) : items.length === 0 ? (
        <Card className="border-sky-900/10">
          <Empty
            description={
              statusFilter === 'pending'
                ? '🎉 ไม่มีคำขอย้ายออกที่รออนุมัติ'
                : 'ไม่มีคำขอในสถานะนี้'
            }
          />
        </Card>
      ) : isMobile ? (
        <div className="space-y-3">
          {items.map((r) => {
            const cfg = STATUS_TAG[r.status]
            return (
              <Card
                key={r.id}
                size="small"
                className="border-sky-900/10"
                styles={{ body: { padding: 14 } }}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Tag color="blue" icon={<HomeOutlined />}>{r.roomNumber}</Tag>
                      <Tag color={cfg.color}>{cfg.label}</Tag>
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
                  </div>
                </div>

                <div className="mt-3 rounded bg-slate-50 px-3 py-2 text-sm">
                  <div>
                    <span className="text-slate-500">วันย้ายออกที่ขอ: </span>
                    <strong>{formatThaiDate(r.requestedDate)}</strong>
                  </div>
                  {r.reason && (
                    <div className="mt-1">
                      <span className="text-slate-500">เหตุผล: </span>
                      {r.reason}
                    </div>
                  )}
                  <div className="mt-1 text-xs text-slate-400">
                    ส่งคำขอ {formatThaiDate(r.createdAt)}
                  </div>
                </div>

                {r.ownerNote && r.status !== 'pending' && (
                  <div className="mt-2 rounded bg-amber-50 px-3 py-2 text-xs text-amber-800">
                    หมายเหตุของคุณ: {r.ownerNote}
                  </div>
                )}

                {r.status === 'pending' && (
                  <div className="mt-3 flex gap-2">
                    <Button
                      block
                      type="primary"
                      icon={<CheckOutlined />}
                      onClick={() => handleDecision(r, true)}
                      className="!bg-emerald-600 hover:!bg-emerald-500 !border-emerald-600"
                    >
                      อนุมัติ
                    </Button>
                    <Button
                      block
                      danger
                      icon={<CloseOutlined />}
                      onClick={() => handleDecision(r, false)}
                    >
                      ปฏิเสธ
                    </Button>
                  </div>
                )}
              </Card>
            )
          })}
        </div>
      ) : (
        <Card className="border-sky-900/10">
          <Table<MoveOutRequest>
            dataSource={items}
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
