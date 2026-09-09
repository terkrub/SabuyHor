import {
  CheckOutlined,
  CloseOutlined,
  DeleteOutlined,
  FileSearchOutlined,
  SearchOutlined,
} from '@ant-design/icons'
import {
  App as AntApp,
  Button,
  Card,
  Checkbox,
  Empty,
  Image,
  Input,
  Modal,
  Segmented,
  Skeleton,
  Tag,
  Typography,
} from 'antd'
import { useEffect, useState } from 'react'
import { useApartmentCtx } from '../lib/layoutCtx'
import { matchesRoomSearch } from '../lib/roomSearch'
import {
  slipReviewApi,
  type SlipReviewFilter,
  type SlipReviewItem,
  type SlipReviewStatus,
} from '../lib/slipReview'

const { Title, Paragraph } = Typography

const thb = new Intl.NumberFormat('th-TH', {
  style: 'currency',
  currency: 'THB',
  maximumFractionDigits: 0,
})

const MONTH_TH = [
  'ม.ค.', 'ก.พ.', 'มี.ค.', 'เม.ย.', 'พ.ค.', 'มิ.ย.',
  'ก.ค.', 'ส.ค.', 'ก.ย.', 'ต.ค.', 'พ.ย.', 'ธ.ค.',
]

const STATUS_META: Record<SlipReviewStatus, { label: string; color: string }> = {
  verified_paid: { label: 'ระบบยืนยันชำระแล้ว', color: 'green' },
  partial_credit: { label: 'ชำระบางส่วน — ยังค้างชำระ', color: 'orange' },
  verified_unmatched: { label: 'ยอดไม่ตรงกับบิล', color: 'gold' },
  verified_wrong_receiver: { label: 'บัญชีผู้รับไม่ตรง', color: 'red' },
  failed_final: { label: 'ระบบตรวจสอบไม่สำเร็จ', color: 'red' },
  manually_approved: { label: 'อนุมัติแล้ว', color: 'green' },
  dismissed: { label: 'ปฏิเสธแล้ว', color: 'default' },
  closed: { label: 'ลบแล้ว', color: 'default' },
  duplicate: { label: 'สลิปซ้ำ', color: 'purple' },
}

const PENDING_STATUSES: SlipReviewStatus[] = [
  'verified_unmatched',
  'verified_wrong_receiver',
  'failed_final',
  // Real money arrived but the bill is still open — the owner has to decide
  // whether to chase the residual, so it belongs in the "needs a decision" tab.
  'partial_credit',
]

function billExpected(b: { grandTotal: number; expectedTotal?: number }) {
  return b.expectedTotal && b.expectedTotal > 0 ? b.expectedTotal : b.grandTotal
}

/** Fetches + renders the stored slip image (zoomable). Falls back to a
 *  placeholder when there's no image or the fetch fails. */
function SlipThumb({ apartmentId, slip }: { apartmentId: string; slip: SlipReviewItem }) {
  const [url, setUrl] = useState<string | null>(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (!slip.hasImage) return
    let alive = true
    let objUrl: string | null = null
    slipReviewApi
      .fetchImage(apartmentId, slip.id)
      .then((blob) => {
        if (!alive) return
        objUrl = URL.createObjectURL(blob)
        setUrl(objUrl)
      })
      .catch(() => alive && setFailed(true))
    return () => {
      alive = false
      if (objUrl) URL.revokeObjectURL(objUrl)
    }
  }, [apartmentId, slip.id, slip.hasImage])

  if (!slip.hasImage || failed) {
    return (
      <div className="flex h-[120px] w-[92px] flex-shrink-0 flex-col items-center justify-center rounded-lg border border-dashed border-slate-200 bg-slate-50 text-center text-[11px] text-slate-400">
        <FileSearchOutlined className="mb-1 text-base" />
        ไม่มีภาพสลิป
      </div>
    )
  }
  if (!url) {
    return <Skeleton.Image active style={{ width: 92, height: 120, borderRadius: 8 }} />
  }
  return (
    <Image
      src={url}
      width={92}
      height={120}
      className="!rounded-lg"
      style={{ objectFit: 'cover', borderRadius: 8 }}
      alt="สลิปจากผู้เช่า"
    />
  )
}

export function SlipReviewPage() {
  const { message } = AntApp.useApp()
  const { apartment } = useApartmentCtx()
  const apartmentId = apartment?.id ?? ''

  const [filter, setFilter] = useState<SlipReviewFilter>('pending')
  const [search, setSearch] = useState('')
  const [data, setData] = useState<{ key: string; items: SlipReviewItem[] } | null>(null)
  const [reloadKey, setReloadKey] = useState(0)

  // Approve picker state.
  const [approving, setApproving] = useState<SlipReviewItem | null>(null)
  const [selectedBills, setSelectedBills] = useState<string[]>([])
  const [busy, setBusy] = useState(false)

  // Reject state.
  const [rejecting, setRejecting] = useState<SlipReviewItem | null>(null)
  const [rejectNote, setRejectNote] = useState('')

  // Close ("already handled") state — separate from reject so the two can
  // never share a stale note between opens.
  const [closing, setClosing] = useState<SlipReviewItem | null>(null)
  const [closeNote, setCloseNote] = useState('')

  // Keyed load — derive "loading" from "data is for a different filter" so the
  // list resets without a synchronous setState inside the effect.
  const loadKey = `${apartmentId}:${filter}:${reloadKey}`
  useEffect(() => {
    if (!apartmentId) return
    const key = `${apartmentId}:${filter}:${reloadKey}`
    let alive = true
    slipReviewApi
      .list(apartmentId, filter)
      .then((list) => alive && setData({ key, items: list }))
      .catch(() => {
        if (!alive) return
        setData({ key, items: [] })
        void message.error('โหลดรายการสลิปไม่สำเร็จ')
      })
    return () => {
      alive = false
    }
  }, [apartmentId, filter, reloadKey, message])

  const loading = !data || data.key !== loadKey
  const items = loading ? null : data.items
  const pendingCount = filter === 'pending' ? items?.length ?? 0 : 0
  const filteredItems =
    items?.filter((slip) =>
      matchesRoomSearch(
        search,
        slip.roomNumber,
        slip.tenantName,
        ...slip.pendingBills.map((b) => b.billNumber),
      ),
    ) ?? null

  function openApprove(slip: SlipReviewItem) {
    // Pre-select the bill whose expected total matches the slip amount.
    const match = slip.amount
      ? slip.pendingBills.find((b) => Math.abs(billExpected(b) - (slip.amount ?? 0)) < 0.5)
      : undefined
    setSelectedBills(match ? [match.id] : [])
    setApproving(slip)
  }

  async function confirmApprove() {
    if (!approving) return
    if (selectedBills.length === 0) {
      void message.warning('กรุณาเลือกบิลที่ต้องการทำเครื่องหมายชำระ')
      return
    }
    setBusy(true)
    try {
      await slipReviewApi.approve(approving.id, selectedBills)
      void message.success('อนุมัติและทำเครื่องหมายชำระเรียบร้อยแล้ว')
      setApproving(null)
      setReloadKey((k) => k + 1)
    } catch (err) {
      void message.error((err as { message?: string }).message ?? 'อนุมัติไม่สำเร็จ')
    } finally {
      setBusy(false)
    }
  }

  async function confirmReject() {
    if (!rejecting) return
    setBusy(true)
    try {
      await slipReviewApi.reject(rejecting.id, rejectNote.trim())
      void message.success('ปฏิเสธสลิปเรียบร้อยแล้ว')
      setRejecting(null)
      setRejectNote('')
      setReloadKey((k) => k + 1)
    } catch (err) {
      void message.error((err as { message?: string }).message ?? 'ปฏิเสธไม่สำเร็จ')
    } finally {
      setBusy(false)
    }
  }

  async function confirmClose() {
    if (!closing) return
    setBusy(true)
    try {
      await slipReviewApi.close(closing.id, closeNote.trim())
      void message.success('ลบรายการเรียบร้อยแล้ว')
      setClosing(null)
      setCloseNote('')
      setReloadKey((k) => k + 1)
    } catch (err) {
      void message.error((err as { message?: string }).message ?? 'ลบไม่สำเร็จ')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-5">
      <div>
        <Title level={3} className="!mb-1 font-display">
          <FileSearchOutlined className="mr-2 text-amber-600" />
          ตรวจสอบสลิป
        </Title>
        <Paragraph className="!mb-0 text-slate-600">
          สลิปที่ระบบตรวจสอบอัตโนมัติไม่สำเร็จ — ดูภาพสลิปแล้วยืนยันการชำระเอง
        </Paragraph>
      </div>

      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <Segmented<SlipReviewFilter>
          value={filter}
          onChange={(v) => setFilter(v)}
          options={[
            { label: `รอตรวจสอบ${pendingCount ? ` (${pendingCount})` : ''}`, value: 'pending' },
            { label: 'ดำเนินการแล้ว', value: 'resolved' },
            { label: 'ทั้งหมด', value: 'all' },
          ]}
        />
        <Input
          allowClear
          prefix={<SearchOutlined className="text-slate-400" />}
          placeholder="ค้นหาห้อง ชื่อผู้เช่า หรือเลขที่บิล"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          className="max-w-md"
          aria-label="ค้นหาห้อง"
        />
      </div>

      {filteredItems === null ? (
        <Card className="border-slate-200">
          <Skeleton active avatar paragraph={{ rows: 3 }} />
        </Card>
      ) : filteredItems.length === 0 ? (
        <Card className="border-slate-200">
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={
              search.trim()
                ? 'ไม่พบสลิปที่ค้นหา'
                : filter === 'pending'
                  ? 'ไม่มีสลิปที่รอตรวจสอบ — ระบบจัดการให้อัตโนมัติทั้งหมด 🎉'
                  : 'ไม่มีรายการ'
            }
          />
        </Card>
      ) : (
        <div className="space-y-4">
          {filteredItems.map((slip) => {
            const meta = STATUS_META[slip.status]
            const isPending = PENDING_STATUSES.includes(slip.status)
            return (
              <Card key={slip.id} className="border-slate-200 shadow-sm" styles={{ body: { padding: 16 } }}>
                <div className="flex gap-4">
                  <SlipThumb apartmentId={apartmentId} slip={slip} />

                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div>
                        <div className="font-medium text-slate-800">
                          ห้อง {slip.roomNumber || '—'} · {slip.tenantName || 'ไม่ทราบชื่อ'}
                        </div>
                        <div className="text-xs text-slate-400">
                          ส่งเมื่อ {new Date(slip.createdAt).toLocaleString('th-TH', {
                            day: 'numeric',
                            month: 'short',
                            hour: '2-digit',
                            minute: '2-digit',
                          })}
                          {slip.transRef ? ` · อ้างอิง ${slip.transRef}` : ''}
                        </div>
                      </div>
                      <Tag color={meta.color} className="!m-0">
                        {meta.label}
                      </Tag>
                    </div>

                    <div className="mt-2.5 flex flex-wrap gap-x-5 gap-y-1 text-sm">
                      <span className="text-slate-500">
                        ยอดในสลิป{' '}
                        <span className="font-display tnum font-medium text-slate-800">
                          {slip.amount && slip.amount > 0 ? thb.format(slip.amount) : '— (อ่านไม่ได้)'}
                        </span>
                      </span>
                      {slip.receiverName && (
                        <span className="text-slate-500">
                          ผู้รับ <span className="text-slate-800">{slip.receiverName}</span>
                        </span>
                      )}
                      {(slip.overpaidAmount ?? 0) > 0 && (
                        <span className="font-medium text-emerald-700">
                          💰 โอนเกิน {thb.format(slip.overpaidAmount ?? 0)} — คืนผู้เช่า
                        </span>
                      )}
                    </div>

                    {slip.pendingBills.length > 0 ? (
                      <div className="mt-2.5 space-y-1.5">
                        {slip.pendingBills.slice(0, 3).map((b) => (
                          <div
                            key={b.id}
                            className="flex items-center justify-between rounded-lg bg-slate-50 px-3 py-1.5 text-xs"
                          >
                            <span className="text-slate-500">
                              บิลค้าง {MONTH_TH[b.month - 1] ?? b.month} {b.year + 543}
                              {b.penaltyAmount && b.penaltyAmount > 0
                                ? ` (รวมค่าปรับ ${thb.format(b.penaltyAmount)})`
                                : ''}
                            </span>
                            <span className="font-display tnum font-medium text-slate-800">
                              {thb.format(billExpected(b))}
                            </span>
                          </div>
                        ))}
                      </div>
                    ) : isPending ? (
                      <div className="mt-2.5 text-xs text-slate-400">ห้องนี้ไม่มีบิลค้างชำระ</div>
                    ) : null}

                    {(slip.status === 'dismissed' || slip.status === 'closed') &&
                      slip.decisionNote && (
                        <div className="mt-2 text-xs text-slate-400">
                          หมายเหตุ: {slip.decisionNote}
                        </div>
                      )}

                    {isPending && (
                      <div className="mt-3 flex flex-wrap justify-end gap-2">
                        {/* Escape hatch for a slip the owner already settled by
                            hand. Labelled ลบ because that is how owners think of
                            it, but it only clears the queue: the row is kept and
                            the tenant hears nothing. Plain (not danger) so the
                            genuinely consequential ปฏิเสธ stays the red one. */}
                        <Button onClick={() => setClosing(slip)} icon={<DeleteOutlined />}>
                          ลบ
                        </Button>
                        <Button danger onClick={() => setRejecting(slip)} icon={<CloseOutlined />}>
                          ปฏิเสธ
                        </Button>
                        <Button
                          type="primary"
                          icon={<CheckOutlined />}
                          disabled={slip.pendingBills.length === 0}
                          className="!bg-emerald-600 hover:!bg-emerald-500 !border-emerald-600"
                          onClick={() => openApprove(slip)}
                        >
                          อนุมัติ &amp; ทำเครื่องหมายชำระ
                        </Button>
                      </div>
                    )}
                  </div>
                </div>
              </Card>
            )
          })}
        </div>
      )}

      {/* Approve — pick which bill(s) this slip pays */}
      <Modal
        open={approving !== null}
        title="ยืนยันการชำระ"
        okText="ยืนยัน & ทำเครื่องหมายชำระ"
        cancelText="ยกเลิก"
        onOk={confirmApprove}
        confirmLoading={busy}
        okButtonProps={{ disabled: selectedBills.length === 0 }}
        onCancel={() => setApproving(null)}
      >
        <Paragraph className="!mb-3 text-sm text-slate-600">
          เลือกบิลที่สลิปนี้ชำระ — ระบบจะทำเครื่องหมายชำระและแจ้งผู้เช่าทาง LINE
        </Paragraph>
        <Checkbox.Group
          value={selectedBills}
          onChange={(v) => setSelectedBills(v as string[])}
          className="!flex !flex-col !gap-2"
        >
          {(approving?.pendingBills ?? []).map((b) => (
            <Checkbox key={b.id} value={b.id} className="!ml-0 w-full">
              <span className="inline-flex w-full items-center justify-between gap-4">
                <span>
                  บิล {MONTH_TH[b.month - 1] ?? b.month} {b.year + 543}
                </span>
                <span className="font-display tnum font-medium text-slate-700">
                  {thb.format(billExpected(b))}
                </span>
              </span>
            </Checkbox>
          ))}
        </Checkbox.Group>
        {approving?.amount != null && approving.amount > 0 && (() => {
          const selectedTotal = (approving.pendingBills ?? [])
            .filter((b) => selectedBills.includes(b.id))
            .reduce((s, b) => s + billExpected(b), 0)
          const diff = approving.amount - selectedTotal
          return (
            <div className="mt-3 rounded bg-slate-50 px-3 py-2 text-xs text-slate-600">
              ยอดสลิป <strong>{thb.format(approving.amount)}</strong>
              {' · '}บิลที่เลือก <strong>{thb.format(selectedTotal)}</strong>
              {selectedTotal > 0 && diff > 0.01 && (
                <span className="text-emerald-700"> — โอนเกิน {thb.format(diff)} (ควรคืนผู้เช่า)</span>
              )}
              {selectedTotal > 0 && diff < -0.01 && (
                <span className="text-amber-700"> — ขาดอีก {thb.format(-diff)}</span>
              )}
            </div>
          )
        })()}
      </Modal>

      {/* Reject — optional note to the tenant */}
      <Modal
        open={rejecting !== null}
        title="ปฏิเสธสลิป"
        okText="ปฏิเสธ"
        okButtonProps={{ danger: true }}
        cancelText="ยกเลิก"
        onOk={confirmReject}
        confirmLoading={busy}
        onCancel={() => {
          setRejecting(null)
          setRejectNote('')
        }}
      >
        <Paragraph className="!mb-2 text-sm text-slate-600">
          ผู้เช่าจะได้รับข้อความให้ส่งสลิปใหม่ ระบุเหตุผลเพิ่มเติมได้ (ไม่บังคับ)
        </Paragraph>
        <Input.TextArea
          rows={3}
          value={rejectNote}
          onChange={(e) => setRejectNote(e.target.value)}
          placeholder="เช่น สลิปไม่ชัด / ยอดไม่ถูกต้อง / โอนผิดบัญชี"
          maxLength={300}
        />
      </Modal>

      {/* Close — for a slip already settled outside this queue. The copy spells
          out the two things that make it different from ปฏิเสธ: the tenant
          hears nothing, and no bill changes. */}
      <Modal
        open={closing !== null}
        title="ลบสลิปออกจากคิว"
        okText="ลบ"
        cancelText="ยกเลิก"
        onOk={confirmClose}
        confirmLoading={busy}
        onCancel={() => {
          setClosing(null)
          setCloseNote('')
        }}
      >
        <Paragraph className="!mb-2 text-sm text-slate-600">
          ใช้เมื่อจัดการสลิปนี้เรียบร้อยแล้วด้วยวิธีอื่น (เช่น ทำเครื่องหมายชำระเอง หรือรับเงินสด)
          <br />
          <strong>ผู้เช่าจะไม่ได้รับข้อความแจ้งเตือน</strong> และสถานะบิลจะไม่ถูกเปลี่ยน —
          รายการจะหายออกจากคิวนี้ และยังเก็บไว้ในแท็บ “ดำเนินการแล้ว” เผื่อต้องตรวจสอบย้อนหลัง
        </Paragraph>
        <Input.TextArea
          rows={3}
          value={closeNote}
          onChange={(e) => setCloseNote(e.target.value)}
          placeholder="บันทึกช่วยจำ เช่น รับเงินสดแล้ว / ทำเครื่องหมายชำระเอง (ไม่บังคับ)"
          maxLength={300}
        />
      </Modal>
    </div>
  )
}
