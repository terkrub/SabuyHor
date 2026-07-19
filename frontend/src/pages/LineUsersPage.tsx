import {
  CrownOutlined,
  CrownTwoTone,
  DisconnectOutlined,
  HomeOutlined,
  NotificationOutlined,
  PauseCircleOutlined,
  PlayCircleOutlined,
  UserOutlined,
} from '@ant-design/icons'
import {
  Alert,
  App as AntApp,
  Avatar,
  Button,
  Card,
  Divider,
  Dropdown,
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
import { useNavigate, useParams } from 'react-router-dom'
import { apartments } from '../lib/apartments'
import { lineSendApi, lineSettingsApi, lineUsersApi, type LineUser } from '../lib/lineSettings'
import { rooms as roomsApi, type Room } from '../lib/rooms'

const { Title, Text } = Typography

export function LineUsersPage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message, modal } = AntApp.useApp()
  const screens = Grid.useBreakpoint()
  const isMobile = screens.md === false

  const [users, setUsers] = useState<LineUser[]>([])
  const [roomsByID, setRoomsByID] = useState<Record<string, Room>>({})
  const [loading, setLoading] = useState(true)

  const [broadcastOpen, setBroadcastOpen] = useState(false)
  const [broadcastText, setBroadcastText] = useState('')
  const [broadcasting, setBroadcasting] = useState(false)
  // Owner LINE userId — used to render a 👑 crown next to the marked user
  // and to show "currently set as owner" state in the action button.
  const [ownerLineUserId, setOwnerLineUserId] = useState<string>('')

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    setLoading(true)
    Promise.all([
      apartments.get(apartmentId),
      lineUsersApi.list(apartmentId),
      roomsApi.list(apartmentId),
      // Settings fetch is allowed to fail silently — used only for the
      // owner-marker UI; main page still works without it.
      lineSettingsApi.fetch(apartmentId).catch(() => null),
    ])
      .then(([, list, rms, settings]) => {
        if (!alive) return
        setUsers(list)
        const map: Record<string, Room> = {}
        for (const r of rms) map[r.id] = r
        setRoomsByID(map)
        if (settings?.ownerLineUserId) setOwnerLineUserId(settings.ownerLineUserId)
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

  // AI pause / resume — owner takeover for OA Manager replies.
  function isAIPaused(u: LineUser): boolean {
    if (!u.aiPausedUntil) return false
    return dayjs(u.aiPausedUntil).isAfter(dayjs())
  }

  async function handlePauseAI(u: LineUser, hours: number) {
    try {
      const updated = await lineUsersApi.pauseAI(apartmentId, u.id, hours)
      setUsers((prev) => prev.map((x) => (x.id === u.id ? updated : x)))
      void message.success(`หยุด AI สำหรับ ${u.displayName} แล้ว ${hours} ชั่วโมง`)
    } catch (err: any) {
      void message.error(err?.message ?? 'หยุด AI ไม่สำเร็จ')
    }
  }

  async function handleSetOwner(u: LineUser) {
    const isCurrentOwner = ownerLineUserId === u.lineUserId
    const confirmed = await new Promise<boolean>((resolve) => {
      modal.confirm({
        title: isCurrentOwner
          ? `ยกเลิกการเป็นเจ้าของหอ?`
          : `ตั้ง ${u.displayName || 'ผู้ใช้นี้'} เป็นเจ้าของหอ?`,
        content: isCurrentOwner ? (
          <div>
            <div>เจ้าของหอจะไม่ได้รับการแจ้งเตือนผ่าน LINE อีกต่อไป (เช่น เมื่อมีคำขอย้ายออกใหม่)</div>
          </div>
        ) : (
          <div>
            <div>เจ้าของหอจะได้รับการแจ้งเตือนผ่าน LINE เมื่อมีคำขอจากผู้เช่า เช่น คำขอย้ายออก</div>
            <div className="mt-2 text-xs text-slate-500">
              เลือกบัญชี LINE ของคุณเอง (ที่เพิ่มเป็นเพื่อนกับ Bot ของหอนี้)
            </div>
          </div>
        ),
        okText: isCurrentOwner ? 'ยกเลิก' : 'ตั้งเป็นเจ้าของ',
        cancelText: 'ยกเลิก',
        okButtonProps: isCurrentOwner ? { danger: true } : undefined,
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!confirmed) return

    try {
      await lineSettingsApi.save(apartmentId, {
        ownerLineUserId: isCurrentOwner ? '' : u.lineUserId,
      })
      setOwnerLineUserId(isCurrentOwner ? '' : u.lineUserId)
      void message.success(isCurrentOwner ? 'ยกเลิกการเป็นเจ้าของแล้ว' : 'ตั้งเป็นเจ้าของหอแล้ว')
    } catch (err: any) {
      void message.error(err?.message ?? 'อัปเดตไม่สำเร็จ')
    }
  }

  async function handleResumeAI(u: LineUser) {
    try {
      const updated = await lineUsersApi.resumeAI(apartmentId, u.id)
      setUsers((prev) => prev.map((x) => (x.id === u.id ? updated : x)))
      void message.success(`เปิด AI สำหรับ ${u.displayName} อีกครั้งแล้ว`)
    } catch (err: any) {
      void message.error(err?.message ?? 'เปิด AI ไม่สำเร็จ')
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
      width: 280,
      render: (_: unknown, u: LineUser) => (
        // Plain flex (not <Space>) so the text block can carry min-w-0 — without
        // it the child never shrinks and truncation never engages.
        <div className="flex min-w-0 items-center gap-2">
          <Avatar src={u.pictureUrl || undefined} icon={<UserOutlined />} />
          <div className="min-w-0 leading-tight">
            <div className="truncate font-medium" title={u.displayName || undefined}>
              {u.displayName || '—'}
            </div>
            <div
              className="truncate font-mono text-[11px] text-slate-400"
              title={u.lineUserId}
            >
              {u.lineUserId}
            </div>
          </div>
        </div>
      ),
    },
    {
      title: 'เชื่อมโยงกับห้อง',
      key: 'room',
      width: 210,
      render: (_: unknown, u: LineUser) => {
        if (!u.roomId) return <Tag color="default">ยังไม่เชื่อม</Tag>
        const r = roomsByID[u.roomId]
        return (
          // Room + occupant read as ONE fact, stacked. Thai has no word spaces,
          // so the name must truncate on a single line — never wrap per-glyph.
          <div className="min-w-0">
            <Tag color="blue" icon={<HomeOutlined />} className="!mr-0">
              {r?.number ?? '—'}
            </Tag>
            {r?.tenantName ? (
              <div
                className="mt-1 truncate text-xs text-slate-500"
                title={r.tenantName}
              >
                {r.tenantName}
              </div>
            ) : (
              <div className="mt-1 text-xs text-amber-600">ห้องนี้ยังไม่มีผู้เช่า</div>
            )}
          </div>
        )
      },
    },
    {
      title: 'สถานะ',
      key: 'status',
      width: 200,
      render: (_: unknown, u: LineUser) => {
        const paused = isAIPaused(u)
        const isOwner = ownerLineUserId === u.lineUserId
        return (
          <Space size={4} wrap>
            {isOwner && (
              <Tag color="gold" icon={<CrownTwoTone twoToneColor="#f59e0b" />}>
                เจ้าของหอ
              </Tag>
            )}
            {u.unfollowedAt ? (
              <Tag color="red">บล็อกบอท</Tag>
            ) : u.roomId ? (
              <Tag color="green">เชื่อมแล้ว</Tag>
            ) : (
              <Tag color="orange">รอเชื่อม</Tag>
            )}
            {paused && (
              <Tag color="gold" icon={<PauseCircleOutlined />}>
                AI หยุด · {dayjs(u.aiPausedUntil).format('HH:mm')}
              </Tag>
            )}
          </Space>
        )
      },
    },
    {
      title: 'เห็นล่าสุด',
      dataIndex: 'lastInteractionAt',
      width: 150,
      render: (v: string) =>
        v ? (
          // Deliberate two lines (date over time) instead of an awkward mid-string
          // wrap; nowrap keeps each part intact.
          <div className="whitespace-nowrap leading-tight">
            <div className="text-sm tnum">{dayjs(v).format('DD/MM/YYYY')}</div>
            <div className="tnum text-xs text-slate-400">{dayjs(v).format('HH:mm')} น.</div>
          </div>
        ) : (
          <span className="text-slate-300">—</span>
        ),
    },
    {
      title: '',
      key: 'actions',
      width: 320,
      render: (_: unknown, u: LineUser) => {
        const paused = isAIPaused(u)
        const isOwner = ownerLineUserId === u.lineUserId
        return (
          <Space size="small" wrap>
            <Button
              size="small"
              icon={isOwner ? <CrownTwoTone twoToneColor="#f59e0b" /> : <CrownOutlined />}
              onClick={() => handleSetOwner(u)}
              title={isOwner ? 'ยกเลิกการเป็นเจ้าของ' : 'ตั้งเป็นเจ้าของหอ — รับแจ้งเตือนผ่าน LINE'}
              className={isOwner ? '!border-amber-500 !text-amber-700' : ''}
            >
              {isOwner ? 'เจ้าของหอ' : 'ตั้งเป็นเจ้าของ'}
            </Button>
            {u.roomId &&
              (paused ? (
                <Button
                  size="small"
                  type="primary"
                  icon={<PlayCircleOutlined />}
                  onClick={() => handleResumeAI(u)}
                  className="!bg-emerald-600 !border-emerald-600 hover:!bg-emerald-500"
                  title={`AI หยุดอยู่ — กลับมาตอบ ${dayjs(u.aiPausedUntil).format('HH:mm')}`}
                >
                  ▶ เปิด AI ใหม่
                </Button>
              ) : (
                <Dropdown
                  menu={{
                    items: [
                      { key: '4', label: 'หยุด AI 4 ชั่วโมง', onClick: () => handlePauseAI(u, 4) },
                      { key: '24', label: 'หยุด AI 24 ชั่วโมง', onClick: () => handlePauseAI(u, 24) },
                      { key: '168', label: 'หยุด AI 7 วัน', onClick: () => handlePauseAI(u, 168) },
                    ],
                  }}
                  trigger={['click']}
                >
                  <Button size="small" icon={<PauseCircleOutlined />}>
                    🤚 หยุด AI
                  </Button>
                </Dropdown>
              ))}
            {u.roomId && (
              <Button size="small" danger icon={<DisconnectOutlined />} onClick={() => handleUnlink(u)}>
                ยกเลิกเชื่อม
              </Button>
            )}
          </Space>
        )
      },
    },
  ]

  return (
    <div className="mx-auto max-w-5xl space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <Title level={3} className="!mb-0">
            <span className="mr-2 text-[#06c755]">●</span>
            ผู้ใช้ LINE ของหอพัก
          </Title>
          <Text type="secondary" className="text-sm">
            {linkedCount} เชื่อมแล้ว · {users.length} ผู้ใช้ทั้งหมด
          </Text>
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
                        {ownerLineUserId === u.lineUserId && (
                          <Tag color="gold" icon={<CrownTwoTone twoToneColor="#f59e0b" />}>
                            เจ้าของหอ
                          </Tag>
                        )}
                        {u.unfollowedAt ? (
                          <Tag color="red">บล็อกบอท</Tag>
                        ) : u.roomId ? (
                          <Tag color="green">เชื่อมแล้ว</Tag>
                        ) : (
                          <Tag color="orange">รอเชื่อม</Tag>
                        )}
                        {isAIPaused(u) && (
                          <Tag color="gold" icon={<PauseCircleOutlined />}>
                            AI หยุด
                          </Tag>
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
                  <div className="mt-3 flex flex-col gap-2">
                    {/* Owner toggle — available for any LINE user, not just
                        linked-to-room ones, since the owner themselves may
                        not be tied to a room. */}
                    <Button
                      block
                      icon={
                        ownerLineUserId === u.lineUserId ? (
                          <CrownTwoTone twoToneColor="#f59e0b" />
                        ) : (
                          <CrownOutlined />
                        )
                      }
                      onClick={() => handleSetOwner(u)}
                      className={
                        ownerLineUserId === u.lineUserId
                          ? '!border-amber-500 !text-amber-700 !bg-amber-50'
                          : ''
                      }
                    >
                      {ownerLineUserId === u.lineUserId
                        ? 'ผู้นี้คือเจ้าของหอ (แตะเพื่อยกเลิก)'
                        : 'ตั้งผู้นี้เป็นเจ้าของหอ'}
                    </Button>
                  </div>
                  {u.roomId && (
                    <div className="mt-3 flex flex-col gap-2">
                      {isAIPaused(u) ? (
                        <div className="rounded-lg border border-amber-200 bg-amber-50 p-2">
                          <div className="mb-1.5 flex items-center justify-between text-xs text-amber-700">
                            <span>🤚 AI หยุดอยู่</span>
                            <span>กลับมาตอบ {dayjs(u.aiPausedUntil).format('HH:mm')}</span>
                          </div>
                          <Button
                            block
                            type="primary"
                            icon={<PlayCircleOutlined />}
                            onClick={() => handleResumeAI(u)}
                            className="!bg-emerald-600 !border-emerald-600 hover:!bg-emerald-500"
                          >
                            ▶ เปิด AI ใหม่ตอนนี้
                          </Button>
                        </div>
                      ) : (
                        <Dropdown
                          menu={{
                            items: [
                              { key: '4', label: 'หยุด AI 4 ชั่วโมง', onClick: () => handlePauseAI(u, 4) },
                              { key: '24', label: 'หยุด AI 24 ชั่วโมง', onClick: () => handlePauseAI(u, 24) },
                              { key: '168', label: 'หยุด AI 7 วัน', onClick: () => handlePauseAI(u, 168) },
                            ],
                          }}
                          trigger={['click']}
                        >
                          <Button block icon={<PauseCircleOutlined />}>
                            🤚 หยุด AI ชั่วคราว
                          </Button>
                        </Dropdown>
                      )}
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
              // Honest total width (280+210+200+150+300). The old 800 was LESS
              // than the fixed columns alone, which crushed the room column and
              // broke Thai names one glyph per line.
              scroll={{ x: 1140 }}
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
