import {
  RiseOutlined,
  TeamOutlined,
  ThunderboltOutlined,
  WalletOutlined,
} from '@ant-design/icons'
import { App, Card, Skeleton, Statistic, Table, Tag } from 'antd'
import { useEffect, useState } from 'react'
import { adminApi, type AdminOverview } from '../lib/admin'
import { formatThaiPhone } from '../lib/phone'

const THAI_MONTHS = [
  '',
  'ม.ค.',
  'ก.พ.',
  'มี.ค.',
  'เม.ย.',
  'พ.ค.',
  'มิ.ย.',
  'ก.ค.',
  'ส.ค.',
  'ก.ย.',
  'ต.ค.',
  'พ.ย.',
  'ธ.ค.',
]

const nf = new Intl.NumberFormat('th-TH')

function TrendChart({ data }: { data: AdminOverview['monthly'] }) {
  const max = Math.max(1, ...data.map((d) => Math.max(d.toppedUp, d.spent)))
  return (
    <div>
      <div className="mb-2 flex items-center gap-4 text-xs text-slate-500">
        <span className="flex items-center gap-1.5">
          <span className="h-2.5 w-2.5 rounded-sm bg-emerald-500" />
          เติม (เครดิต)
        </span>
        <span className="flex items-center gap-1.5">
          <span className="h-2.5 w-2.5 rounded-sm bg-sky-500" />
          ใช้ (เครดิต)
        </span>
      </div>
      <div className="flex h-44 items-end justify-between gap-3">
        {data.map((d) => (
          <div key={`${d.year}-${d.month}`} className="flex flex-1 flex-col items-center gap-1">
            <div className="flex h-36 w-full items-end justify-center gap-1">
              <div
                className="w-1/2 max-w-[18px] rounded-t bg-emerald-500"
                style={{ height: `${Math.max(2, (d.toppedUp / max) * 100)}%` }}
                title={`เติม ${nf.format(d.toppedUp)}`}
              />
              <div
                className="w-1/2 max-w-[18px] rounded-t bg-sky-500"
                style={{ height: `${Math.max(2, (d.spent / max) * 100)}%` }}
                title={`ใช้ ${nf.format(d.spent)}`}
              />
            </div>
            <span className="text-[11px] text-slate-400">{THAI_MONTHS[d.month]}</span>
          </div>
        ))}
      </div>
    </div>
  )
}

export function AdminDashboardPage() {
  const { message } = App.useApp()
  const [data, setData] = useState<AdminOverview | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let alive = true
    adminApi
      .overview()
      .then((d) => alive && setData(d))
      .catch((e) => alive && message.error(e.message ?? 'โหลดข้อมูลไม่สำเร็จ'))
      .finally(() => alive && setLoading(false))
    return () => {
      alive = false
    }
  }, [message])

  const cards = [
    {
      label: 'ผู้ใช้ใหม่เดือนนี้',
      value: data?.newUsersThisMonth ?? 0,
      icon: <RiseOutlined />,
      color: '#16a34a',
    },
    {
      label: 'ผู้ใช้ทั้งหมด',
      value: data?.totalUsers ?? 0,
      icon: <TeamOutlined />,
      color: '#1e5a8a',
    },
    {
      label: 'รายได้เดือนนี้',
      value: data?.revenueBahtMonth ?? 0,
      prefix: '฿',
      suffix: '',
      sub: `${nf.format(data?.topupCreditsMonth ?? 0)} เครดิต`,
      icon: <WalletOutlined />,
      color: '#0f766e',
    },
    {
      label: 'เครดิตที่ใช้เดือนนี้',
      value: data?.creditsSpentMonth ?? 0,
      icon: <ThunderboltOutlined />,
      color: '#d97706',
    },
  ]

  return (
    <div className="space-y-5">
      <h1 className="text-xl font-semibold text-slate-800">ภาพรวมระบบ</h1>

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        {cards.map((c) => (
          <Card key={c.label} size="small" className="!rounded-xl">
            {loading ? (
              <Skeleton active paragraph={false} title={{ width: '70%' }} />
            ) : (
              <>
                <div className="mb-1 flex items-center gap-2 text-xs text-slate-500">
                  <span style={{ color: c.color }}>{c.icon}</span>
                  {c.label}
                </div>
                <Statistic
                  value={c.value}
                  prefix={c.prefix}
                  valueStyle={{ fontSize: 24, fontWeight: 600, color: '#1f2937' }}
                  formatter={(v) => nf.format(Number(v))}
                />
                {c.sub && <div className="mt-0.5 text-[11px] text-slate-400">{c.sub}</div>}
              </>
            )}
          </Card>
        ))}
      </div>

      <Card title="เติมเงิน vs การใช้เครดิต (6 เดือน)" className="!rounded-xl">
        {loading || !data ? (
          <Skeleton active />
        ) : (
          <TrendChart data={data.monthly} />
        )}
      </Card>

      <Card title="เติมเงินล่าสุด" className="!rounded-xl">
        <Table
          rowKey="id"
          size="small"
          loading={loading}
          dataSource={data?.recentTopups ?? []}
          pagination={false}
          locale={{ emptyText: 'ยังไม่มีรายการเติมเงิน' }}
          columns={[
            {
              title: 'เวลา',
              dataIndex: 'createdAt',
              render: (v: string) =>
                new Date(v).toLocaleString('th-TH', {
                  day: 'numeric',
                  month: 'short',
                  hour: '2-digit',
                  minute: '2-digit',
                }),
            },
            {
              title: 'ผู้ใช้',
              dataIndex: 'userName',
              render: (v: string, r) => (
                <div>
                  <div>{v || '—'}</div>
                  <div className="text-[11px] text-slate-400">{formatThaiPhone(r.userPhone)}</div>
                </div>
              ),
            },
            {
              title: 'จำนวนเงิน',
              dataIndex: 'baht',
              align: 'right',
              render: (v?: number) => (v ? `฿${nf.format(v)}` : '—'),
            },
            {
              title: 'เครดิต',
              dataIndex: 'amount',
              align: 'right',
              render: (v: number) => (
                <Tag color="green">+{nf.format(v)}</Tag>
              ),
            },
          ]}
        />
      </Card>
    </div>
  )
}
