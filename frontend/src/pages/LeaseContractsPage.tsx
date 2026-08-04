import {
  CopyOutlined,
  DownloadOutlined,
  EyeOutlined,
  PlusOutlined,
  SearchOutlined,
  SendOutlined,
  StopOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  DatePicker,
  Drawer,
  Input,
  InputNumber,
  Modal,
  Segmented,
  Select,
  Table,
  Tag,
  Typography,
} from 'antd'
import dayjs, { type Dayjs } from 'dayjs'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useParams } from 'react-router-dom'
import { LeaseContractView } from '../components/LeaseContractView'
import { LeasePdfViewer } from '../components/LeasePdfViewer'
import { buildLeaseFieldTexts } from '../lib/leaseSignedPdf'
import {
  leaseContractsApi,
  leaseStatusDisplay,
  leaseTemplateApi,
  type LeaseContract,
} from '../lib/leaseContract'
import { lineUsersApi, type LineUser } from '../lib/lineSettings'
import { matchesRoomSearch } from '../lib/roomSearch'
import { rooms as roomsApi, type Room } from '../lib/rooms'
import { THAI_DATE_PICKER_FORMAT, thaiBuddhistPickerLocale } from '../lib/thaiDatePicker'

const { Text } = Typography
const { TextArea } = Input

const thb = new Intl.NumberFormat('th-TH')

function thaiShortDate(yyyymmdd?: string): string {
  if (!yyyymmdd) return '—'
  const [y, m, d] = yyyymmdd.split('-')
  if (!y || !m || !d) return yyyymmdd
  return `${d}/${m}/${Number(y) + 543}`
}

export function LeaseContractsPage() {
  const { id: apartmentId = '' } = useParams<{ id: string }>()
  const { message, modal } = AntApp.useApp()

  const [contracts, setContracts] = useState<LeaseContract[]>([])
  const [roomList, setRoomList] = useState<Room[]>([])
  const [lineUsers, setLineUsers] = useState<LineUser[]>([])
  const [loading, setLoading] = useState(true)
  const [statusFilter, setStatusFilter] = useState<string>('all')
  const [search, setSearch] = useState('')

  // Issue-modal state
  const [issueOpen, setIssueOpen] = useState(false)
  const [issueRoomId, setIssueRoomId] = useState<string>()
  const [issueTenant, setIssueTenant] = useState('')
  const [issuePhone, setIssuePhone] = useState('')
  const [issueRent, setIssueRent] = useState<number>()
  const [issueDeposit, setIssueDeposit] = useState<number>()
  const [issueMonths, setIssueMonths] = useState<number>(12)
  const [issueStart, setIssueStart] = useState<Dayjs>(dayjs())
  const [issuing, setIssuing] = useState(false)

  // Detail drawer + send modal state
  const [viewContract, setViewContract] = useState<LeaseContract | null>(null)
  const [sendContract, setSendContract] = useState<LeaseContract | null>(null)
  const [sendRecipient, setSendRecipient] = useState<string>()
  const [sendMessage, setSendMessage] = useState('')
  const [sending, setSending] = useState(false)
  const [pdfLoading, setPdfLoading] = useState(false)
  const viewRef = useRef<HTMLDivElement>(null)

  const reload = useCallback(async () => {
    if (!apartmentId) return
    try {
      const res = await leaseContractsApi.list(apartmentId)
      setContracts(res.contracts)
    } catch (err: any) {
      void message.error(err.message ?? 'โหลดรายการสัญญาไม่สำเร็จ')
    }
  }, [apartmentId, message])

  useEffect(() => {
    if (!apartmentId) return
    let alive = true
    setLoading(true)
    Promise.all([
      leaseContractsApi.list(apartmentId),
      roomsApi.list(apartmentId),
      lineUsersApi.list(apartmentId),
      leaseTemplateApi.fetch(apartmentId).catch(() => null),
    ])
      .then(([res, rms, users, tpl]) => {
        if (!alive) return
        setContracts(res.contracts)
        setRoomList(rms)
        setLineUsers(users.filter((u) => !u.unfollowedAt))
        if (tpl?.defaultContractMonths) setIssueMonths(tpl.defaultContractMonths)
      })
      .catch((err: any) => {
        if (alive) void message.error(err.message ?? 'โหลดข้อมูลไม่สำเร็จ')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [apartmentId, message])

  const roomsById = useMemo(() => {
    const m = new Map<string, Room>()
    roomList.forEach((r) => m.set(r.id, r))
    return m
  }, [roomList])

  const filtered = useMemo(
    () =>
      contracts.filter(
        (c) =>
          (statusFilter === 'all' || c.status === statusFilter) &&
          matchesRoomSearch(search, c.roomNumber, c.tenantName, c.tenantPhone, c.contractNumber),
      ),
    [contracts, statusFilter, search],
  )

  // Prefill the issue modal whenever a room is picked.
  function pickIssueRoom(roomId: string) {
    setIssueRoomId(roomId)
    const room = roomsById.get(roomId)
    if (!room) return
    setIssueTenant(room.tenantName ?? '')
    setIssuePhone(room.tenantPhone ?? '')
    setIssueRent(room.roomPrice && room.roomPrice > 0 ? room.roomPrice : undefined)
    setIssueDeposit(room.deposit > 0 ? room.deposit : undefined)
  }

  async function handleIssue() {
    if (!issueRoomId) {
      void message.warning('กรุณาเลือกห้อง')
      return
    }
    if (!issueTenant.trim()) {
      void message.warning('กรุณากรอกชื่อผู้เช่า')
      return
    }
    setIssuing(true)
    try {
      const created = await leaseContractsApi.create(apartmentId, {
        roomId: issueRoomId,
        tenantName: issueTenant.trim(),
        tenantPhone: issuePhone.trim(),
        rentAmount: issueRent,
        depositAmount: issueDeposit,
        contractMonths: issueMonths,
        startDate: issueStart.format('YYYY-MM-DD'),
      })
      setIssueOpen(false)
      setIssueRoomId(undefined)
      setIssueTenant('')
      setIssuePhone('')
      await reload()
      void message.success('ออกสัญญาเรียบร้อย — ส่งให้ผู้เช่าเซ็นได้เลย')
      openSendModal(created)
    } catch (err: any) {
      void message.error(err.message ?? 'ออกสัญญาไม่สำเร็จ')
    } finally {
      setIssuing(false)
    }
  }

  function openSendModal(c: LeaseContract) {
    setSendContract(c)
    setSendMessage('')
    // Default recipient: previous recipient on re-send (only if still an
    // active follower — otherwise the Select would show a raw LINE id), else
    // the LINE user linked to the contract's room. The owner can — and
    // should — change it when the room link still points at the previous
    // tenant.
    const prevStillActive = lineUsers.find((u) => u.lineUserId === c.sentToLineUserId)
    const roomLinked = lineUsers.find((u) => u.roomId === c.roomId)
    setSendRecipient(prevStillActive?.lineUserId ?? roomLinked?.lineUserId)
  }

  async function handleSend() {
    if (!sendContract) return
    if (!sendRecipient) {
      void message.warning('กรุณาเลือกผู้รับ')
      return
    }
    setSending(true)
    try {
      const res = await leaseContractsApi.sendLine(sendContract.id, {
        lineUserId: sendRecipient,
        customMessage: sendMessage.trim() || undefined,
      })
      void message.success(`ส่งสัญญาให้ ${res.sentToDisplayName || 'ผู้เช่า'} ทาง LINE แล้ว`)
      setSendContract(null)
      await reload()
    } catch (err: any) {
      void message.error(err.message ?? 'ส่งไม่สำเร็จ')
    } finally {
      setSending(false)
    }
  }

  async function handleCopyLink(c: LeaseContract) {
    try {
      const url = await leaseContractsApi.shareLink(c.id)
      const absolute = url.startsWith('http') ? url : `${window.location.origin}${url}`
      await navigator.clipboard.writeText(absolute)
      void message.success('คัดลอกลิงก์เซ็นสัญญาแล้ว (ลิงก์ใช้ได้ 7 วัน)')
    } catch (err: any) {
      void message.error(err.message ?? 'คัดลอกลิงก์ไม่สำเร็จ')
    }
  }

  async function openView(c: LeaseContract) {
    try {
      const full = await leaseContractsApi.get(c.id)
      setViewContract(full)
    } catch (err: any) {
      void message.error(err.message ?? 'โหลดสัญญาไม่สำเร็จ')
    }
  }

  async function handleDownloadPdf() {
    if (!viewContract) return
    setPdfLoading(true)
    try {
      const isPdf =
        viewContract.mode === 'pdf' || !!viewContract.pdfSnapshot?.pdfDataUrl
      if (isPdf) {
        // Stamp the stored signatures into the owner's uploaded PDF.
        const { downloadSignedLeasePdf } = await import('../lib/leaseSignedPdf')
        await downloadSignedLeasePdf(viewContract)
      } else if (viewRef.current) {
        const { exportBillsToPdf } = await import('../lib/pdfExport')
        await exportBillsToPdf(viewRef.current, [
          `lease-${viewContract.roomNumber}-${viewContract.startDate}.pdf`,
        ])
      }
    } catch (err: any) {
      void message.error(err.message ?? 'สร้าง PDF ไม่สำเร็จ')
    } finally {
      setPdfLoading(false)
    }
  }

  function handleCancel(c: LeaseContract) {
    let reason = ''
    modal.confirm({
      title: 'ยกเลิกสัญญานี้?',
      content: (
        <div className="space-y-2">
          <div>
            สัญญา {c.contractNumber} ห้อง {c.roomNumber}
            {c.status === 'signed' && ' — สัญญานี้ถูกเซ็นแล้ว การยกเลิกต้องระบุเหตุผล'}
          </div>
          <Input
            placeholder={c.status === 'signed' ? 'เหตุผล (จำเป็น)' : 'เหตุผล (ถ้ามี)'}
            onChange={(e) => {
              reason = e.target.value
            }}
          />
        </div>
      ),
      okText: 'ยกเลิกสัญญา',
      okButtonProps: { danger: true },
      cancelText: 'กลับ',
      async onOk() {
        if (c.status === 'signed' && !reason.trim()) {
          void message.warning('กรุณาระบุเหตุผล')
          return Promise.reject()
        }
        try {
          await leaseContractsApi.cancel(c.id, reason.trim())
          void message.success('ยกเลิกสัญญาแล้ว — ลิงก์เซ็นเดิมใช้ไม่ได้อีกต่อไป')
          await reload()
        } catch (err: any) {
          void message.error(err.message ?? 'ยกเลิกไม่สำเร็จ')
          return Promise.reject()
        }
      },
    })
  }

  const recipientOptions = lineUsers.map((u) => {
    const room = u.roomId ? roomsById.get(u.roomId) : undefined
    return {
      value: u.lineUserId,
      label: room ? `${u.displayName} · ห้อง ${room.number}` : `${u.displayName} · ยังไม่เชื่อมห้อง`,
    }
  })

  const columns = [
    {
      title: 'เลขที่สัญญา',
      dataIndex: 'contractNumber',
      key: 'contractNumber',
      width: 175,
      render: (v: string) => <span className="whitespace-nowrap font-medium">{v}</span>,
    },
    {
      title: 'ห้อง',
      dataIndex: 'roomNumber',
      key: 'roomNumber',
      width: 70,
    },
    {
      title: 'ผู้เช่า',
      dataIndex: 'tenantName',
      key: 'tenantName',
      width: 140,
      ellipsis: true,
    },
    {
      title: 'ช่วงสัญญา',
      key: 'period',
      width: 180,
      render: (_: unknown, c: LeaseContract) => (
        <span className="whitespace-nowrap text-sm">
          {thaiShortDate(c.startDate)} – {thaiShortDate(c.endDate)}
        </span>
      ),
    },
    {
      title: 'ค่าเช่า',
      dataIndex: 'rentAmount',
      key: 'rentAmount',
      width: 100,
      align: 'right' as const,
      render: (v: number) => <span className="whitespace-nowrap">฿{thb.format(v)}</span>,
    },
    {
      title: 'สถานะ',
      key: 'status',
      width: 110,
      render: (_: unknown, c: LeaseContract) => {
        const meta = leaseStatusDisplay(c)
        return <Tag color={meta.color}>{meta.label}</Tag>
      },
    },
    {
      title: 'ส่งถึง',
      key: 'sentTo',
      width: 140,
      ellipsis: true,
      render: (_: unknown, c: LeaseContract) =>
        c.sentToDisplayName ? (
          <span className="text-sm text-slate-500">{c.sentToDisplayName}</span>
        ) : (
          <span className="text-sm text-slate-300">—</span>
        ),
    },
    {
      title: 'จัดการ',
      key: 'actions',
      fixed: 'right' as const,
      width: 210,
      render: (_: unknown, c: LeaseContract) => (
        <div className="flex flex-wrap gap-1">
          <Button size="small" icon={<EyeOutlined />} onClick={() => void openView(c)}>
            ดู
          </Button>
          {(c.status === 'draft' || c.status === 'sent') && (
            <>
              <Button
                size="small"
                type="primary"
                icon={<SendOutlined />}
                onClick={() => openSendModal(c)}
              >
                {c.status === 'sent' ? 'ส่งซ้ำ' : 'ส่ง LINE'}
              </Button>
              <Button
                size="small"
                icon={<CopyOutlined />}
                onClick={() => void handleCopyLink(c)}
                aria-label="คัดลอกลิงก์เซ็น"
              />
            </>
          )}
          {c.status !== 'cancelled' && (
            <Button
              size="small"
              danger
              icon={<StopOutlined />}
              onClick={() => handleCancel(c)}
              aria-label="ยกเลิกสัญญา"
            />
          )}
        </div>
      ),
    },
  ]

  return (
    <div className="mx-auto max-w-6xl">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="font-display text-xl font-semibold text-slate-800">สัญญาเช่า</h1>
          <Text type="secondary" className="text-sm">
            ออกสัญญา ส่งให้ผู้เช่าเซ็นทาง LINE และติดตามสถานะการเซ็น
          </Text>
        </div>
        <Button type="primary" icon={<PlusOutlined />} onClick={() => setIssueOpen(true)}>
          ออกสัญญาใหม่
        </Button>
      </div>

      <div className="mb-3 flex flex-wrap items-center gap-3">
        <Segmented
          value={statusFilter}
          onChange={(v) => setStatusFilter(String(v))}
          options={[
            { label: 'ทั้งหมด', value: 'all' },
            { label: 'ร่าง', value: 'draft' },
            { label: 'รอเซ็น', value: 'sent' },
            { label: 'เซ็นแล้ว', value: 'signed' },
            { label: 'ยกเลิก', value: 'cancelled' },
          ]}
        />
        <Input
          allowClear
          prefix={<SearchOutlined className="text-slate-400" />}
          placeholder="ค้นหาห้อง ชื่อผู้เช่า หรือเบอร์โทร"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          className="max-w-md"
          aria-label="ค้นหาห้อง"
        />
      </div>

      <Table
        rowKey="id"
        loading={loading}
        columns={columns}
        dataSource={filtered}
        scroll={{ x: 1055 }}
        pagination={{ pageSize: 20, hideOnSinglePage: true }}
        locale={{ emptyText: 'ยังไม่มีสัญญา — กด "ออกสัญญาใหม่" เพื่อเริ่ม' }}
      />

      {/* ── Issue modal ── */}
      <Modal
        title="ออกสัญญาเช่าใหม่"
        open={issueOpen}
        onCancel={() => setIssueOpen(false)}
        onOk={() => void handleIssue()}
        okText="ออกสัญญา"
        cancelText="ยกเลิก"
        confirmLoading={issuing}
        destroyOnHidden
      >
        <div className="space-y-3 py-2">
          <div>
            <Text type="secondary" className="text-xs">ห้อง</Text>
            <Select
              className="w-full"
              placeholder="เลือกห้อง"
              value={issueRoomId}
              onChange={pickIssueRoom}
              showSearch
              optionFilterProp="label"
              options={roomList.map((r) => ({
                value: r.id,
                label: r.tenantName ? `ห้อง ${r.number} · ${r.tenantName}` : `ห้อง ${r.number} (ว่าง)`,
              }))}
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <Text type="secondary" className="text-xs">ชื่อผู้เช่า</Text>
              <Input value={issueTenant} onChange={(e) => setIssueTenant(e.target.value)} />
            </div>
            <div>
              <Text type="secondary" className="text-xs">เบอร์โทร</Text>
              <Input value={issuePhone} onChange={(e) => setIssuePhone(e.target.value)} />
            </div>
            <div>
              <Text type="secondary" className="text-xs">ค่าเช่า (บาท/เดือน)</Text>
              <InputNumber
                className="w-full"
                min={0}
                value={issueRent}
                onChange={(v) => setIssueRent(v ?? undefined)}
                placeholder="ตามหอพัก"
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">เงินประกัน (บาท)</Text>
              <InputNumber
                className="w-full"
                min={0}
                value={issueDeposit}
                onChange={(v) => setIssueDeposit(v ?? undefined)}
                placeholder="ตามห้อง"
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">ระยะเวลา (เดือน)</Text>
              <InputNumber
                className="w-full"
                min={1}
                max={60}
                value={issueMonths}
                onChange={(v) => setIssueMonths(v ?? 12)}
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">วันเริ่มสัญญา</Text>
              <DatePicker
                className="w-full"
                value={issueStart}
                onChange={(d) => d && setIssueStart(d)}
                format={THAI_DATE_PICKER_FORMAT}
                locale={thaiBuddhistPickerLocale}
                allowClear={false}
              />
            </div>
          </div>
        </div>
      </Modal>

      {/* ── Send-via-LINE modal (owner picks the recipient) ── */}
      <Modal
        title={`ส่งสัญญาให้เซ็นทาง LINE — ห้อง ${sendContract?.roomNumber ?? ''}`}
        open={!!sendContract}
        onCancel={() => setSendContract(null)}
        onOk={() => void handleSend()}
        okText="ส่งสัญญา"
        cancelText="ยกเลิก"
        confirmLoading={sending}
        destroyOnHidden
      >
        <div className="space-y-3 py-2">
          <div>
            <Text type="secondary" className="text-xs">
              ผู้รับ (ผู้ใช้ LINE ของหอพัก)
            </Text>
            <Select
              className="w-full"
              placeholder="เลือกผู้เช่าที่จะรับสัญญา"
              value={sendRecipient}
              onChange={setSendRecipient}
              showSearch
              optionFilterProp="label"
              options={recipientOptions}
              notFoundContent="ยังไม่มีผู้ใช้ LINE — ให้ผู้เช่าแอดเพื่อน OA ก่อน"
            />
            <div className="mt-1 text-xs text-amber-600">
              ⚠️ ตรวจสอบว่าเลือกผู้เช่าคนใหม่ ไม่ใช่ผู้เช่าเดิมของห้อง
            </div>
          </div>
          <div>
            <Text type="secondary" className="text-xs">ข้อความเพิ่มเติม (ถ้ามี)</Text>
            <TextArea
              rows={2}
              value={sendMessage}
              onChange={(e) => setSendMessage(e.target.value)}
              placeholder="เช่น สวัสดีค่ะ รบกวนอ่านและเซ็นสัญญาภายใน 7 วันนะคะ"
            />
          </div>
          <div className="rounded-lg bg-slate-50 p-2 text-xs text-slate-500">
            ผู้เช่าจะได้รับลิงก์สำหรับอ่านสัญญาและเซ็นชื่อบนมือถือ (ลิงก์ใช้ได้ 7 วัน
            ส่งซ้ำได้ฟรี)
          </div>
        </div>
      </Modal>

      {/* ── Detail drawer ── */}
      <Drawer
        title={
          viewContract
            ? `${viewContract.contractNumber} · ${leaseStatusDisplay(viewContract).label}`
            : ''
        }
        open={!!viewContract}
        onClose={() => setViewContract(null)}
        width={860}
        extra={
          <Button
            icon={<DownloadOutlined />}
            loading={pdfLoading}
            onClick={() => void handleDownloadPdf()}
          >
            ดาวน์โหลด PDF
          </Button>
        }
      >
        {viewContract &&
          (viewContract.mode === 'pdf' || viewContract.pdfSnapshot?.pdfDataUrl ? (
            viewContract.pdfSnapshot?.pdfDataUrl ? (
              <LeasePdfViewer
                pdfDataUrl={viewContract.pdfSnapshot.pdfDataUrl}
                fields={viewContract.pdfSnapshot.signatureFields ?? []}
                tenantSignatureDataUrl={
                  viewContract.status === 'signed'
                    ? viewContract.tenantSignatureDataUrl
                    : undefined
                }
                ownerSignatureDataUrl={viewContract.headerSnapshot.ownerSignatureDataUrl}
                fieldTexts={buildLeaseFieldTexts(viewContract)}
                showPlaceholders={viewContract.status !== 'signed'}
              />
            ) : (
              <div className="p-6 text-center text-sm text-slate-500">
                ไม่พบไฟล์ PDF ของสัญญานี้
              </div>
            )
          ) : (
            <div ref={viewRef}>
              <LeaseContractView contract={viewContract} className="my-0 shadow-none" />
            </div>
          ))}
      </Drawer>
    </div>
  )
}
