import {
  ArrowLeftOutlined,
  DeleteOutlined,
  EditOutlined,
  HomeOutlined,
  PlusOutlined,
  ThunderboltOutlined,
  UserOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Alert,
  Badge,
  Breadcrumb,
  Button,
  Card,
  Col,
  Empty,
  Popconfirm,
  Row,
  Skeleton,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import dayjs from 'dayjs'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { RoomBulkModal } from '../components/RoomBulkModal'
import { RoomEditModal } from '../components/RoomEditModal'
import { apartments, type Apartment } from '../lib/apartments'
import { rooms as roomsApi, type Room } from '../lib/rooms'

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

export function RoomsPage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message, modal } = AntApp.useApp()

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [items, setItems] = useState<Room[] | null>(null)
  const [bulkOpen, setBulkOpen] = useState(false)
  const [editing, setEditing] = useState<Room | null>(null)
  const [creating, setCreating] = useState(false)

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    Promise.all([apartments.get(apartmentId), roomsApi.list(apartmentId)])
      .then(([ap, list]) => {
        if (!alive) return
        setApartment(ap)
        setItems(list)
      })
      .catch((err: { status?: number; message?: string }) => {
        if (!alive) return
        if (err.status === 404) {
          void message.error('ไม่พบหอพัก หรือคุณไม่ใช่เจ้าของ')
          navigate('/apartments', { replace: true })
          return
        }
        setItems([])
        void message.error(err.message ?? 'โหลดข้อมูลห้องไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [apartmentId, message, navigate])

  const stats = useMemo(() => {
    const list = items ?? []
    const total = list.length
    const occupied = list.filter((r) => r.tenantName.trim() !== '').length
    return { total, occupied, vacant: total - occupied }
  }, [items])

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
      render: (v: string, record) => (
        <Space>
          <span className="font-semibold text-slate-800">{v}</span>
          {record.tenantName.trim() === '' ? (
            <Tag color="default">ว่าง</Tag>
          ) : (
            <Tag color="geekblue">มีผู้เช่า</Tag>
          )}
        </Space>
      ),
    },
    {
      title: 'ชื่อผู้เช่า',
      dataIndex: 'tenantName',
      key: 'tenantName',
      render: (v: string) =>
        v ? <span>{v}</span> : <span className="text-slate-400">—</span>,
    },
    {
      title: 'เบอร์ติดต่อ',
      dataIndex: 'tenantPhone',
      key: 'tenantPhone',
      render: (v: string) =>
        v ? <span>{v}</span> : <span className="text-slate-400">—</span>,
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
      title: '',
      key: 'actions',
      fixed: 'right',
      width: 140,
      render: (_v, record) => (
        <Space>
          <Button
            type="text"
            size="small"
            icon={<EditOutlined />}
            onClick={() => setEditing(record)}
          >
            แก้ไข
          </Button>
          <Popconfirm
            title={`ลบห้อง ${record.number}?`}
            description="ข้อมูลผู้เช่าจะถูกลบไปพร้อมกัน"
            okText="ลบ"
            cancelText="ยกเลิก"
            okButtonProps={{ danger: true }}
            onConfirm={() => handleDelete(record)}
          >
            <Button type="text" size="small" danger icon={<DeleteOutlined />} />
          </Popconfirm>
        </Space>
      ),
    },
  ]

  return (
    <div className="space-y-6">
      <Breadcrumb
        items={[
          { title: <Link to="/">หน้าหลัก</Link> },
          { title: <Link to="/apartments">หอพักของฉัน</Link> },
          { title: apartment?.name ?? '...' },
        ]}
      />

      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex items-start gap-3">
          <Button
            icon={<ArrowLeftOutlined />}
            onClick={() => navigate('/apartments')}
          />
          <div>
            <Title level={3} className="!mb-1">
              <HomeOutlined className="mr-2 text-[#1e5a8a]" />
              ห้องพัก · {apartment?.name ?? '...'}
            </Title>
            <Paragraph className="!mb-0 text-slate-600">
              จัดการรายชื่อห้องและผู้เช่าภายในหอพักของคุณ
            </Paragraph>
          </div>
        </div>
        <Space wrap>
          <Button
            icon={<PlusOutlined />}
            onClick={() => setCreating(true)}
            size="large"
          >
            เพิ่มห้องเดี่ยว
          </Button>
          <Button
            type="primary"
            icon={<ThunderboltOutlined />}
            onClick={() => setBulkOpen(true)}
            size="large"
          >
            สร้างหลายห้อง
          </Button>
        </Space>
      </div>

      <Row gutter={[16, 16]}>
        <Col xs={24} sm={8}>
          <Card className="border-sky-900/10">
            <Statistic
              title="ห้องทั้งหมด"
              value={stats.total}
              prefix={<HomeOutlined className="text-[#1e5a8a]" />}
            />
          </Card>
        </Col>
        <Col xs={24} sm={8}>
          <Card className="border-sky-900/10">
            <Statistic
              title="ห้องที่มีผู้เช่า"
              value={stats.occupied}
              valueStyle={{ color: '#0f766e' }}
              prefix={<UserOutlined />}
            />
          </Card>
        </Col>
        <Col xs={24} sm={8}>
          <Card className="border-sky-900/10">
            <Statistic
              title="ห้องว่าง"
              value={stats.vacant}
              valueStyle={{ color: '#b45309' }}
              prefix={<Badge status="warning" />}
            />
          </Card>
        </Col>
      </Row>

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
        <Card className="border-sky-900/10">
          <Table<Room>
            dataSource={items}
            columns={columns}
            rowKey="id"
            size="middle"
            pagination={{
              defaultPageSize: 20,
              showSizeChanger: true,
              pageSizeOptions: [10, 20, 50, 100],
              showTotal: (total) => `ทั้งหมด ${total} ห้อง`,
            }}
            scroll={{ x: 1100 }}
          />
        </Card>
      )}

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
    </div>
  )
}
