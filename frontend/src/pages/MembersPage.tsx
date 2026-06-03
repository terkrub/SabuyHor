import {
  ArrowLeftOutlined,
  CrownTwoTone,
  DeleteOutlined,
  EditOutlined,
  MailOutlined,
  PlusOutlined,
  TeamOutlined,
  UserOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Alert,
  Breadcrumb,
  Button,
  Card,
  Empty,
  Form,
  Grid,
  Input,
  List,
  Modal,
  Select,
  Skeleton,
  Space,
  Tag,
  Typography,
} from 'antd'
import { useCallback, useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import {
  apartments,
  apartmentRole,
  type Apartment,
  type ApartmentRole,
} from '../lib/apartments'
import {
  membersApi,
  type ApartmentMemberView,
} from '../lib/members'
import { currentUser } from '../lib/auth'

const { Title, Paragraph, Text } = Typography

// Color/icon per role. Owner gets a crown; CoOwner gets a sky tag;
// Manager gets a neutral tag. These show up everywhere a member is
// rendered (list + modal + status badges).
function roleTagColor(role: ApartmentRole): string {
  switch (role) {
    case 'owner':
      return 'gold'
    case 'co_owner':
      return 'blue'
    case 'manager':
      return 'default'
  }
}

export function MembersPage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message, modal } = AntApp.useApp()
  const screens = Grid.useBreakpoint()
  const isMobile = screens.md === false

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [members, setMembers] = useState<ApartmentMemberView[] | null>(null)
  const [myRole, setMyRole] = useState<ApartmentRole | undefined>(undefined)
  const [loading, setLoading] = useState(true)

  const me = currentUser()

  const refresh = useCallback(async () => {
    if (!apartmentId) return
    setLoading(true)
    try {
      const [apt, list] = await Promise.all([
        apartments.get(apartmentId),
        membersApi.list(apartmentId),
      ])
      setApartment(apt)
      setMembers(list.members)
      setMyRole(list.myRole)
    } catch (e) {
      void message.error((e as Error).message || 'โหลดสมาชิกไม่สำเร็จ')
      navigate('/apartments')
    } finally {
      setLoading(false)
    }
  }, [apartmentId, message, navigate])

  useEffect(() => {
    void refresh()
  }, [refresh])

  // ─── Permission predicates (mirror backend canMutateRole) ────────
  const canInviteCoOwner = myRole === 'owner'
  const canInviteManager = myRole === 'owner' || myRole === 'co_owner'
  const canRemoveMember = (m: ApartmentMemberView): boolean => {
    if (m.isOwner) return false // Owner row is never removable
    if (me && m.userId === me.id) return true // self-removal always
    if (m.role === 'co_owner') return myRole === 'owner'
    if (m.role === 'manager') return myRole === 'owner' || myRole === 'co_owner'
    return false
  }
  const canChangeRole = (m: ApartmentMemberView, target: ApartmentRole): boolean => {
    if (m.isOwner) return false
    // Self-demotion ok (e.g. CoOwner → Manager). Self-promotion blocked.
    if (me && m.userId === me.id) {
      // Allow stepping down — only block promotions.
      const rankBefore = roleRank(m.role)
      const rankAfter = roleRank(target)
      if (rankAfter <= rankBefore) return true
    }
    if (target === 'co_owner') return myRole === 'owner'
    if (target === 'manager') return myRole === 'owner' || myRole === 'co_owner'
    return false
  }

  // ─── Invite modal ────────────────────────────────────────────────
  const [inviteOpen, setInviteOpen] = useState(false)
  const [inviteForm] = Form.useForm<{ email: string; role: 'co_owner' | 'manager' }>()
  const [inviting, setInviting] = useState(false)

  const handleInvite = async () => {
    let values: { email: string; role: 'co_owner' | 'manager' }
    try {
      values = await inviteForm.validateFields()
    } catch {
      return
    }
    setInviting(true)
    try {
      await membersApi.add(apartmentId, values)
      void message.success('เพิ่มสมาชิกสำเร็จ')
      setInviteOpen(false)
      inviteForm.resetFields()
      await refresh()
    } catch (e) {
      void message.error((e as Error).message || 'เพิ่มสมาชิกไม่สำเร็จ')
    } finally {
      setInviting(false)
    }
  }

  // ─── Change role + remove ────────────────────────────────────────
  const handleChangeRole = (m: ApartmentMemberView, next: ApartmentRole) => {
    if (next === 'owner') return
    modal.confirm({
      title: `ปรับบทบาท ${m.fullName}`,
      content: `เปลี่ยนเป็น "${apartmentRole.label(next)}"?`,
      okText: 'ยืนยัน',
      cancelText: 'ยกเลิก',
      onOk: async () => {
        try {
          await membersApi.updateRole(apartmentId, m.id, { role: next as 'co_owner' | 'manager' })
          void message.success('ปรับบทบาทแล้ว')
          await refresh()
        } catch (e) {
          void message.error((e as Error).message || 'ปรับบทบาทไม่สำเร็จ')
        }
      },
    })
  }

  const handleRemove = (m: ApartmentMemberView) => {
    const isMe = me && m.userId === me.id
    modal.confirm({
      title: isMe ? 'ออกจากหอพักนี้' : `ลบสมาชิก ${m.fullName}`,
      content: isMe
        ? 'คุณจะไม่สามารถเข้าถึงหอพักนี้อีก — ดำเนินการต่อ?'
        : `${m.fullName} จะไม่สามารถเข้าถึงหอพักนี้อีก — ดำเนินการต่อ?`,
      okText: 'ยืนยัน',
      okType: 'danger',
      cancelText: 'ยกเลิก',
      onOk: async () => {
        try {
          await membersApi.remove(apartmentId, m.id)
          void message.success(isMe ? 'ออกจากหอพักแล้ว' : 'ลบสมาชิกแล้ว')
          if (isMe) {
            navigate('/apartments')
            return
          }
          await refresh()
        } catch (e) {
          void message.error((e as Error).message || 'ลบสมาชิกไม่สำเร็จ')
        }
      },
    })
  }

  if (loading || !apartment) {
    return (
      <div style={{ minHeight: '100vh', background: '#f5f5f5', padding: isMobile ? 12 : 24 }}>
        <div style={{ maxWidth: 720, margin: '0 auto' }}>
          <Card>
            <Skeleton active paragraph={{ rows: 6 }} />
          </Card>
        </div>
      </div>
    )
  }

  return (
    <div style={{ minHeight: '100vh', background: '#f5f5f5', padding: isMobile ? 12 : 24 }}>
      <div style={{ maxWidth: 720, margin: '0 auto' }}>
        <Space direction="vertical" size="middle" style={{ width: '100%' }}>
          <Space wrap>
            <Button icon={<ArrowLeftOutlined />} onClick={() => navigate('/apartments')}>
              กลับ
            </Button>
            <Breadcrumb
              items={[
                { title: <Link to="/apartments">หอพัก</Link> },
                { title: apartment.name },
                { title: 'สมาชิก' },
              ]}
            />
          </Space>

          <div>
            <Title level={3} style={{ marginBottom: 4 }}>
              <TeamOutlined style={{ color: '#1677ff', marginRight: 8 }} />
              สมาชิกของหอพัก
            </Title>
            <Paragraph type="secondary" style={{ marginBottom: 0 }}>
              เพิ่ม <Text strong>เจ้าของร่วม</Text> หรือ <Text strong>ผู้จัดการ</Text> ให้เข้าถึงหอพักนี้ได้
              {!apartmentRole.canEditPrivileged(apartment) && (
                <> · ตอนนี้คุณดูได้อย่างเดียว</>
              )}
            </Paragraph>
          </div>

          {/* Permission summary banner */}
          {myRole && (
            <Alert
              type="info"
              showIcon
              message={
                <Space size={6} wrap>
                  <span>คุณคือ</span>
                  <Tag color={roleTagColor(myRole)} icon={myRole === 'owner' ? <CrownTwoTone twoToneColor="#f59e0b" /> : undefined}>
                    {apartmentRole.label(myRole)}
                  </Tag>
                </Space>
              }
              description={
                myRole === 'owner'
                  ? 'คุณสามารถเพิ่ม/ลบสมาชิกได้ทุกตำแหน่ง รวมถึงเจ้าของร่วม'
                  : myRole === 'co_owner'
                    ? 'คุณสามารถเพิ่ม/ลบ ผู้จัดการ ได้ และสามารถออกจากหอพักได้เอง'
                    : 'คุณดูรายชื่อได้ และสามารถออกจากหอพักได้เอง'
              }
            />
          )}

          {/* Invite button */}
          {(canInviteCoOwner || canInviteManager) && (
            <div style={{ textAlign: 'right' }}>
              <Button
                type="primary"
                icon={<PlusOutlined />}
                onClick={() => setInviteOpen(true)}
                style={{
                  background: 'linear-gradient(135deg, #1677ff 0%, #0958d9 100%)',
                  boxShadow: '0 4px 14px rgba(22, 119, 255, 0.35)',
                  border: 'none',
                  fontWeight: 600,
                }}
              >
                เพิ่มสมาชิก
              </Button>
            </div>
          )}

          {/* Member list */}
          <Card bordered={false} bodyStyle={{ padding: 0 }}>
            {!members || members.length === 0 ? (
              <Empty description="ยังไม่มีสมาชิก" />
            ) : (
              <List
                dataSource={members}
                rowKey={(m) => `${m.userId}-${m.role}`}
                renderItem={(m) => (
                  <List.Item
                    key={`${m.userId}-${m.role}`}
                    actions={renderMemberActions(
                      m,
                      myRole,
                      canChangeRole,
                      canRemoveMember,
                      handleChangeRole,
                      handleRemove,
                    )}
                  >
                    <List.Item.Meta
                      avatar={
                        m.isOwner ? (
                          <CrownTwoTone twoToneColor="#f59e0b" style={{ fontSize: 24 }} />
                        ) : (
                          <UserOutlined style={{ fontSize: 22, color: '#94a3b8' }} />
                        )
                      }
                      title={
                        <Space size={6} wrap>
                          <Text strong>{m.fullName}</Text>
                          <Tag color={roleTagColor(m.role)} style={{ fontSize: 11 }}>
                            {apartmentRole.label(m.role)}
                          </Tag>
                          {me && m.userId === me.id && (
                            <Tag style={{ fontSize: 11 }}>คุณ</Tag>
                          )}
                        </Space>
                      }
                      description={
                        m.email ? (
                          <Space size={4}>
                            <MailOutlined style={{ color: '#94a3b8' }} />
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              {m.email}
                            </Text>
                          </Space>
                        ) : null
                      }
                    />
                  </List.Item>
                )}
                style={{ padding: '0 16px' }}
              />
            )}
          </Card>
        </Space>
      </div>

      {/* Invite modal */}
      <Modal
        title="เพิ่มสมาชิกใหม่"
        open={inviteOpen}
        onCancel={() => setInviteOpen(false)}
        onOk={handleInvite}
        confirmLoading={inviting}
        okText="เพิ่ม"
        cancelText="ยกเลิก"
        width={480}
      >
        <Form form={inviteForm} layout="vertical" initialValues={{ role: 'manager' }}>
          <Form.Item
            name="email"
            label="อีเมลของสมาชิก"
            rules={[
              { required: true, message: 'กรุณากรอกอีเมล' },
              { type: 'email', message: 'รูปแบบอีเมลไม่ถูกต้อง' },
            ]}
            extra="ผู้ใช้ต้องมีบัญชี SabuyHor อยู่แล้ว"
          >
            <Input placeholder="manager@example.com" prefix={<MailOutlined />} />
          </Form.Item>
          <Form.Item name="role" label="บทบาท" rules={[{ required: true }]}>
            <Select
              options={[
                { value: 'manager', label: 'ผู้จัดการ — ใช้งานทั่วไป (ไม่สามารถแก้ไข LINE / ลบหอ / จัดการสมาชิก)' },
                ...(canInviteCoOwner
                  ? [{ value: 'co_owner', label: 'เจ้าของร่วม — สิทธิ์เกือบเท่าเจ้าของ ยกเว้นลบหอ' }]
                  : []),
              ]}
            />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  )
}

// ─── Helpers ──────────────────────────────────────────────────────────

function roleRank(r: ApartmentRole): number {
  switch (r) {
    case 'owner':
      return 3
    case 'co_owner':
      return 2
    case 'manager':
      return 1
  }
}

function renderMemberActions(
  m: ApartmentMemberView,
  _myRole: ApartmentRole | undefined,
  canChangeRole: (m: ApartmentMemberView, target: ApartmentRole) => boolean,
  canRemoveMember: (m: ApartmentMemberView) => boolean,
  onChangeRole: (m: ApartmentMemberView, next: ApartmentRole) => void,
  onRemove: (m: ApartmentMemberView) => void,
): React.ReactNode[] {
  const actions: React.ReactNode[] = []
  if (m.isOwner) {
    // Owner row never has actions — they're the founder.
    return actions
  }
  // Toggle button: if currently Manager and can promote → "เลื่อนเป็นเจ้าของร่วม";
  //                if currently CoOwner and can demote → "ลดเป็นผู้จัดการ".
  if (m.role === 'manager' && canChangeRole(m, 'co_owner')) {
    actions.push(
      <Button
        key="promote"
        size="small"
        type="link"
        icon={<EditOutlined />}
        onClick={() => onChangeRole(m, 'co_owner')}
      >
        เลื่อนเป็นเจ้าของร่วม
      </Button>,
    )
  }
  if (m.role === 'co_owner' && canChangeRole(m, 'manager')) {
    actions.push(
      <Button
        key="demote"
        size="small"
        type="link"
        icon={<EditOutlined />}
        onClick={() => onChangeRole(m, 'manager')}
      >
        ลดเป็นผู้จัดการ
      </Button>,
    )
  }
  if (canRemoveMember(m)) {
    actions.push(
      <Button
        key="remove"
        size="small"
        type="link"
        danger
        icon={<DeleteOutlined />}
        onClick={() => onRemove(m)}
      >
        ลบ
      </Button>,
    )
  }
  return actions
}
