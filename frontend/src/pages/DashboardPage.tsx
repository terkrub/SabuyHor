import {
  AppstoreOutlined,
  ArrowRightOutlined,
  LineChartOutlined,
  SafetyCertificateOutlined,
  TeamOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Col,
  Empty,
  Row,
  Skeleton,
  Space,
  Statistic,
  Typography,
} from 'antd'
import type { ReactNode } from 'react'
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { apartments, type Apartment } from '../lib/apartments'
import { currentUser, refreshProfile } from '../lib/auth'
import type { StoredUser } from '../lib/authStorage'

const { Title, Paragraph, Text } = Typography

type Feature = { icon: ReactNode; title: string; desc: string }

const features: Feature[] = [
  {
    icon: <AppstoreOutlined className="text-2xl text-[#1e5a8a]" />,
    title: 'จัดการห้องพัก',
    desc: 'ติดตามห้องว่าง/ไม่ว่าง และผังห้องในหอพักของคุณ',
  },
  {
    icon: <TeamOutlined className="text-2xl text-[#0f766e]" />,
    title: 'ข้อมูลผู้เช่า',
    desc: 'บันทึกสัญญา ข้อมูลติดต่อ และประวัติการอยู่อาศัย',
  },
  {
    icon: <LineChartOutlined className="text-2xl text-[#1e5a8a]" />,
    title: 'สรุปรายได้',
    desc: 'ดูรายได้ ค่าเช่า ค่าน้ำค่าไฟ และยอดค้างชำระ',
  },
  {
    icon: <SafetyCertificateOutlined className="text-2xl text-[#0f766e]" />,
    title: 'ปลอดภัย',
    desc: 'แยกข้อมูลตามเจ้าของหอพัก เข้าถึงเฉพาะบัญชีคุณเท่านั้น',
  },
]

export function DashboardPage() {
  const { message } = AntApp.useApp()
  const [user, setUser] = useState<StoredUser | null>(currentUser())
  const [items, setItems] = useState<Apartment[] | null>(null)

  useEffect(() => {
    let alive = true
    apartments
      .list()
      .then((list) => {
        if (alive) setItems(list)
      })
      .catch(() => {
        if (alive) {
          setItems([])
          void message.error('โหลดข้อมูลหอพักไม่สำเร็จ')
        }
      })
    refreshProfile()
      .then((u) => {
        if (alive) setUser(u)
      })
      .catch(() => {
        /* silent */
      })
    return () => {
      alive = false
    }
  }, [message])

  const totalRooms =
    items?.reduce((acc, a) => acc + (a.totalRooms ?? 0), 0) ?? 0

  return (
    <div className="space-y-8">
      <section>
        <Title level={2} className="!mb-2">
          สวัสดี {user?.fullName ?? 'เจ้าของหอพัก'} 
        </Title>
        <Paragraph className="!mb-0 text-slate-600">
          นี่คือภาพรวมของหอพักที่คุณเป็นเจ้าของและเครดิตที่ใช้ได้ในระบบ
        </Paragraph>
      </section>

      <section>
        <Row gutter={[16, 16]}>
          <Col xs={24} sm={12} lg={8}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              <Statistic
                title="เครดิตคงเหลือ"
                value={user?.credits ?? 0}
                valueStyle={{ color: '#0f766e' }}
                prefix={<ThunderboltOutlined />}
              />
              <Text type="secondary" className="!text-xs">
                ใช้สำหรับฟีเจอร์ SaaS เช่น SMS แจ้งเตือน, ออกบิล ฯลฯ
              </Text>
            </Card>
          </Col>
          <Col xs={24} sm={12} lg={8}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              <Statistic
                title="หอพักที่เป็นเจ้าของ"
                value={items?.length ?? 0}
                prefix={<AppstoreOutlined />}
              />
              <Link to="/apartments">
                <Button type="link" className="!px-0">
                  จัดการหอพัก <ArrowRightOutlined />
                </Button>
              </Link>
            </Card>
          </Col>
          <Col xs={24} sm={24} lg={8}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              <Statistic
                title="จำนวนห้องรวม"
                value={totalRooms}
                prefix={<TeamOutlined />}
              />
              <Text type="secondary" className="!text-xs">
                รวมจำนวนห้องของทุกหอพักที่คุณเป็นเจ้าของ
              </Text>
            </Card>
          </Col>
        </Row>
      </section>

      <section>
        <div className="mb-4 flex items-center justify-between">
          <Title level={4} className="!mb-0">
            หอพักล่าสุดของฉัน
          </Title>
          <Link to="/apartments">
            <Button type="primary">จัดการหอพัก</Button>
          </Link>
        </div>

        {items === null ? (
          <Card className="border-sky-900/10">
            <Skeleton active paragraph={{ rows: 2 }} />
          </Card>
        ) : items.length === 0 ? (
          <Card className="border-sky-900/10">
            <Empty
              description="ยังไม่มีหอพัก — เริ่มต้นโดยการเพิ่มหอพักแรกของคุณ"
            >
              <Link to="/apartments">
                <Button type="primary">เพิ่มหอพัก</Button>
              </Link>
            </Empty>
          </Card>
        ) : (
          <Row gutter={[16, 16]}>
            {items.slice(0, 3).map((a) => (
              <Col xs={24} md={12} lg={8} key={a.id}>
                <Card
                  className="h-full border-sky-900/10 shadow-sm"
                  title={a.name}
                  extra={
                    <Text type="secondary" className="!text-xs">
                      {a.totalRooms} ห้อง
                    </Text>
                  }
                >
                  <Paragraph
                    className="!mb-1 text-sm text-slate-600"
                    ellipsis={{ rows: 2 }}
                  >
                    {a.address || 'ยังไม่ได้ระบุที่อยู่'}
                  </Paragraph>
                  {a.description ? (
                    <Paragraph
                      className="!mb-0 text-xs text-slate-500"
                      ellipsis={{ rows: 2 }}
                    >
                      {a.description}
                    </Paragraph>
                  ) : null}
                </Card>
              </Col>
            ))}
          </Row>
        )}
      </section>

      <section>
        <Title level={4} className="!mb-4">
          ฟีเจอร์ที่ช่วยให้งานคุณง่ายขึ้น
        </Title>
        <Row gutter={[16, 16]}>
          {features.map((f) => (
            <Col xs={24} sm={12} lg={6} key={f.title}>
              <Card
                className="h-full border-sky-900/10 shadow-sm transition-shadow hover:shadow-md"
                styles={{ body: { padding: 20 } }}
              >
                <Space direction="vertical" size={4}>
                  {f.icon}
                  <div className="font-semibold text-slate-800">{f.title}</div>
                  <Paragraph className="!mb-0 text-sm text-slate-600">
                    {f.desc}
                  </Paragraph>
                </Space>
              </Card>
            </Col>
          ))}
        </Row>
      </section>
    </div>
  )
}
