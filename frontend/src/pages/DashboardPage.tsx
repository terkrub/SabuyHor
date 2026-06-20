import {
  AppstoreOutlined,
  ArrowDownOutlined,
  ArrowRightOutlined,
  ArrowUpOutlined,
  BankOutlined,
  DollarCircleOutlined,
  HomeOutlined,
  LineChartOutlined,
  SafetyCertificateOutlined,
  TeamOutlined,
  ThunderboltOutlined,
  UnlockOutlined,
  WalletOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Col,
  Empty,
  Grid,
  Row,
  Select,
  Skeleton,
  Space,
  Statistic,
  Table,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import dayjs from 'dayjs'
import type { ReactNode } from 'react'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { apartments, type Apartment } from '../lib/apartments'
import { currentUser, refreshProfile } from '../lib/auth'
import type { StoredUser } from '../lib/authStorage'
import { finance, type FinanceSummary, type MonthlyBucket } from '../lib/finance'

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

const MONTH_LABELS = [
  'มกราคม',
  'กุมภาพันธ์',
  'มีนาคม',
  'เมษายน',
  'พฤษภาคม',
  'มิถุนายน',
  'กรกฎาคม',
  'สิงหาคม',
  'กันยายน',
  'ตุลาคม',
  'พฤศจิกายน',
  'ธันวาคม',
]

const thb = new Intl.NumberFormat('th-TH', {
  style: 'currency',
  currency: 'THB',
  maximumFractionDigits: 2,
})

export function DashboardPage() {
  const { message } = AntApp.useApp()
  const navigate = useNavigate()
  const screens = Grid.useBreakpoint()
  const isMobile = screens.md === false
  const [user, setUser] = useState<StoredUser | null>(currentUser())
  const [items, setItems] = useState<Apartment[] | null>(null)
  const [year, setYear] = useState<number>(dayjs().year())
  const [summary, setSummary] = useState<FinanceSummary | null>(null)
  // Derived loading state — avoids setState-in-effect by treating "summary
  // is stale or missing" as the single source of truth.
  const summaryLoading = summary === null || summary.year !== year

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

  useEffect(() => {
    let alive = true
    finance
      .summary(year)
      .then((s) => {
        if (alive) setSummary(s)
      })
      .catch(() => {
        if (alive) void message.error('โหลดสรุปการเงินไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [year, message])

  const yearOptions = useMemo(() => {
    const current = dayjs().year()
    const start = current - 4
    const end = current + 1
    return Array.from({ length: end - start + 1 }, (_, i) => start + i).map(
      (y) => ({ value: y, label: `${y + 543} (${y})` }),
    )
  }, [])

  // Convenient aliases with safe defaults.
  const income = summary?.income ?? 0
  const expense = summary?.expense ?? 0
  const balance = summary?.balance ?? 0
  const outstanding = summary?.outstanding ?? 0
  const vacantRooms = summary?.vacantRooms ?? 0
  const totalRooms = summary?.totalRooms ?? 0

  const monthly = summary?.monthly ?? []

  const monthlyColumns: ColumnsType<MonthlyBucket & { label: string }> = [
    {
      title: 'เดือน',
      dataIndex: 'label',
      key: 'label',
      width: 140,
      render: (v: string) => <span className="font-medium text-slate-700">{v}</span>,
    },
    {
      title: 'รายรับ',
      dataIndex: 'income',
      key: 'income',
      align: 'right',
      render: (v: number) =>
        v > 0 ? (
          <span className="text-emerald-700">{thb.format(v)}</span>
        ) : (
          <span className="text-slate-300">—</span>
        ),
    },
    {
      title: 'รายจ่าย',
      dataIndex: 'expense',
      key: 'expense',
      align: 'right',
      render: (v: number) =>
        v > 0 ? (
          <span className="text-rose-600">{thb.format(v)}</span>
        ) : (
          <span className="text-slate-300">—</span>
        ),
    },
    {
      title: 'ค้างชำระ',
      dataIndex: 'outstanding',
      key: 'outstanding',
      align: 'right',
      render: (v: number) =>
        v > 0 ? (
          <span className="text-amber-600">{thb.format(v)}</span>
        ) : (
          <span className="text-slate-300">—</span>
        ),
    },
    {
      title: 'คงเหลือ',
      dataIndex: 'net',
      key: 'net',
      align: 'right',
      render: (v: number) => (
        <span
          className={
            v > 0
              ? 'font-semibold text-emerald-700'
              : v < 0
                ? 'font-semibold text-rose-600'
                : 'text-slate-400'
          }
        >
          {thb.format(v)}
        </span>
      ),
    },
  ]

  const monthlyRows = monthly.map((m) => ({
    ...m,
    label: MONTH_LABELS[m.month - 1] ?? String(m.month),
  }))

  return (
    <div className="space-y-8">
      <section className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <Title level={2} className="!mb-2 font-display">
            แดชบอร์ดรวม
          </Title>
          <Paragraph className="!mb-0 text-slate-600">
            ภาพรวมการเงินและสถานะทุกหอพัก ·{' '}
            <Text strong>สวัสดี {user?.fullName ?? 'เจ้าของหอพัก'}</Text>
          </Paragraph>
        </div>
        <Select
          value={year}
          onChange={setYear}
          options={yearOptions}
          size={isMobile ? 'middle' : 'large'}
          className="!min-w-[160px]"
        />
      </section>

      {/* account + inventory quick stats */}
      <section>
        <Row gutter={[16, 16]}>
          <Col xs={24} sm={12} lg={6}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              <Statistic
                title="เครดิตคงเหลือ"
                value={user?.credits ?? 0}
                valueStyle={{ color: '#0f766e' }}
                prefix={<ThunderboltOutlined />}
              />
              <Text type="secondary" className="!text-xs">
                ใช้สำหรับฟีเจอร์ SaaS เช่น SMS, ออกบิล
              </Text>
            </Card>
          </Col>
          <Col xs={24} sm={12} lg={6}>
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
          <Col xs={24} sm={12} lg={6}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              <Statistic
                title="จำนวนห้องรวม"
                value={totalRooms}
                prefix={<HomeOutlined />}
              />
              <Text type="secondary" className="!text-xs">
                รวมทุกหอพักที่คุณเป็นเจ้าของ
              </Text>
            </Card>
          </Col>
          <Col xs={24} sm={12} lg={6}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              <Statistic
                title="ห้องว่าง"
                value={vacantRooms}
                valueStyle={{ color: '#1e5a8a' }}
                prefix={<UnlockOutlined />}
                suffix={
                  <span className="text-sm font-normal text-slate-400">
                    / {totalRooms}
                  </span>
                }
              />
              <Text type="secondary" className="!text-xs">
                มีผู้เช่าแล้ว {Math.max(0, totalRooms - vacantRooms)} ห้อง
              </Text>
            </Card>
          </Col>
        </Row>
      </section>

      {/* Row 1 — The 5 finance KPIs matching user's mock-up */}
      <section>
        <Row gutter={[16, 16]}>
          <Col xs={24} sm={12} lg={8} xl={5}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              {summaryLoading ? (
                <Skeleton active paragraph={{ rows: 1 }} />
              ) : (
                <Statistic
                  title="รายรับที่ชำระแล้ว"
                  value={income}
                  precision={2}
                  suffix="บาท"
                  valueStyle={{ color: '#0f766e' }}
                  prefix={<ArrowUpOutlined />}
                  formatter={(v) => Number(v).toLocaleString('th-TH')}
                />
              )}
            </Card>
          </Col>
          <Col xs={24} sm={12} lg={8} xl={5}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              {summaryLoading ? (
                <Skeleton active paragraph={{ rows: 1 }} />
              ) : (
                <Statistic
                  title="รายจ่าย"
                  value={expense}
                  precision={2}
                  suffix="บาท"
                  valueStyle={{ color: '#c2410c' }}
                  prefix={<ArrowDownOutlined />}
                  formatter={(v) => Number(v).toLocaleString('th-TH')}
                />
              )}
            </Card>
          </Col>
          <Col xs={24} sm={12} lg={8} xl={5}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              {summaryLoading ? (
                <Skeleton active paragraph={{ rows: 1 }} />
              ) : (
                <Statistic
                  title="คงเหลือ"
                  value={balance}
                  precision={2}
                  suffix="บาท"
                  valueStyle={{ color: balance >= 0 ? '#1e5a8a' : '#c2410c' }}
                  prefix={<WalletOutlined />}
                  formatter={(v) => Number(v).toLocaleString('th-TH')}
                />
              )}
            </Card>
          </Col>
          <Col xs={24} sm={12} lg={12} xl={4}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              <Statistic
                title="จำนวนห้องว่าง"
                value={vacantRooms}
                valueStyle={{ color: '#1e5a8a' }}
                prefix={<UnlockOutlined />}
                suffix={
                  <span className="text-sm font-normal text-slate-400">
                    / {totalRooms} ห้อง
                  </span>
                }
              />
            </Card>
          </Col>
          <Col xs={24} sm={12} lg={12} xl={5}>
            <Card className="h-full border-sky-900/10 shadow-sm">
              {summaryLoading ? (
                <Skeleton active paragraph={{ rows: 1 }} />
              ) : (
                <Statistic
                  title="ค้างชำระ"
                  value={outstanding}
                  precision={2}
                  suffix="บาท"
                  valueStyle={{ color: '#b45309' }}
                  prefix={<DollarCircleOutlined />}
                  formatter={(v) => Number(v).toLocaleString('th-TH')}
                />
              )}
            </Card>
          </Col>
        </Row>
      </section>

      {/* Row 2 — monthly breakdown */}
      <section>
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <BankOutlined className="text-xl text-[#0f766e]" />
            <Title level={4} className="!mb-0">
              สรุปรายเดือนปี {year + 543}
            </Title>
          </div>
          <Text type="secondary" className="!text-xs">
            เพิ่มรายการรายรับ/รายจ่ายแบบกำหนดเองได้ที่หน้า "การเงิน" ของแต่ละหอพัก
          </Text>
        </div>

        <Card
          className="border-sky-900/10 shadow-sm"
          styles={isMobile ? { body: { padding: 8 } } : undefined}
        >
          {isMobile ? (
            summaryLoading ? (
              <Skeleton active paragraph={{ rows: 6 }} />
            ) : monthlyRows.length === 0 ? (
              <div className="py-6 text-center text-sm text-slate-400">ยังไม่มีข้อมูล</div>
            ) : (
              <div className="divide-y divide-slate-100">
                {monthlyRows.map((m) => (
                  <div
                    key={m.month}
                    className="flex items-center justify-between gap-2 px-2 py-2.5"
                  >
                    <span className="min-w-[64px] font-medium text-slate-700">
                      {m.label}
                    </span>
                    <span className="flex flex-1 items-center justify-end gap-3 text-xs">
                      {m.income > 0 && (
                        <span className="text-emerald-700">+{thb.format(m.income)}</span>
                      )}
                      {m.expense > 0 && (
                        <span className="text-rose-600">−{thb.format(m.expense)}</span>
                      )}
                      <span
                        className={`min-w-[80px] text-right font-semibold ${
                          m.net > 0
                            ? 'text-emerald-700'
                            : m.net < 0
                              ? 'text-rose-600'
                              : 'text-slate-400'
                        }`}
                      >
                        {thb.format(m.net)}
                      </span>
                    </span>
                  </div>
                ))}
              </div>
            )
          ) : (
            <Table<MonthlyBucket & { label: string }>
              dataSource={monthlyRows}
              columns={monthlyColumns}
              rowKey="month"
              loading={summaryLoading}
              pagination={false}
              size="small"
            />
          )}
        </Card>
      </section>


      {/* Row 4 — Recent apartments with quick link to finance */}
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
            <Empty description="ยังไม่มีหอพัก — เริ่มต้นโดยการเพิ่มหอพักแรกของคุณ">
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
                  hoverable
                  onClick={() => navigate(`/apartments/${a.id}`)}
                  className="h-full cursor-pointer border-slate-200 shadow-sm transition-shadow hover:shadow-md"
                  title={
                    <Space>
                      <HomeOutlined className="text-[#1e5a8a]" />
                      <span>{a.name}</span>
                    </Space>
                  }
                  actions={[
                    <Button
                      key="open"
                      type="text"
                      className="!font-medium !text-[#1e5a8a]"
                      icon={<ArrowRightOutlined />}
                      onClick={(e) => {
                        e.stopPropagation()
                        navigate(`/apartments/${a.id}`)
                      }}
                    >
                      เปิดหอพัก
                    </Button>,
                    <Button
                      key="fin"
                      type="text"
                      icon={<DollarCircleOutlined />}
                      onClick={(e) => {
                        e.stopPropagation()
                        navigate(`/apartments/${a.id}/finance`)
                      }}
                    >
                      การเงิน
                    </Button>,
                  ]}
                >
                  <div className="space-y-3">
                    <div className="flex items-center justify-between text-sm">
                      <span className="text-slate-500">ห้องทั้งหมด</span>
                      <span className="font-semibold text-slate-800">
                        {a.totalRooms}
                      </span>
                    </div>
                    <div className="flex items-center justify-between text-sm">
                      <span className="text-slate-500">ห้องว่าง</span>
                      <span className="font-semibold text-[#1e5a8a]">
                        {a.availableRooms}
                      </span>
                    </div>
                    <div className="flex items-center justify-between rounded-lg bg-slate-50 px-3 py-2 text-xs">
                      <div>
                        <div className="text-slate-500">ค่าเช่า/ห้อง</div>
                        <div className="font-semibold text-slate-800">
                          {a.monthlyRate > 0 ? thb.format(a.monthlyRate) : '—'}
                        </div>
                      </div>
                      <div className="text-right">
                        <div className="text-slate-500">ไฟ/น้ำ</div>
                        <div className="font-semibold text-slate-800">
                          {a.electricRate > 0 ? a.electricRate : '—'} /{' '}
                          {a.waterRate > 0 ? a.waterRate : '—'}
                        </div>
                      </div>
                    </div>
                  </div>
                </Card>
              </Col>
            ))}
          </Row>
        )}
      </section>

      {/* Row 5 — Features */}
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
