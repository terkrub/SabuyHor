import {
  ApartmentOutlined,
  ArrowRightOutlined,
  ClockCircleOutlined,
  EditOutlined,
  EnvironmentOutlined,
  FileProtectOutlined,
  FileTextOutlined,
  HomeOutlined,
  LineChartOutlined,
  LogoutOutlined,
  MessageOutlined,
  RiseOutlined,
  WalletOutlined,
} from '@ant-design/icons'
import { App as AntApp, Button, Card, Empty, Skeleton, Tag } from 'antd'
import dayjs from 'dayjs'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { apartmentRole } from '../lib/apartments'
import {
  billsApi,
  billTemplateApi,
  type Bill,
} from '../lib/billTemplate'
import { finance, type ApartmentFinanceSummary } from '../lib/finance'
import { useApartmentCtx } from '../lib/layoutCtx'
import { leaseContractsApi } from '../lib/leaseContract'
import { lineSettingsApi, type LineSettings } from '../lib/lineSettings'
import { moveOutRequestsApi } from '../lib/moveOutRequests'

const thb = new Intl.NumberFormat('th-TH', {
  style: 'currency',
  currency: 'THB',
  maximumFractionDigits: 0,
})
const thbUnit = new Intl.NumberFormat('th-TH', {
  style: 'currency',
  currency: 'THB',
  maximumFractionDigits: 2,
})

const MONTH_TH = [
  'ม.ค.', 'ก.พ.', 'มี.ค.', 'เม.ย.', 'พ.ค.', 'มิ.ย.',
  'ก.ค.', 'ส.ค.', 'ก.ย.', 'ต.ค.', 'พ.ย.', 'ธ.ค.',
]

function Metric({
  icon,
  label,
  value,
  accent,
  accentBg,
  suffix,
  sub,
  onClick,
}: {
  icon: ReactNode
  label: string
  value: string
  accent: string
  accentBg: string
  suffix?: string
  sub?: string
  onClick?: () => void
}) {
  // Spans (not divs) so the markup stays valid inside the clickable
  // <button> variant — buttons only allow phrasing content.
  const body = (
    <>
      <span className="flex items-center gap-2.5">
        <span
          className="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-xl text-[17px]"
          style={{ backgroundColor: accentBg, color: accent }}
        >
          {icon}
        </span>
        <span className="text-xs font-medium text-slate-500">{label}</span>
      </span>
      <span
        className="font-display tnum mt-3 block text-[26px] font-semibold leading-none"
        style={{ color: accent }}
      >
        {value}
        {suffix && <span className="ml-1 text-sm font-normal text-slate-400">{suffix}</span>}
      </span>
      {sub && <span className="mt-1.5 block text-[11px] text-slate-400">{sub}</span>}
    </>
  )
  const cardClass = 'rounded-2xl border border-slate-200 bg-white p-4 shadow-sm transition-shadow hover:shadow-md'
  if (onClick) {
    return (
      <button
        type="button"
        onClick={onClick}
        className={`sbh-focus ${cardClass} cursor-pointer text-left`}
      >
        {body}
      </button>
    )
  }
  return <div className={cardClass}>{body}</div>
}

function billStatusTag(b: Bill) {
  if (b.status === 'void') return <Tag>ยกเลิก</Tag>
  if (b.status === 'paid') return <Tag color="green">ชำระแล้ว</Tag>
  if ((b.daysOverdue ?? 0) > 0)
    return <Tag color="red">เกินกำหนด {b.daysOverdue} วัน</Tag>
  return <Tag color="gold">ค้างชำระ</Tag>
}

export function ApartmentOverviewPage() {
  const { message } = AntApp.useApp()
  const navigate = useNavigate()
  const { apartment } = useApartmentCtx()
  const year = dayjs().year()

  const apartmentId = apartment?.id ?? ''

  // One keyed snapshot per apartment — `forId` lets us treat "data is for a
  // different apartment" as the loading signal, so switching apartments shows
  // skeletons again without a synchronous reset inside the effect.
  const [data, setData] = useState<{
    forId: string
    summary: ApartmentFinanceSummary | null
    bills: Bill[]
    pendingMoveOuts: number
    leasesEndingSoon: number
    line: LineSettings | null
    minItems: { label: string; minCharge: number }[]
  } | null>(null)

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    Promise.all([
      finance.apartmentSummary(apartmentId, year).catch(() => null),
      billsApi.list(apartmentId).catch(() => [] as Bill[]),
      moveOutRequestsApi.list(apartmentId, 'pending').catch(() => []),
      lineSettingsApi.fetch(apartmentId).catch(() => null),
      billTemplateApi.fetch(apartmentId).catch(() => null),
      leaseContractsApi
        .list(apartmentId, { endingWithinDays: 30 })
        .catch(() => ({ contracts: [], endingSoonCount: 0 })),
    ]).then(([summary, bills, moveOuts, line, template, leases]) => {
      if (!alive) return
      if (!summary) void message.error('โหลดสรุปการเงินไม่สำเร็จ')
      // Minimum charges live on the bill-template items (e.g. ค่าน้ำขั้นต่ำ).
      const minItems = (template?.items ?? [])
        .filter((i) => i.minCharge != null && i.minCharge > 0)
        .map((i) => ({ label: i.label, minCharge: i.minCharge as number }))
      setData({
        forId: apartmentId,
        summary,
        bills,
        pendingMoveOuts: moveOuts.length,
        leasesEndingSoon: leases.endingSoonCount,
        line,
        minItems,
      })
    })
    return () => {
      alive = false
    }
  }, [apartmentId, year, message])

  const loading = !data || data.forId !== apartmentId
  const summary = data?.summary ?? null
  const pendingMoveOuts = data?.pendingMoveOuts ?? 0
  const leasesEndingSoon = data?.leasesEndingSoon ?? 0
  const line = data?.line ?? null
  const minItems = data?.minItems ?? []

  const recentBills = useMemo(() => {
    if (loading || !data) return null
    return [...data.bills]
      .sort((a, b) => (a.createdAt < b.createdAt ? 1 : -1))
      .slice(0, 5)
  }, [loading, data])

  if (!apartment) return <Skeleton active />

  const occupied = Math.max(0, apartment.totalRooms - apartment.availableRooms)
  const occupancy =
    apartment.totalRooms > 0 ? Math.round((occupied / apartment.totalRooms) * 100) : 0
  const ringColor =
    apartment.totalRooms === 0
      ? '#94a3b8'
      : occupancy >= 80
        ? '#0f766e'
        : occupancy >= 50
          ? '#d97706'
          : '#e11d48'

  const lineReady = line ? line.hasAccessToken && line.hasChannelSecret : null
  const canEdit = apartmentRole.canEditPrivileged(apartment)
  const roleLabel = apartmentRole.label(apartment.myRole)

  const C = 2 * Math.PI * 34
  const dash = (occupancy / 100) * C

  const pendingBillCount = data
    ? data.bills.filter((b) => b.status === 'pending').length
    : 0
  const balance = summary?.balance ?? 0

  const quickActions = [
    {
      label: 'สร้างบิลรายเดือน',
      icon: <FileTextOutlined />,
      to: `/apartments/${apartmentId}/bill-template?tab=generate`,
    },
    {
      label: 'จัดการห้องพัก',
      icon: <ApartmentOutlined />,
      to: `/apartments/${apartmentId}/rooms`,
    },
    {
      label: 'บันทึกรายรับ-จ่าย',
      icon: <WalletOutlined />,
      to: `/apartments/${apartmentId}/finance`,
    },
    {
      label: 'ตั้งค่า LINE',
      icon: <MessageOutlined />,
      to: `/apartments/${apartmentId}/line-settings`,
    },
  ]

  return (
    <div className="space-y-6">
      {/* Hero — branded band that anchors the apartment workspace */}
      <div
        className="relative overflow-hidden rounded-2xl p-5 text-white shadow-sm sm:p-6"
        style={{
          background:
            'linear-gradient(135deg, #0e3052 0%, #14507e 55%, #0f6b6b 100%)',
        }}
      >
        {/* faint corner glow for depth */}
        <div
          className="pointer-events-none absolute -right-16 -top-20 h-56 w-56 rounded-full opacity-20"
          style={{ background: 'radial-gradient(circle, #e9b949 0%, transparent 70%)' }}
        />
        <div className="relative flex flex-col gap-5 sm:flex-row sm:items-center sm:justify-between">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="font-display !m-0 truncate text-2xl font-semibold text-white sm:text-[28px]">
                {apartment.name}
              </h1>
              {roleLabel && (
                <span className="rounded-full bg-white/15 px-2.5 py-0.5 text-xs text-white/90">
                  {roleLabel}
                </span>
              )}
              {lineReady !== null && (
                <span className="inline-flex items-center gap-1.5 rounded-full bg-white/12 px-2.5 py-0.5 text-xs text-white/90">
                  <span
                    className="h-1.5 w-1.5 rounded-full"
                    style={{
                      backgroundColor: !lineReady
                        ? '#cbd5e1'
                        : line?.enabled
                          ? '#34d399'
                          : '#fbbf24',
                    }}
                  />
                  {!lineReady ? 'LINE ยังไม่ตั้งค่า' : line?.enabled ? 'LINE พร้อมใช้งาน' : 'LINE ปิดอยู่'}
                </span>
              )}
            </div>
            {apartment.address && (
              <div className="mt-2 flex items-center gap-1.5 text-sm text-white/70">
                <EnvironmentOutlined />
                <span className="truncate">{apartment.address}</span>
              </div>
            )}
            {canEdit && (
              <button
                onClick={() => navigate(`/apartments?edit=${apartmentId}`)}
                className="sbh-focus mt-3 inline-flex items-center gap-1.5 rounded-full border border-white/25 px-3 py-1 text-xs text-white/85 transition-colors hover:bg-white/10"
              >
                <EditOutlined /> แก้ไขข้อมูลหอพัก
              </button>
            )}
          </div>

          {/* Occupancy ring — in its own inset panel so it never crowds the title */}
          <div className="flex flex-shrink-0 items-center gap-4 rounded-2xl bg-white/[0.08] px-5 py-3.5">
            <svg width="84" height="84" viewBox="0 0 92 92" role="img" aria-label={`เข้าพัก ${occupancy}%`}>
              <circle cx="46" cy="46" r="34" fill="none" stroke="rgba(255,255,255,0.18)" strokeWidth="9" />
              <circle
                cx="46"
                cy="46"
                r="34"
                fill="none"
                stroke={ringColor}
                strokeWidth="9"
                strokeLinecap="round"
                strokeDasharray={`${dash} ${C}`}
                transform="rotate(-90 46 46)"
              />
              <text
                x="46"
                y="51"
                textAnchor="middle"
                className="font-display"
                fontSize="20"
                fontWeight="600"
                fill="#ffffff"
              >
                {occupancy}%
              </text>
            </svg>
            <div className="text-sm">
              <div className="text-white/65">อัตราการเข้าพัก</div>
              <div className="font-display tnum text-lg font-semibold text-white">
                {occupied}/{apartment.totalRooms} ห้อง
              </div>
              <div className="text-xs text-white/55">ว่าง {apartment.availableRooms} ห้อง</div>
            </div>
          </div>
        </div>
      </div>

      {/* KPI row */}
      <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
        {loading ? (
          Array.from({ length: 4 }).map((_, i) => (
            <Card key={i} className="border-slate-200"><Skeleton active paragraph={{ rows: 1 }} /></Card>
          ))
        ) : (
          <>
            <Metric
              icon={<RiseOutlined />}
              accent="#0f766e"
              accentBg="#e6f4ef"
              label={`เก็บได้ปี ${year + 543}`}
              value={thb.format(summary?.income ?? 0)}
              sub="รายรับที่ชำระแล้ว"
              // Year figure → finance page in year scope.
              onClick={() => navigate(`/apartments/${apartmentId}/finance?scope=year`)}
            />
            <Metric
              icon={<ClockCircleOutlined />}
              accent="#b45309"
              accentBg="#fdf1e3"
              label="ค้างชำระ"
              value={thb.format(summary?.outstanding ?? 0)}
              sub={pendingBillCount > 0 ? `${pendingBillCount} บิลรอชำระ` : 'ยอดที่ยังไม่ได้รับ'}
              // period=all so the list shows every unpaid bill across all
              // months — matching this card's all-periods count.
              onClick={() => navigate(`/apartments/${apartmentId}/bills?status=pending&period=all`)}
            />
            <Metric
              icon={<HomeOutlined />}
              accent="#1e5a8a"
              accentBg="#e8f1fa"
              label="ห้องว่าง"
              value={String(apartment.availableRooms)}
              suffix={`/ ${apartment.totalRooms}`}
              sub={`เข้าพักแล้ว ${occupied} ห้อง`}
              onClick={() => navigate(`/apartments/${apartmentId}/rooms?filter=vacant`)}
            />
            <Metric
              icon={<LineChartOutlined />}
              accent={balance >= 0 ? '#0f766e' : '#e11d48'}
              accentBg={balance >= 0 ? '#e6f4ef' : '#fdecef'}
              label="คงเหลือสุทธิ"
              value={thb.format(balance)}
              sub="รายรับ − รายจ่าย"
              // Balance is the year's income − expense → same year view.
              onClick={() => navigate(`/apartments/${apartmentId}/finance?scope=year`)}
            />
          </>
        )}
      </div>

      {/* Quick actions */}
      <div>
        <div className="mb-2 text-sm font-medium text-slate-600">ทางลัด</div>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          {quickActions.map((a) => (
            <button
              key={a.label}
              onClick={() => navigate(a.to)}
              className="sbh-focus group flex items-center gap-3 rounded-2xl border border-slate-200 bg-white p-4 text-left shadow-sm transition-colors hover:border-[#1e5a8a]/40 hover:bg-sky-50/40"
            >
              <span className="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-xl bg-sky-50 text-lg text-[#1e5a8a]">
                {a.icon}
              </span>
              <span className="text-sm font-medium text-slate-700">{a.label}</span>
            </button>
          ))}
        </div>
      </div>

      {/* Pending move-out alert */}
      {pendingMoveOuts > 0 && (
        <button
          onClick={() => navigate(`/apartments/${apartmentId}/move-out-requests`)}
          className="sbh-focus flex w-full items-center gap-3 rounded-2xl border border-amber-200 bg-amber-50 px-4 py-3 text-left"
        >
          <LogoutOutlined className="text-lg text-amber-600" />
          <span className="flex-1 text-sm text-amber-800">
            มีคำขอย้ายออก {pendingMoveOuts} รายการรอดำเนินการ
          </span>
          <span className="text-sm font-medium text-amber-700">
            ตรวจสอบ <ArrowRightOutlined />
          </span>
        </button>
      )}

      {/* Leases ending soon */}
      {leasesEndingSoon > 0 && (
        <button
          onClick={() => navigate(`/apartments/${apartmentId}/lease-contracts`)}
          className="sbh-focus flex w-full items-center gap-3 rounded-2xl border border-orange-200 bg-orange-50 px-4 py-3 text-left"
        >
          <FileProtectOutlined className="text-lg text-orange-600" />
          <span className="flex-1 text-sm text-orange-800">
            สัญญาเช่าใกล้หมดอายุ {leasesEndingSoon} ฉบับ (ภายใน 30 วัน)
          </span>
          <span className="text-sm font-medium text-orange-700">
            ดูรายละเอียด <ArrowRightOutlined />
          </span>
        </button>
      )}

      <div className="grid gap-5 lg:grid-cols-3">
        {/* Recent bills */}
        <Card
          className="border-slate-200 shadow-sm lg:col-span-2"
          title={<span className="font-display">บิลล่าสุด</span>}
          extra={
            <Button type="link" className="!px-0" onClick={() => navigate(`/apartments/${apartmentId}/bills`)}>
              ดูทั้งหมด <ArrowRightOutlined />
            </Button>
          }
          styles={{ body: { paddingTop: 8, paddingBottom: 8 } }}
        >
          {recentBills === null ? (
            <Skeleton active paragraph={{ rows: 4 }} />
          ) : recentBills.length === 0 ? (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description="ยังไม่มีบิล"
              className="!my-4"
            >
              <Button type="primary" onClick={() => navigate(`/apartments/${apartmentId}/bill-template?tab=generate`)}>
                สร้างบิลแรก
              </Button>
            </Empty>
          ) : (
            <div className="divide-y divide-slate-100">
              {recentBills.map((b) => (
                <div key={b.id} className="flex items-center justify-between gap-3 py-2.5">
                  <div className="min-w-0">
                    <div className="truncate text-sm font-medium text-slate-800">
                      ห้อง {b.roomNumber} · {b.tenantName || '—'}
                    </div>
                    <div className="text-xs text-slate-400">
                      {MONTH_TH[b.month - 1] ?? b.month} {b.year + 543}
                    </div>
                  </div>
                  <div className="flex items-center gap-3">
                    <span className="font-display tnum text-sm font-medium text-slate-800">
                      {thb.format(b.grandTotal)}
                    </span>
                    {billStatusTag(b)}
                  </div>
                </div>
              ))}
            </div>
          )}
        </Card>

        {/* Apartment terms */}
        <Card
          className="border-slate-200 shadow-sm"
          title={<span className="font-display">ค่าบริการ &amp; เงื่อนไข</span>}
        >
          <dl className="space-y-2.5 text-sm">
            <div className="flex items-center justify-between">
              <dt className="text-slate-500">ค่าเช่า/ห้อง</dt>
              <dd className="font-display tnum font-medium text-slate-800">
                {apartment.monthlyRate > 0 ? thb.format(apartment.monthlyRate) : '—'}
              </dd>
            </div>
            <div className="flex items-center justify-between">
              <dt className="text-slate-500">ค่าน้ำ/หน่วย</dt>
              <dd className="font-display tnum font-medium text-slate-800">
                {apartment.waterRate > 0 ? thbUnit.format(apartment.waterRate) : '—'}
              </dd>
            </div>
            <div className="flex items-center justify-between">
              <dt className="text-slate-500">ค่าไฟ/หน่วย</dt>
              <dd className="font-display tnum font-medium text-slate-800">
                {apartment.electricRate > 0 ? thbUnit.format(apartment.electricRate) : '—'}
              </dd>
            </div>
            {minItems.map((m) => (
              <div key={m.label} className="flex items-center justify-between">
                <dt className="text-slate-500">{m.label}ขั้นต่ำ</dt>
                <dd className="font-display tnum font-medium text-slate-800">
                  {thb.format(m.minCharge)}
                </dd>
              </div>
            ))}
            <div className="flex items-center justify-between border-t border-slate-100 pt-2.5">
              <dt className="text-slate-500">ครบกำหนดชำระ</dt>
              <dd className="font-medium text-slate-800">วันที่ {apartment.dueDay ?? 5} ของเดือน</dd>
            </div>
            <div className="flex items-center justify-between">
              <dt className="text-slate-500">ค่าปรับล่าช้า</dt>
              <dd className="font-medium text-slate-800">
                {apartment.penaltyEnabled === false
                  ? 'ปิดอยู่'
                  : `${thb.format(apartment.penaltyPerDay ?? 100)}/วัน`}
              </dd>
            </div>
          </dl>
        </Card>
      </div>
    </div>
  )
}
