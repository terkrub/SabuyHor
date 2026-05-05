import {
  ArrowLeftOutlined,
  CalendarOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  DollarOutlined,
  EyeOutlined,
  FileTextOutlined,
  PrinterOutlined,
  SyncOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Col,
  Modal,
  Row,
  Select,
  Space,
  Spin,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import dayjs from 'dayjs'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { BillPrintView } from '../components/BillPrintView'
import {
  billsApi,
  type Bill,
  type BillStatus,
  type GeneratedBill,
} from '../lib/billTemplate'

const { Title, Text } = Typography

const THAI_MONTHS = [
  '', 'มกราคม', 'กุมภาพันธ์', 'มีนาคม', 'เมษายน',
  'พฤษภาคม', 'มิถุนายน', 'กรกฎาคม', 'สิงหาคม',
  'กันยายน', 'ตุลาคม', 'พฤศจิกายน', 'ธันวาคม',
]

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

const STATUS_CONFIG: Record<BillStatus, { color: string; label: string; icon: React.ReactNode }> = {
  pending: { color: 'orange', label: 'ค้างชำระ', icon: <SyncOutlined spin /> },
  paid: { color: 'green', label: 'ชำระแล้ว', icon: <CheckCircleOutlined /> },
  void: { color: 'red', label: 'ยกเลิก', icon: <CloseCircleOutlined /> },
}

export function BillHistoryPage() {
  const { id: apartmentId } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { message, modal } = AntApp.useApp()

  const [bills, setBills] = useState<Bill[]>([])
  const [loading, setLoading] = useState(true)
  const [year, setYear] = useState(dayjs().year())
  const [monthFilter, setMonthFilter] = useState<number | undefined>()
  const [previewBill, setPreviewBill] = useState<GeneratedBill | null>(null)

  const fetchBills = useCallback(async () => {
    if (!apartmentId) return
    setLoading(true)
    try {
      const data = await billsApi.list(apartmentId, year, monthFilter)
      setBills(data)
    } catch {
      void message.error('โหลดรายการบิลไม่สำเร็จ')
    } finally {
      setLoading(false)
    }
  }, [apartmentId, year, monthFilter, message])

  useEffect(() => {
    void fetchBills()
  }, [fetchBills])

  const yearOptions = useMemo(() => {
    const current = dayjs().year()
    return Array.from({ length: 6 }, (_, i) => current - 2 + i).map((y) => ({
      value: y,
      label: `${y + 543} (${y})`,
    }))
  }, [])

  const monthOptions = useMemo(
    () => [
      { value: undefined as unknown as number, label: 'ทุกเดือน' },
      ...THAI_MONTHS.slice(1).map((label, i) => ({ value: i + 1, label })),
    ],
    [],
  )

  function billToGeneratedBill(bill: Bill): GeneratedBill {
    return {
      title: bill.templateSnapshot.title,
      businessName: bill.templateSnapshot.businessName,
      address: bill.templateSnapshot.address,
      contactLine: bill.templateSnapshot.contactLine,
      logoDataUrl: bill.templateSnapshot.logoDataUrl,
      bankAccountName: bill.templateSnapshot.bankAccountName,
      bankAccountNumber: bill.templateSnapshot.bankAccountNumber,
      bankName: bill.templateSnapshot.bankName,
      dueNotice: bill.templateSnapshot.dueNotice,
      lateFeeNotice: bill.templateSnapshot.lateFeeNotice,
      qrDataUrl: bill.templateSnapshot.qrDataUrl,
      qrCaption: bill.templateSnapshot.qrCaption,
      roomNumber: bill.roomNumber,
      tenantName: bill.tenantName,
      month: bill.month,
      year: bill.year,
      billDate: bill.billDate,
      billNumber: bill.billNumber,
      lines: bill.lines,
      grandTotal: bill.grandTotal,
    }
  }

  async function handleStatusChange(bill: Bill, newStatus: BillStatus) {
    const labels: Record<BillStatus, string> = {
      paid: 'ชำระแล้ว',
      void: 'ยกเลิก',
      pending: 'ค้างชำระ',
    }
    const confirmed = await new Promise<boolean>((resolve) => {
      modal.confirm({
        title: `เปลี่ยนสถานะเป็น "${labels[newStatus]}"?`,
        content:
          newStatus === 'void'
            ? 'การยกเลิกบิลจะลบรายการรายได้ที่เชื่อมโยงด้วย'
            : `บิล ${bill.billNumber} จะถูกเปลี่ยนสถานะ`,
        okText: 'ยืนยัน',
        cancelText: 'ยกเลิก',
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!confirmed) return

    try {
      const updated = await billsApi.updateStatus(bill.id, newStatus)
      setBills((prev) => prev.map((b) => (b.id === updated.id ? updated : b)))
      void message.success(`อัปเดตสถานะ ${bill.billNumber} สำเร็จ`)
    } catch {
      void message.error('อัปเดตสถานะไม่สำเร็จ')
    }
  }

  // Summary stats
  const stats = useMemo(() => {
    const active = bills.filter((b) => b.status !== 'void')
    return {
      total: active.length,
      pending: active.filter((b) => b.status === 'pending').length,
      paid: active.filter((b) => b.status === 'paid').length,
      totalAmount: active.reduce((s, b) => s + b.grandTotal, 0),
      paidAmount: active
        .filter((b) => b.status === 'paid')
        .reduce((s, b) => s + b.grandTotal, 0),
    }
  }, [bills])

  const columns: ColumnsType<Bill> = [
    {
      title: 'เลขบิล',
      dataIndex: 'billNumber',
      key: 'billNumber',
      render: (v: string) => (
        <Text strong className="text-[#1e5a8a]">
          {v}
        </Text>
      ),
    },
    {
      title: 'ห้อง',
      dataIndex: 'roomNumber',
      key: 'roomNumber',
      width: 100,
      render: (v: string) => <Tag color="blue">{v}</Tag>,
    },
    {
      title: 'ผู้เช่า',
      dataIndex: 'tenantName',
      key: 'tenantName',
      ellipsis: true,
      render: (v: string) => v || <Text type="secondary">ว่าง</Text>,
    },
    {
      title: 'ประจำเดือน',
      key: 'period',
      width: 150,
      render: (_: unknown, record: Bill) =>
        `${THAI_MONTHS[record.month]} ${record.year + 543}`,
    },
    {
      title: 'ยอดรวม',
      dataIndex: 'grandTotal',
      key: 'grandTotal',
      width: 130,
      align: 'right',
      render: (v: number) => (
        <Text strong>{thb.format(v)} ฿</Text>
      ),
    },
    {
      title: 'สถานะ',
      dataIndex: 'status',
      key: 'status',
      width: 130,
      render: (status: BillStatus) => {
        const cfg = STATUS_CONFIG[status]
        return (
          <Tag icon={cfg.icon} color={cfg.color}>
            {cfg.label}
          </Tag>
        )
      },
    },
    {
      title: 'วันที่สร้าง',
      dataIndex: 'createdAt',
      key: 'createdAt',
      width: 120,
      render: (v: string) =>
        v ? dayjs(v).format('DD/MM/YYYY') : '-',
    },
    {
      title: 'จัดการ',
      key: 'actions',
      width: 200,
      render: (_: unknown, record: Bill) => (
        <Space size="small" wrap>
          <Button
            size="small"
            icon={<EyeOutlined />}
            onClick={() => setPreviewBill(billToGeneratedBill(record))}
          >
            ดู
          </Button>
          {record.status === 'pending' && (
            <Button
              size="small"
              type="primary"
              icon={<DollarOutlined />}
              onClick={() => handleStatusChange(record, 'paid')}
              className="!bg-green-600 !border-green-600 hover:!bg-green-500"
            >
              ชำระ
            </Button>
          )}
          {record.status !== 'void' && (
            <Button
              size="small"
              danger
              icon={<CloseCircleOutlined />}
              onClick={() => handleStatusChange(record, 'void')}
            >
              ยกเลิก
            </Button>
          )}
          {record.status === 'paid' && (
            <Button
              size="small"
              icon={<SyncOutlined />}
              onClick={() => handleStatusChange(record, 'pending')}
            >
              ค้างชำระ
            </Button>
          )}
        </Space>
      ),
    },
  ]

  return (
    <>
      <div className="mx-auto max-w-6xl space-y-6 p-4 md:p-6">
        {/* Header */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <Space>
            <Button
              icon={<ArrowLeftOutlined />}
              onClick={() => navigate(`/apartments/${apartmentId}/bill-template`)}
            />
            <FileTextOutlined className="text-2xl text-[#1e5a8a]" />
            <Title level={3} className="!mb-0">
              ประวัติบิล
            </Title>
          </Space>
          <Space>
            <Select
              value={year}
              onChange={setYear}
              options={yearOptions}
              style={{ width: 140 }}
            />
            <Select
              value={monthFilter}
              onChange={setMonthFilter}
              options={monthOptions}
              style={{ width: 140 }}
              placeholder="ทุกเดือน"
              allowClear
            />
          </Space>
        </div>

        {/* Stats Cards */}
        <Row gutter={[16, 16]}>
          <Col xs={12} sm={6}>
            <Card size="small" className="!rounded-xl !border-slate-200">
              <Statistic
                title="บิลทั้งหมด"
                value={stats.total}
                prefix={<FileTextOutlined />}
                valueStyle={{ color: '#1e5a8a' }}
              />
            </Card>
          </Col>
          <Col xs={12} sm={6}>
            <Card size="small" className="!rounded-xl !border-orange-200">
              <Statistic
                title="ค้างชำระ"
                value={stats.pending}
                prefix={<SyncOutlined />}
                valueStyle={{ color: '#d97706' }}
              />
            </Card>
          </Col>
          <Col xs={12} sm={6}>
            <Card size="small" className="!rounded-xl !border-green-200">
              <Statistic
                title="ชำระแล้ว"
                value={stats.paid}
                prefix={<CheckCircleOutlined />}
                valueStyle={{ color: '#059669' }}
              />
            </Card>
          </Col>
          <Col xs={12} sm={6}>
            <Card size="small" className="!rounded-xl !border-slate-200">
              <Statistic
                title="ยอดรวม"
                value={stats.totalAmount}
                precision={2}
                suffix="฿"
                prefix={<DollarOutlined />}
                valueStyle={{ color: '#1e5a8a' }}
              />
            </Card>
          </Col>
        </Row>

        {/* Bills Table */}
        <Card className="!rounded-xl !border-slate-200">
          {loading ? (
            <div className="flex justify-center py-12">
              <Spin size="large" />
            </div>
          ) : (
            <Table
              dataSource={bills}
              columns={columns}
              rowKey="id"
              pagination={{
                pageSize: 20,
                showSizeChanger: false,
                showTotal: (total) => `ทั้งหมด ${total} รายการ`,
              }}
              scroll={{ x: 900 }}
              locale={{ emptyText: 'ยังไม่มีบิล' }}
              rowClassName={(record) =>
                record.status === 'void' ? 'opacity-50' : ''
              }
            />
          )}
        </Card>
      </div>

      {/* Print Preview Modal */}
      <Modal
        open={!!previewBill}
        onCancel={() => setPreviewBill(null)}
        width={800}
        footer={[
          <Button key="close" onClick={() => setPreviewBill(null)}>
            ปิด
          </Button>,
          <Button
            key="print"
            type="primary"
            icon={<PrinterOutlined />}
            onClick={() => window.print()}
          >
            พิมพ์
          </Button>,
        ]}
        title={
          <Space>
            <PrinterOutlined />
            <span>ตัวอย่างบิล</span>
          </Space>
        }
      >
        {previewBill && <BillPrintView bills={[previewBill]} onBack={() => setPreviewBill(null)} />}
      </Modal>
    </>
  )
}
