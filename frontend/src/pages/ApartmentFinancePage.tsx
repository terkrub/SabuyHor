import {
  ArrowDownOutlined,
  ArrowLeftOutlined,
  ArrowUpOutlined,
  BankOutlined,
  DeleteOutlined,
  DollarCircleOutlined,
  EditOutlined,
  MoreOutlined,
  PlusOutlined,
  WalletOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Breadcrumb,
  Button,
  Card,
  Col,
  Divider,
  Dropdown,
  Empty,
  Grid,
  Popconfirm,
  Row,
  Select,
  Skeleton,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import dayjs, { type Dayjs } from 'dayjs'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { FinanceEntryModal } from '../components/FinanceEntryModal'
import { apartments, type Apartment } from '../lib/apartments'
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

const SHORT_MONTHS = [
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

function formatThaiDate(value?: string | null) {
  if (!value) return '—'
  const d = dayjs(value)
  if (!d.isValid()) return '—'
  return `${d.format('DD/MM')}/${d.year() + 543}`
}

function buddhistYearLabel(year: number) {
  return `${year + 543} (${year})`
}

export function ApartmentFinancePage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message, modal } = AntApp.useApp()
  const screens = Grid.useBreakpoint()
  const isMobile = screens.md === false

  const [apartment, setApartment] = useState<Apartment | null>(null)
  const [year, setYear] = useState<number>(dayjs().year())
  const [month, setMonth] = useState<number | 'all'>(dayjs().month() + 1)
  const [summary, setSummary] = useState<ApartmentFinanceSummary | null>(null)
  const [items, setItems] = useState<FinanceEntry[] | null>(null)
  // Tracks which (year, month) the `items` array reflects. When the user
  // changes filters, itemsKey lags until the new fetch resolves — we use
  // that gap as our loading signal (no synchronous setState in the effect).
  const [itemsKey, setItemsKey] = useState<string>('')
  const activeKey = `${year}-${month}`
  const itemsLoading = items === null || itemsKey !== activeKey
  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<FinanceEntry | null>(null)

  // Load apartment ownership check once.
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
          return
        }
        void message.error(err.message ?? 'โหลดข้อมูลหอพักไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [apartmentId, message, navigate])

  // Load summary + entries whenever year/month changes.
  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    const key = `${year}-${month}`
    Promise.all([
      finance.apartmentSummary(apartmentId, year),
      finance.list(apartmentId, {
        year,
        month: month === 'all' ? undefined : month,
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
  }, [apartmentId, year, month, message])

  const yearOptions = useMemo(() => {
    const current = dayjs().year()
    const start = current - 4
    const end = current + 1
    return Array.from({ length: end - start + 1 }, (_, i) => start + i).map(
      (y) => ({ value: y, label: buddhistYearLabel(y) }),
    )
  }, [])

  const monthOptions = useMemo(
    () => [
      { value: 'all' as const, label: 'ทั้งปี' },
      ...MONTH_LABELS.map((label, i) => ({ value: i + 1, label })),
    ],
    [],
  )

  const defaultDate: Dayjs = useMemo(() => {
    const m = month === 'all' ? dayjs().month() + 1 : month
    return dayjs().year(year).month(m - 1).date(Math.min(dayjs().date(), 28))
  }, [year, month])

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
    // Only merge into the visible list if it matches the active filters.
    const matchesFilter =
      saved.year === year && (month === 'all' || saved.month === month)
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
      width: 90,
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
          <Tag color="green" icon={<ArrowUpOutlined />}>
            รายรับ
          </Tag>
        ) : (
          <Tag color="volcano" icon={<ArrowDownOutlined />}>
            รายจ่าย
          </Tag>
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
          return (
            <Tag color={paid ? 'green' : 'gold'}>
              {paid ? 'ชำระแล้ว' : 'ค้างชำระ'}
            </Tag>
          )
        }
        return (
          <Tag color={paid ? 'geekblue' : 'gold'}>
            {paid ? 'จ่ายแล้ว' : 'ยังไม่จ่าย'}
          </Tag>
        )
      },
    },
    {
      title: 'จำนวนเงิน',
      dataIndex: 'amount',
      key: 'amount',
      align: 'right',
      width: 160,
      sorter: (a, b) => a.amount - b.amount,
      render: (v: number, r) => (
        <span
          className={`font-semibold ${
            r.type === 'income' ? 'text-emerald-700' : 'text-rose-600'
          }`}
        >
          {r.type === 'income' ? '+' : '−'}
          {thb.format(v)}
        </span>
      ),
    },
    {
      title: '',
      key: 'actions',
      width: 90,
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

  const monthlyRows: Array<MonthlyBucket & { monthLabel: string }> = (
    summary?.monthly ?? []
  ).map((m) => ({
    ...m,
    monthLabel: MONTH_LABELS[m.month - 1] ?? String(m.month),
  }))

  const monthlyColumns: ColumnsType<MonthlyBucket & { monthLabel: string }> = [
    {
      title: 'เดือน',
      dataIndex: 'monthLabel',
      key: 'monthLabel',
      render: (v: string, r) => (
        <button
          type="button"
          className={`text-left font-medium transition hover:text-[#0f766e] ${
            month === r.month ? 'text-[#0f766e]' : 'text-slate-700'
          }`}
          onClick={() => setMonth(r.month)}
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

  return (
    <div className="space-y-6">
      <Breadcrumb
        items={[
          { title: <Link to="/">หน้าหลัก</Link> },
          { title: <Link to="/apartments">หอพักของฉัน</Link> },
          { title: apartment?.name ?? '...' },
          { title: 'การเงิน' },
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
              <BankOutlined className="mr-2 text-[#0f766e]" />
              การเงิน · {apartment?.name ?? '...'}
            </Title>
            <Paragraph className="!mb-0 text-slate-600">
              บันทึกรายรับ–รายจ่ายแยกตามเดือน และดูยอดค้างชำระของหอพักนี้
            </Paragraph>
          </div>
        </div>
        <Space wrap>
          <Select
            value={year}
            onChange={setYear}
            options={yearOptions}
            className="!min-w-[140px]"
            size={isMobile ? 'middle' : 'large'}
          />
          <Select
            value={month}
            onChange={(v) => setMonth(v)}
            options={monthOptions}
            className="!min-w-[140px]"
            size={isMobile ? 'middle' : 'large'}
          />
          <Button
            type="primary"
            size={isMobile ? 'middle' : 'large'}
            icon={<PlusOutlined />}
            onClick={() => {
              setEditing(null)
              setModalOpen(true)
            }}
          >
            เพิ่มรายการ
          </Button>
        </Space>
      </div>

      {/* Yearly summary cards */}
      <Row gutter={[16, 16]}>
        <Col xs={24} sm={12} lg={6}>
          <Card className="border-sky-900/10 shadow-sm">
            <Statistic
              title={`รายรับที่ชำระแล้ว (${year + 543})`}
              value={summary?.income ?? 0}
              precision={2}
              suffix="บาท"
              valueStyle={{ color: '#0f766e' }}
              prefix={<ArrowUpOutlined />}
              formatter={(v) => Number(v).toLocaleString('th-TH')}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card className="border-sky-900/10 shadow-sm">
            <Statistic
              title="รายจ่าย"
              value={summary?.expense ?? 0}
              precision={2}
              suffix="บาท"
              valueStyle={{ color: '#c2410c' }}
              prefix={<ArrowDownOutlined />}
              formatter={(v) => Number(v).toLocaleString('th-TH')}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card className="border-sky-900/10 shadow-sm">
            <Statistic
              title="คงเหลือ"
              value={summary?.balance ?? 0}
              precision={2}
              suffix="บาท"
              valueStyle={{
                color: (summary?.balance ?? 0) >= 0 ? '#1e5a8a' : '#c2410c',
              }}
              prefix={<WalletOutlined />}
              formatter={(v) => Number(v).toLocaleString('th-TH')}
            />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card className="border-sky-900/10 shadow-sm">
            <Statistic
              title="ค้างชำระ"
              value={summary?.outstanding ?? 0}
              precision={2}
              suffix="บาท"
              valueStyle={{ color: '#b45309' }}
              prefix={<DollarCircleOutlined />}
              formatter={(v) => Number(v).toLocaleString('th-TH')}
            />
          </Card>
        </Col>
      </Row>

      {/* Monthly breakdown (click a month to filter) */}
      <Card
        className="border-sky-900/10 shadow-sm"
        title={<span className="font-semibold">สรุปรายเดือนปี {year + 543}</span>}
        extra={
          month !== 'all' ? (
            <Button type="link" onClick={() => setMonth('all')}>
              ดูทั้งปี
            </Button>
          ) : null
        }
        styles={isMobile ? { body: { padding: 8 } } : undefined}
      >
        {isMobile ? (
          <div className="divide-y divide-slate-100">
            {monthlyRows.map((m) => {
              const active = month === m.month
              return (
                <button
                  key={m.month}
                  type="button"
                  onClick={() => setMonth(m.month)}
                  className={`flex w-full items-center justify-between gap-2 px-2 py-2.5 text-left transition ${
                    active ? 'bg-emerald-50' : ''
                  }`}
                >
                  <span
                    className={`min-w-[64px] font-medium ${
                      active ? 'text-emerald-700' : 'text-slate-700'
                    }`}
                  >
                    {m.monthLabel}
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
                </button>
              )
            })}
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
            loading={!summary}
            rowClassName={(r) => (month === r.month ? 'bg-emerald-50' : '')}
          />
        )}
      </Card>

      {/* Entries table */}
      <Card
        className="border-sky-900/10 shadow-sm"
        title={
          <div className="flex items-center gap-2">
            <Text strong>รายการการเงิน</Text>
            <Text type="secondary">
              {month === 'all'
                ? `ปี ${year + 543}`
                : `${MONTH_LABELS[(month as number) - 1]} ${year + 543}`}
            </Text>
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
                          {paid ? (isIncome ? 'ชำระแล้ว' : 'จ่ายแล้ว') : (isIncome ? 'ค้างชำระ' : 'ยังไม่จ่าย')}
                        </Tag>
                        <Tag color="blue" className="!m-0">{SHORT_MONTHS[e.month - 1]}</Tag>
                      </div>
                      <div className="mt-1.5 text-base font-medium text-slate-800">
                        {e.category || <span className="text-slate-400">—</span>}
                      </div>
                      {e.description && (
                        <div className="text-sm text-slate-500">{e.description}</div>
                      )}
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
                          {
                            key: 'delete',
                            label: 'ลบรายการ',
                            danger: true,
                            onClick: () => confirmDelete(e),
                          },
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
                    <span
                      className={`text-base font-semibold ${
                        isIncome ? 'text-emerald-700' : 'text-rose-600'
                      }`}
                    >
                      {isIncome ? '+' : '−'}{thb.format(e.amount)}
                    </span>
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
