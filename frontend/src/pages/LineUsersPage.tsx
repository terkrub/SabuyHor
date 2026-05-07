import {
  ArrowLeftOutlined,
  DisconnectOutlined,
  HomeOutlined,
  NotificationOutlined,
  UserOutlined,
} from '@ant-design/icons'
import {
  Alert,
  App as AntApp,
  Avatar,
  Breadcrumb,
  Button,
  Card,
  Divider,
  Empty,
  Grid,
  Input,
  Modal,
  Space,
  Spin,
  Table,
  Tag,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import dayjs from 'dayjs'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { apartments, type Apartment } from '../lib/apartments'
import { lineSendApi, lineUsersApi, type LineUser } from '../lib/lineSettings'
import { rooms as roomsApi, type Room } from '../lib/rooms'

const { Title, Text } = Typography

export function LineUsersPage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message, modal } = AntApp.useApp()
  const screens = Grid.useBreakpoint()
  const isMobile = screens.md === false

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [users, setUsers] = useState<LineUser[]>([])
  const [roomsByID, setRoomsByID] = useState<Record<string, Room>>({})
  const [loading, setLoading] = useState(true)

  const [broadcastOpen, setBroadcastOpen] = useState(false)
  const [broadcastText, setBroadcastText] = useState('')
  const [broadcasting, setBroadcasting] = useState(false)

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    setLoading(true)
    Promise.all([
      apartments.get(apartmentId),
      lineUsersApi.list(apartmentId),
      roomsApi.list(apartmentId),
    ])
      .then(([ap, list, rms]) => {
        if (!alive) return
        setApartment(ap)
        setUsers(list)
        const map: Record<string, Room> = {}
        for (const r of rms) map[r.id] = r
        setRoomsByID(map)
      })
      .catch((err: any) => {
        if (!alive) return
        if (err?.status === 404) {
          void message.error('ไม่พบหอพัก')
          navigate('/apartments', { replace: true })
          return
        }
        void message.error(err?.message ?? 'โหลดข้อมูลไม่สำเร็จ')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [apartmentId, message, navigate])

  const linkedCount = useMemo(() => users.filter((u) => u.roomId).length, [users])

  async function handleUnlink(u: LineUser) {
    const room = u.roomId ? roomsByID[u.roomId] : null
    const confirmed = await new Promise<boolean>((resolve) => {
      modal.confirm({
        title: 'ยกเลิกการเชื่อม LINE?',
        content: (
          <div>
            <div>{u.displayName} จะไม่ได้รับบิลของห้อง {room?.number ?? '—'} อีกต่อไป</div>
            <div className="mt-2 text-xs text-slate-500">ผู้ใช้ยังคงเป็นเพื่อนกับ LINE bot ของหอพัก แต่จะไม่ผูกอยู่กับห้องใดๆ</div>
          </div>
        ),
        okText: 'ยกเลิกการเชื่อม',
        cancelText: 'ปิด',
        okButtonProps: { danger: true },
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!confirmed) return
    try {
      await lineUsersApi.unlink(apartmentId, u.id)
      setUsers((prev) =>
        prev.map((x) =>
          x.id === u.id ? { ...x, roomId: undefined, linkedAt: undefined } : x,
        ),
      )
      void message.success('ยกเลิกการเชื่อม LINE แล้ว')
    } catch (err: any) {
      void message.error(err?.message ?? 'ยกเลิกไม่สำเร็จ')
    }
  }

  async function handleBroadcast() {
    if (!broadcastText.trim()) {
      void message.error('กรุณาพิมพ์ข้อความ')
      return
    }
    setBroadcasting(true)
    try {
      const res = await lineSendApi.broadcast(apartmentId, broadcastText.trim())
      void message.success(`ส่งสำเร็จ ${res.sent} ราย / ล้มเหลว ${res.failed} ราย`)
      setBroadcastOpen(false)
      setBroadcastText('')
    } catch (err: any) {
      void message.error(err?.message ?? 'ส่งไม่สำเร็จ')
    } finally {
      setBroadcasting(false)
    }
  }

  const columns: ColumnsType<LineUser> = [
    {
      title: 'LINE',
      key: 'line',
      render: (_: unknown, u: LineUser) => (
        <Space>
          <Avatar src={u.pictureUrl || undefined} icon={<UserOutlined />} />
          <div className="leading-tight">
            <div className="font-medium">{u.displayName || '—'}</div>
            <div className="text-xs text-slate-400">{u.lineUserId}</div>
          </div>
        </Space>
      ),
    },
    {
      title: 'เชื่อมโยงกับห้อง',
      key: 'room',
      render: (_: unknown, u: LineUser) => {
        if (!u.roomId) return <Tag color="default">ยังไม่เชื่อม</Tag>
        const r = roomsByID[u.roomId]
        return (
          <Space>
            <Tag color="blue" icon={<HomeOutlined />}>{r?.number ?? '—'}</Tag>
            {r?.tenantName ? (
              <Text type="secondary">{r.tenantName}</Text>
            ) : (
              <Text type="warning">(ห้องไม่มีผู้เช่า)</Text>
            )}
          </Space>
        )
      },
    },
    {
      title: 'สถานะ',
      key: 'status',
      width: 130,
      render: (_: unknown, u: LineUser) =>
        u.unfollowedAt ? <Tag color="red">บล็อกบอท</Tag>
          : u.roomId ? <Tag color="green">เชื่อมแล้ว</Tag>
          : <Tag color="orange">รอเชื่อม</Tag>,
    },
    {
      title: 'เห็นล่าสุด',
      dataIndex: 'lastInteractionAt',
      width: 160,
      render: (v: string) => v ? dayjs(v).format('DD/MM/YYYY HH:mm') : '—',
    },
    {
      title: '',
      key: 'actions',
      width: 130,
      render: (_: unknown, u: LineUser) =>
        u.roomId ? (
          <Button size="small" danger icon={<DisconnectOutlined />} onClick={() => handleUnlink(u)}>
            ยกเลิกเชื่อม
          </Button>
        ) : null,
    },
  ]

  return (
    <div className="mx-auto max-w-5xl space-y-4">
      <Breadcrumb
        items={[
          { title: <Link to="/">หน้าหลัก</Link> },
          { title: <Link to="/apartments">หอพักของฉัน</Link> },
          { title: <Link to={`/apartments/${apartmentId}/rooms`}>{apartment?.name ?? '...'}</Link> },
          { title: 'ผู้ใช้ LINE' },
        ]}
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <Button icon={<ArrowLeftOutlined />} onClick={() => navigate(`/apartments/${apartmentId}/rooms`)} />
          <div>
            <Title level={3} className="!mb-0">
              <span className="mr-2 text-[#06c755]">●</span>
              ผู้ใช้ LINE ของหอพัก
            </Title>
            <Text type="secondary" className="text-sm">
              {linkedCount} เชื่อมแล้ว · {users.length} ผู้ใช้ทั้งหมด
            </Text>
          </div>
        </div>
        <Space wrap>
          <Button onClick={() => navigate(`/apartments/${apartmentId}/line-settings`)}>
            ตั้งค่า LINE
          </Button>
          <Button
            type="primary"
            icon={<NotificationOutlined />}
            onClick={() => setBroadcastOpen(true)}
            disabled={linkedCount === 0}
          >
            ส่งประกาศ
          </Button>
        </Space>
      </div>

      {users.length === 0 && !loading && (
        <Alert
          type="info"
          showIcon
          message="ยังไม่มีผู้ใช้ LINE"
          description="เมื่อผู้เช่าเพิ่มเพื่อนกับ LINE Official Account ของหอพักและพิมพ์รหัสเชื่อม ระบบจะแสดงรายชื่อในตารางนี้"
        />
      )}

      {isMobile ? (
        loading ? (
          <Card className="border-sky-900/10">
            <div className="flex justify-center py-12"><Spin size="large" /></div>
          </Card>
        ) : users.length === 0 ? (
          <Card className="border-sky-900/10">
            <Empty description="ยังไม่มีผู้ใช้ LINE" />
          </Card>
        ) : (
          <div className="space-y-3">
            {users.map((u) => {
              const room = u.roomId ? roomsByID[u.roomId] : null
              return (
                <Card
                  key={u.id}
                  size="small"
                  className="border-sky-900/10"
                  styles={{ body: { padding: 14 } }}
                >
                  <div className="flex items-start gap-3">
                    <Avatar
                      src={u.pictureUrl || undefined}
                      icon={<UserOutlined />}
                      size={44}
                    />
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="truncate font-medium text-slate-800">
                          {u.displayName || '—'}
                        </span>
                        {u.unfollowedAt ? (
                          <Tag color="red">บล็อกบอท</Tag>
                        ) : u.roomId ? (
                          <Tag color="green">เชื่อมแล้ว</Tag>
                        ) : (
                          <Tag color="orange">รอเชื่อม</Tag>
                        )}
                      </div>
                      <div className="truncate font-mono text-xs text-slate-400">
                        {u.lineUserId}
                      </div>
                    </div>
                  </div>
                  <Divider className="!my-3" />
                  <dl className="grid grid-cols-[88px_1fr] gap-y-1.5 text-sm">
                    <dt className="text-slate-500">ห้อง</dt>
                    <dd>
                      {u.roomId ? (
                        <Space size={4} wrap>
                          <Tag color="blue" icon={<HomeOutlined />} className="!m-0">
                            {room?.number ?? '—'}
                          </Tag>
                          {room?.tenantName ? (
                            <Text type="secondary">{room.tenantName}</Text>
                          ) : (
                            <Text type="warning">(ไม่มีผู้เช่า)</Text>
                          )}
                        </Space>
                      ) : (
                        <Tag color="default">ยังไม่เชื่อม</Tag>
                      )}
                    </dd>
                    <dt className="text-slate-500">เห็นล่าสุด</dt>
                    <dd>
                      {u.lastInteractionAt
                        ? dayjs(u.lastInteractionAt).format('DD/MM/YYYY HH:mm')
                        : '—'}
                    </dd>
                  </dl>
                  {u.roomId && (
                    <div className="mt-3">
                      <Button
                        block
                        danger
                        icon={<DisconnectOutlined />}
                        onClick={() => handleUnlink(u)}
                      >
                        ยกเลิกการเชื่อม
                      </Button>
                    </div>
                  )}
                </Card>
              )
            })}
          </div>
        )
      ) : (
        <Card className="border-sky-900/10">
          {loading ? (
            <div className="flex justify-center py-12"><Spin size="large" /></div>
          ) : (
            <Table
              dataSource={users}
              columns={columns}
              rowKey="id"
              pagination={{ pageSize: 20, showSizeChanger: false, showTotal: (t) => `ทั้งหมด ${t} ผู้ใช้` }}
              scroll={{ x: 800 }}
              locale={{ emptyText: 'ยังไม่มีผู้ใช้ LINE' }}
            />
          )}
        </Card>
      )}

      <Modal
        open={broadcastOpen}
        onCancel={() => setBroadcastOpen(false)}
        title="📣 ส่งประกาศไปยังผู้เช่าทุกห้อง (ที่เชื่อม LINE แล้ว)"
        okText={`ส่งให้ ${linkedCount} คน`}
        cancelText="ยกเลิก"
        confirmLoading={broadcasting}
        onOk={handleBroadcast}
      >
        <Alert
          className="!mb-3"
          type="warning"
          showIcon
          message="ข้อความนี้จะส่งให้ผู้เช่าที่เชื่อม LINE แล้ว ทุกคน — โปรดอย่าใส่ข้อมูลเฉพาะห้อง (เช่น เลขห้อง/ยอดเงิน) เพราะจะมองเห็นกันได้"
        />
        <Input.TextArea
          rows={5}
          placeholder="เช่น แจ้งน้ำประปาดับวันที่ 5 มกราคม 8:00-12:00 น."
          value={broadcastText}
          onChange={(e) => setBroadcastText(e.target.value)}
        />
      </Modal>
    </div>
  )
}
