import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  BankOutlined,
  DeleteOutlined,
  DollarCircleOutlined,
  EditOutlined,
  LeftOutlined,
  MoreOutlined,
  PlusOutlined,
  RightOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Divider,
  Dropdown,
  Empty,
  Grid,
  Popconfirm,
  Segmented,
  Skeleton,
  Space,
  Table,
  Tag,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import dayjs, { type Dayjs } from 'dayjs'
import { useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { FinanceEntryModal } from '../components/FinanceEntryModal'
import { apartments } from '../lib/apartments'
import {
  finance,
  type ApartmentFinanceSummary,
  type FinanceEntry,
  type MonthlyBucket,
} from '../lib/finance'

const { Title, Paragraph, Text } = Typography

const thb = new Intl.NumberFormat('th-TH', {
  style: 'currency',
  currency: 'THB',
  maximumFractionDigits: 2,
})

const MONTH_LABELS = [
  'มกราคม', 'กุมภาพันธ์', 'มีนาคม', 'เมษายน', 'พฤษภาคม', 'มิถุนายน',
  'กรกฎาคม', 'สิงหาคม', 'กันยายน', 'ตุลาคม', 'พฤศจิกายน', 'ธันวาคม',
]

const SHORT_MONTHS = [
  'ม.ค.', 'ก.พ.', 'มี.ค.', 'เม.ย.', 'พ.ค.', 'มิ.ย.',
  'ก.ค.', 'ส.ค.', 'ก.ย.', 'ต.ค.', 'พ.ย.', 'ธ.ค.',
]

type Scope = 'month' | 'year'

function formatThaiDate(value?: string | null) {
  if (!value) return '—'
  const d = dayjs(value)
  if (!d.isValid()) return '—'
  return `${d.format('DD/MM')}/${d.year() + 543}`
}

/** Compact ฿ for the flow-bar legend (e.g. ฿18,000). */
function thbShort(n: number) {
  return `฿${Math.round(n).toLocaleString('th-TH')}`
}

export function ApartmentFinancePage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message, modal } = AntApp.useApp()
  const screens = Grid.useBreakpoint()
  const isMobile = screens.md === false

  // Scope is the headline control: month is the everyday view, year zooms out.
  // ?scope=year deep-links straight to the year view — the overview page's
  // เก็บได้ปี and คงเหลือสุทธิ cards land here, since both are year figures.
  // Read once as initial state; after that the on-page control owns it.
  const [searchParams] = useSearchParams()
  const [scope, setScope] = useState<Scope>(
    searchParams.get('scope') === 'year' ? 'year' : 'month',
  )
  const [year, setYear] = useState<number>(dayjs().year())
  const [month, setMonth] = useState<number>(dayjs().month() + 1)
  const [summary, setSummary] = useState<ApartmentFinanceSummary | null>(null)
  const [items, setItems] = useState<FinanceEntry[] | null>(null)
  // Tracks which (scope, year, month) the `items` array reflects. When the
  // filters change, itemsKey lags until the new fetch resolves — that gap is
  // our loading signal (no synchronous setState inside the effect).
  const [itemsKey, setItemsKey] = useState<string>('')
  const monthParam = scope === 'month' ? month : 'all'
  const activeKey = `${year}-${monthParam}`
  const itemsLoading = items === null || itemsKey !== activeKey
  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<FinanceEntry | null>(null)

  // 404 guard — the workspace layout already loads the apartment, but keep a
  // direct check so a stale deep link still bounces to the picker.
  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    apartments
      .get(apartmentId)
      .catch((err: { status?: number; message?: string }) => {
        if (!alive) return
        if (err.status === 404) {
          void message.error('ไม่พบหอพัก หรือคุณไม่มีสิทธิ์เข้าถึง')
          navigate('/apartments', { replace: true })
          return
        }
        void message.error(err.message ?? 'โหลดข้อมูลหอพักไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [apartmentId, message, navigate])

  // Load summary + entries whenever the scope/year/month changes.
  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    const key = `${year}-${monthParam}`
    Promise.all([
      finance.apartmentSummary(apartmentId, year),
      finance.list(apartmentId, {
        year,
        month: scope === 'month' ? month : undefined,
      }),
    ])
      .then(([sum, list]) => {
        if (!alive) return
        setSummary(sum)
        setItems(list)
        setItemsKey(key)
      })
      .catch((err: { message?: string }) => {
        if (!alive) return
        setItems([])
        setItemsKey(key)
        void message.error(err.message ?? 'โหลดข้อมูลการเงินไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [apartmentId, scope, year, month, monthParam, message])

  // ─── Period stepper ───────────────────────────────────────────────────────
  function step(dir: -1 | 1) {
    if (scope === 'year') {
      setYear((y) => y + dir)
      return
    }
    setMonth((m) => {
      const next = m + dir
      if (next < 1) {
        setYear((y) => y - 1)
        return 12
      }
      if (next > 12) {
        setYear((y) => y + 1)
        return 1
      }
      return next
    })
  }
  function jumpToToday() {
    setYear(dayjs().year())
    setMonth(dayjs().month() + 1)
  }
  const periodLabel =
    scope === 'month' ? `${MONTH_LABELS[month - 1]} ${year + 543}` : `${year + 543}`
  const isCurrentPeriod =
    year === dayjs().year() &&
    (scope === 'year' || month === dayjs().month() + 1)

  const defaultDate: Dayjs = useMemo(() => {
    return dayjs().year(year).month(month - 1).date(Math.min(dayjs().date(), 28))
  }, [year, month])

  // The numbers shown in the ledger panel depend on scope: a single month's
  // bucket, or the whole year's totals.
  const view = useMemo(() => {
    if (scope === 'year') {
      return {
        income: summary?.income ?? 0,
        expense: summary?.expense ?? 0,
        outstanding: summary?.outstanding ?? 0,
        net: summary?.balance ?? 0,
      }
    }
    const b = summary?.monthly?.find((x) => x.month === month)
    return {
      income: b?.income ?? 0,
      expense: b?.expense ?? 0,
      outstanding: b?.outstanding ?? 0,
      net: b?.net ?? 0,
    }
  }, [scope, month, summary])

  const flowTotal = view.income + view.expense
  const incPct = flowTotal > 0 ? (view.income / flowTotal) * 100 : 0
  const expPct = flowTotal > 0 ? (view.expense / flowTotal) * 100 : 0

  // ─── Mutations ─────────────────────────────────────────────────────────────
  async function handleDelete(entry: FinanceEntry) {
    try {
      await finance.remove(entry.id)
      setItems((prev) => (prev ? prev.filter((x) => x.id !== entry.id) : prev))
      await refreshSummary()
      void message.success('ลบรายการเรียบร้อยแล้ว')
    } catch (err) {
      const e = err as { message?: string }
      void message.error(e.message ?? 'ลบรายการไม่สำเร็จ')
    }
  }

  function confirmDelete(entry: FinanceEntry) {
    modal.confirm({
      title: 'ลบรายการนี้?',
      okText: 'ลบ',
      cancelText: 'ยกเลิก',
      okButtonProps: { danger: true },
      onOk: () => handleDelete(entry),
    })
  }

  async function refreshSummary() {
    if (!apartmentId) return
    try {
      const sum = await finance.apartmentSummary(apartmentId, year)
      setSummary(sum)
    } catch {
      /* non-fatal */
    }
  }

  function handleSaved(saved: FinanceEntry, mode: 'create' | 'edit') {
    const matchesFilter =
      saved.year === year && (scope === 'year' || saved.month === month)
    setItems((prev) => {
      if (!prev) return prev
      if (mode === 'edit') {
        return matchesFilter
          ? prev.map((x) => (x.id === saved.id ? saved : x))
          : prev.filter((x) => x.id !== saved.id)
      }
      return matchesFilter ? [saved, ...prev] : prev
    })
    void refreshSummary()
  }

  // ─── Entries table (desktop) ────────────────────────────────────────────────
  const columns: ColumnsType<FinanceEntry> = [
    {
      title: 'วันที่',
      dataIndex: 'occurredAt',
      key: 'occurredAt',
      width: 120,
      sorter: (a, b) => dayjs(a.occurredAt).valueOf() - dayjs(b.occurredAt).valueOf(),
      render: (v: string) => formatThaiDate(v),
    },
    {
      title: 'เดือน',
      dataIndex: 'month',
      key: 'month',
      width: 80,
      render: (m: number) => (
        <Tag color="blue" className="!m-0">
          {SHORT_MONTHS[m - 1]}
        </Tag>
      ),
    },
    {
      title: 'ประเภท',
      dataIndex: 'type',
      key: 'type',
      width: 110,
      filters: [
        { text: 'รายรับ', value: 'income' },
        { text: 'รายจ่าย', value: 'expense' },
      ],
      onFilter: (value, record) => record.type === value,
      render: (t: FinanceEntry['type']) =>
        t === 'income' ? (
          <Tag color="green" icon={<ArrowUpOutlined />}>รายรับ</Tag>
        ) : (
          <Tag color="volcano" icon={<ArrowDownOutlined />}>รายจ่าย</Tag>
        ),
    },
    {
      title: 'หมวด',
      dataIndex: 'category',
      key: 'category',
      render: (v: string) =>
        v ? <span>{v}</span> : <span className="text-slate-400">—</span>,
    },
    {
      title: 'รายละเอียด',
      dataIndex: 'description',
      key: 'description',
      ellipsis: true,
      render: (v: string) =>
        v ? <span>{v}</span> : <span className="text-slate-400">—</span>,
    },
    {
      title: 'สถานะ',
      dataIndex: 'status',
      key: 'status',
      width: 120,
      filters: [
        { text: 'ชำระแล้ว', value: 'paid' },
        { text: 'ค้างชำระ', value: 'pending' },
      ],
      onFilter: (value, record) => record.status === value,
      render: (s: FinanceEntry['status'], r) => {
        const paid = s === 'paid'
        if (r.type === 'income') {
          return <Tag color={paid ? 'green' : 'gold'}>{paid ? 'ชำระแล้ว' : 'ค้างชำระ'}</Tag>
        }
        return <Tag color={paid ? 'geekblue' : 'gold'}>{paid ? 'จ่ายแล้ว' : 'ยังไม่จ่าย'}</Tag>
      },
    },
    {
      title: 'จำนวนเงิน',
      dataIndex: 'amount',
      key: 'amount',
      align: 'right',
      width: 160,
      sorter: (a, b) => a.amount - b.amount,
      render: (v: number, r) => {
        // A partially-collected entry shows what actually arrived, so received
        // money is never invisible just because the bill isn't closed yet.
        const partial =
          r.status === 'pending' && (r.receivedAmount ?? 0) > 0 && (r.receivedAmount ?? 0) < v
        return (
          <div className="flex flex-col items-end leading-tight">
            <span
              className={`font-display tnum font-semibold ${
                r.type === 'income' ? 'text-emerald-700' : 'text-rose-600'
              }`}
            >
              {r.type === 'income' ? '+' : '−'}
              {thb.format(v)}
            </span>
            {partial && (
              <span className="tnum text-xs text-amber-600">
                รับแล้ว {thb.format(r.receivedAmount ?? 0)}
              </span>
            )}
          </div>
        )
      },
    },
    {
      title: '',
      key: 'actions',
      width: 80,
      fixed: 'right',
      render: (_v, record) => (
        <Space>
          <Button
            type="text"
            size="small"
            icon={<EditOutlined />}
            onClick={() => {
              setEditing(record)
              setModalOpen(true)
            }}
          />
          <Popconfirm
            title="ลบรายการนี้?"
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

  // ─── Year-scope monthly breakdown ───────────────────────────────────────────
  const monthlyRows: Array<MonthlyBucket & { monthLabel: string }> = (
    summary?.monthly ?? []
  ).map((m) => ({ ...m, monthLabel: MONTH_LABELS[m.month - 1] ?? String(m.month) }))

  function openMonth(m: number) {
    setMonth(m)
    setScope('month')
  }

  const monthlyColumns: ColumnsType<MonthlyBucket & { monthLabel: string }> = [
    {
      title: 'เดือน',
      dataIndex: 'monthLabel',
      key: 'monthLabel',
      render: (v: string, r) => (
        <button
          type="button"
          className="text-left font-medium text-slate-700 transition hover:text-[#0f766e]"
          onClick={() => openMonth(r.month)}
        >
          {v}
        </button>
      ),
    },
    {
      title: 'รายรับ',
      dataIndex: 'income',
      key: 'income',
      align: 'right',
      render: (v: number) =>
        v > 0 ? <span className="text-emerald-700">{thb.format(v)}</span> : <span className="text-slate-300">—</span>,
    },
    {
      title: 'รายจ่าย',
      dataIndex: 'expense',
      key: 'expense',
      align: 'right',
      render: (v: number) =>
        v > 0 ? <span className="text-rose-600">{thb.format(v)}</span> : <span className="text-slate-300">—</span>,
    },
    {
      title: 'ค้างชำระ',
      dataIndex: 'outstanding',
      key: 'outstanding',
      align: 'right',
      render: (v: number) =>
        v > 0 ? <span className="text-amber-600">{thb.format(v)}</span> : <span className="text-slate-300">—</span>,
    },
    {
      title: 'คงเหลือ',
      dataIndex: 'net',
      key: 'net',
      align: 'right',
      render: (v: number) => (
        <span
          className={
            v > 0 ? 'font-semibold text-emerald-700' : v < 0 ? 'font-semibold text-rose-600' : 'text-slate-400'
          }
        >
          {thb.format(v)}
        </span>
      ),
    },
  ]

  const entriesLabel = scope === 'month' ? periodLabel : `ทั้งปี ${year + 543}`

  return (
    <div className="space-y-5">
      {/* Title */}
      <div>
        <Title level={3} className="!mb-1 font-display">
          <BankOutlined className="mr-2 text-[#0f766e]" />
          การเงิน
        </Title>
        <Paragraph className="!mb-0 text-slate-600">
          บันทึกรายรับ–รายจ่าย ดูยอดคงเหลือและค้างชำระของหอพักนี้
        </Paragraph>
      </div>

      {/* Scope + period controls */}
      <div className="flex flex-wrap items-center gap-2 sm:gap-3">
        <Segmented<Scope>
          value={scope}
          onChange={(v) => setScope(v)}
          size={isMobile ? 'middle' : 'large'}
          options={[
            { label: 'รายเดือน', value: 'month' },
            { label: 'รายปี', value: 'year' },
          ]}
        />

        {/* ‹ period › stepper */}
        <div className="inline-flex items-center rounded-full border border-slate-200 bg-white">
          <Button
            type="text"
            shape="circle"
            icon={<LeftOutlined />}
            aria-label="ก่อนหน้า"
            onClick={() => step(-1)}
          />
          <span className="font-display min-w-[120px] px-1 text-center text-[15px] font-semibold text-slate-800 sm:min-w-[150px]">
            {periodLabel}
          </span>
          <Button
            type="text"
            shape="circle"
            icon={<RightOutlined />}
            aria-label="ถัดไป"
            onClick={() => step(1)}
          />
        </div>

        {!isCurrentPeriod && (
          <Button type="link" className="!px-1" onClick={jumpToToday}>
            {scope === 'month' ? 'เดือนนี้' : 'ปีนี้'}
          </Button>
        )}

        <Button
          type="primary"
          size={isMobile ? 'middle' : 'large'}
          icon={<PlusOutlined />}
          className="ml-auto"
          onClick={() => {
            setEditing(null)
            setModalOpen(true)
          }}
        >
          เพิ่มรายการ
        </Button>
      </div>

      {/* Ledger panel — the period's money position at a glance. */}
      <Card className="overflow-hidden border-sky-900/10 shadow-sm">
        {!summary ? (
          <Skeleton active paragraph={{ rows: 2 }} />
        ) : (
          <div>
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div>
                <div className="text-xs font-medium uppercase tracking-wide text-slate-400">
                  คงเหลือ · {scope === 'month' ? periodLabel : `ทั้งปี ${year + 543}`}
                </div>
                <div
                  className={`font-display tnum mt-0.5 text-3xl font-semibold sm:text-4xl ${
                    view.net > 0
                      ? 'text-[#0f766e]'
                      : view.net < 0
                        ? 'text-rose-600'
                        : 'text-slate-500'
                  }`}
                >
                  {thb.format(view.net)}
                </div>
              </div>
              {view.outstanding > 0 && (
                <span className="inline-flex items-center gap-1.5 rounded-full bg-amber-50 px-3 py-1.5 text-sm font-medium text-amber-700">
                  <DollarCircleOutlined />
                  ค้างเก็บ {thb.format(view.outstanding)}
                </span>
              )}
            </div>

            {/* Income → expense flow bar (the signature). */}
            <div className="mt-4">
              <div className="flex h-3 w-full overflow-hidden rounded-full bg-slate-100">
                {flowTotal > 0 ? (
                  <>
                    <div
                      className="h-full bg-emerald-500 transition-[width] duration-500 motion-reduce:transition-none"
                      style={{ width: `${incPct}%` }}
                    />
                    <div
                      className="h-full bg-rose-400 transition-[width] duration-500 motion-reduce:transition-none"
                      style={{ width: `${expPct}%` }}
                    />
                  </>
                ) : null}
              </div>
              <div className="mt-2.5 flex flex-wrap items-center gap-x-5 gap-y-1 text-sm">
                <span className="inline-flex items-center gap-1.5">
                  <span className="h-2.5 w-2.5 rounded-full bg-emerald-500" />
                  <span className="text-slate-500">รายรับ</span>
                  <span className="font-display tnum font-semibold text-emerald-700">
                    +{thbShort(view.income)}
                  </span>
                </span>
                <span className="inline-flex items-center gap-1.5">
                  <span className="h-2.5 w-2.5 rounded-full bg-rose-400" />
                  <span className="text-slate-500">รายจ่าย</span>
                  <span className="font-display tnum font-semibold text-rose-600">
                    −{thbShort(view.expense)}
                  </span>
                </span>
                {flowTotal === 0 && (
                  <span className="text-slate-400">ยังไม่มีรายรับ–รายจ่ายในช่วงนี้</span>
                )}
              </div>
            </div>
          </div>
        )}
      </Card>

      {/* Year scope: clickable 12-month breakdown to drill into a month. */}
      {scope === 'year' && (
        <Card
          className="border-sky-900/10 shadow-sm"
          title={<span className="font-semibold">สรุปรายเดือน · {year + 543}</span>}
          styles={isMobile ? { body: { padding: 8 } } : undefined}
        >
          {!summary ? (
            <Skeleton active paragraph={{ rows: 4 }} />
          ) : isMobile ? (
            <div className="divide-y divide-slate-100">
              {monthlyRows.map((m) => (
                <button
                  key={m.month}
                  type="button"
                  onClick={() => openMonth(m.month)}
                  className="flex w-full items-center justify-between gap-2 px-2 py-2.5 text-left transition hover:bg-slate-50"
                >
                  <span className="min-w-[64px] font-medium text-slate-700">{m.monthLabel}</span>
                  <span className="flex flex-1 items-center justify-end gap-3 text-xs">
                    {m.income > 0 && <span className="text-emerald-700">+{thb.format(m.income)}</span>}
                    {m.expense > 0 && <span className="text-rose-600">−{thb.format(m.expense)}</span>}
                    <span
                      className={`min-w-[80px] text-right font-semibold ${
                        m.net > 0 ? 'text-emerald-700' : m.net < 0 ? 'text-rose-600' : 'text-slate-400'
                      }`}
                    >
                      {thb.format(m.net)}
                    </span>
                  </span>
                </button>
              ))}
              {monthlyRows.length === 0 && (
                <div className="py-6 text-center text-sm text-slate-400">ยังไม่มีข้อมูล</div>
              )}
            </div>
          ) : (
            <Table<MonthlyBucket & { monthLabel: string }>
              dataSource={monthlyRows}
              columns={monthlyColumns}
              rowKey="month"
              size="small"
              pagination={false}
            />
          )}
        </Card>
      )}

      {/* Entries */}
      <Card
        className="border-sky-900/10 shadow-sm"
        title={
          <div className="flex items-center gap-2">
            <Text strong>รายการ</Text>
            <Text type="secondary">{entriesLabel}</Text>
          </div>
        }
      >
        {itemsLoading ? (
          <Skeleton active paragraph={{ rows: 5 }} />
        ) : items === null || items.length === 0 ? (
          <Empty description="ยังไม่มีรายการในช่วงเวลานี้">
            <Button
              type="primary"
              icon={<PlusOutlined />}
              onClick={() => {
                setEditing(null)
                setModalOpen(true)
              }}
            >
              เพิ่มรายการแรก
            </Button>
          </Empty>
        ) : isMobile ? (
          <div className="space-y-3">
            {items.map((e) => {
              const paid = e.status === 'paid'
              const isIncome = e.type === 'income'
              return (
                <Card
                  key={e.id}
                  size="small"
                  className="border-slate-200"
                  styles={{ body: { padding: 14 } }}
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        {isIncome ? (
                          <Tag color="green" icon={<ArrowUpOutlined />}>รายรับ</Tag>
                        ) : (
                          <Tag color="volcano" icon={<ArrowDownOutlined />}>รายจ่าย</Tag>
                        )}
                        <Tag color={paid ? (isIncome ? 'green' : 'geekblue') : 'gold'}>
                          {paid ? (isIncome ? 'ชำระแล้ว' : 'จ่ายแล้ว') : isIncome ? 'ค้างชำระ' : 'ยังไม่จ่าย'}
                        </Tag>
                        <Tag color="blue" className="!m-0">{SHORT_MONTHS[e.month - 1]}</Tag>
                      </div>
                      <div className="mt-1.5 text-base font-medium text-slate-800">
                        {e.category || <span className="text-slate-400">—</span>}
                      </div>
                      {e.description && <div className="text-sm text-slate-500">{e.description}</div>}
                    </div>
                    <Dropdown
                      menu={{
                        items: [
                          {
                            key: 'edit',
                            label: 'แก้ไข',
                            onClick: () => {
                              setEditing(e)
                              setModalOpen(true)
                            },
                          },
                          { type: 'divider' },
                          { key: 'delete', label: 'ลบรายการ', danger: true, onClick: () => confirmDelete(e) },
                        ],
                      }}
                      trigger={['click']}
                      placement="bottomRight"
                    >
                      <Button type="text" icon={<MoreOutlined />} />
                    </Dropdown>
                  </div>
                  <Divider className="!my-3" />
                  <div className="flex items-center justify-between gap-2 text-sm">
                    <span className="text-slate-500">{formatThaiDate(e.occurredAt)}</span>
                    <div className="flex flex-col items-end leading-tight">
                      <span
                        className={`font-display tnum text-base font-semibold ${
                          isIncome ? 'text-emerald-700' : 'text-rose-600'
                        }`}
                      >
                        {isIncome ? '+' : '−'}
                        {thb.format(e.amount)}
                      </span>
                      {e.status === 'pending' &&
                        (e.receivedAmount ?? 0) > 0 &&
                        (e.receivedAmount ?? 0) < e.amount && (
                          <span className="tnum text-xs text-amber-600">
                            รับแล้ว {thb.format(e.receivedAmount ?? 0)}
                          </span>
                        )}
                    </div>
                  </div>
                </Card>
              )
            })}
          </div>
        ) : (
          <Table<FinanceEntry>
            dataSource={items}
            columns={columns}
            rowKey="id"
            size="middle"
            scroll={{ x: 1000 }}
            pagination={{
              defaultPageSize: 20,
              showSizeChanger: true,
              pageSizeOptions: [10, 20, 50, 100],
              showTotal: (total) => `ทั้งหมด ${total} รายการ`,
            }}
          />
        )}
      </Card>

      <FinanceEntryModal
        open={modalOpen}
        apartmentId={apartmentId}
        entry={editing}
        mode={editing ? 'edit' : 'create'}
        defaultDate={defaultDate}
        onClose={() => {
          setModalOpen(false)
          setEditing(null)
        }}
        onSaved={handleSaved}
      />
    </div>
  )
}
