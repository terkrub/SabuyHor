import {
  App as AntApp,
  Alert,
  Button,
  Checkbox,
  DatePicker,
  Input,
  InputNumber,
  Modal,
  Skeleton,
  Tooltip,
  Typography,
} from 'antd'
import { DeleteOutlined, PlusOutlined, SendOutlined } from '@ant-design/icons'
import dayjs, { type Dayjs } from 'dayjs'
import { useEffect, useMemo, useRef, useState } from 'react'
import { billTemplateApi, computeLineTotal, type BillTemplate } from '../lib/billTemplate'
import { type DeductionLine } from '../lib/moveInTemplate'
import {
  moveOutBillsApi,
  type MoveOutBill,
  type MoveOutDraft,
  type MoveOutPrefill,
} from '../lib/moveOutBills'
import { type Room } from '../lib/rooms'
import { MoveOutBillPrintView } from './MoveOutBillPrintView'
import { SendBillToLineModal } from './SendBillToLineModal'

const { Text } = Typography

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

// Common deductions — one tap adds a row with the label prefilled, so the
// owner only types an amount.
const DEDUCTION_PRESETS = [
  'ค่าทำความสะอาด',
  'ค่าซ่อมแซมความเสียหาย',
  'คีย์การ์ด/กุญแจหาย',
]

function newDeductionId(): string {
  return 'ded_' + Math.random().toString(36).slice(2, 9)
}

// Final-period utility line: last recorded reading → reading at handover.
// `after` stays null until the owner types the handover value — it is never
// auto-filled, so a forgotten reading can't silently bill zero usage.
type MeterLineDraft = {
  itemId: string
  label: string
  before: number
  after: number | null
  unitPrice: number
  minCharge?: number
  include: boolean
}

function meterQty(ln: MeterLineDraft): number {
  return ln.after == null ? 0 : Math.max(0, ln.after - ln.before)
}

type Props = {
  open: boolean
  apartmentId: string
  room: Room | null
  onClose: () => void
  onIssued: (bill: MoveOutBill) => void
}

export function MoveOutBillModal({ open, apartmentId, room, onClose, onIssued }: Props) {
  const { message } = AntApp.useApp()
  const [loading, setLoading] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  const [moveOutDate, setMoveOutDate] = useState<Dayjs>(dayjs())
  const [deposit, setDeposit] = useState(0)
  const [keyCount, setKeyCount] = useState(0)
  const [keyFee, setKeyFee] = useState(0)
  const [meterLines, setMeterLines] = useState<MeterLineDraft[]>([])
  const [deductions, setDeductions] = useState<DeductionLine[]>([])
  const [extraRefunds, setExtraRefunds] = useState<DeductionLine[]>([])
  const [note, setNote] = useState('')
  const [issued, setIssued] = useState<MoveOutBill | null>(null)
  const [sendingLine, setSendingLine] = useState(false)
  // Server-side auto-save: hydratedRef gates saving until the initial load
  // (template + prefill + any existing draft) has landed, so hydration never
  // overwrites a real draft with defaults. restoredAt drives the notice.
  const [restoredAt, setRestoredAt] = useState<string | null>(null)
  const hydratedRef = useRef(false)
  const saveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const loadedRef = useRef<{ tpl: BillTemplate | null; prefill: MoveOutPrefill } | null>(null)

  // Prefill from the room on open, reset on close.
  useEffect(() => {
    if (!open) {
      setMoveOutDate(dayjs())
      setDeposit(0)
      setKeyCount(0)
      setKeyFee(0)
      setMeterLines([])
      setDeductions([])
      setExtraRefunds([])
      setNote('')
      setIssued(null)
      setSendingLine(false)
      setRestoredAt(null)
      hydratedRef.current = false
      if (saveTimerRef.current) clearTimeout(saveTimerRef.current)
      return
    }
    if (room) {
      setDeposit(room.deposit ?? 0)
      setKeyCount(room.keyCards ?? 0)
      const planned = room.moveOutAt ? dayjs(room.moveOutAt) : null
      setMoveOutDate(planned && planned.isValid() ? planned : dayjs())
    }
  }, [open, room])

  // Reset all inputs to the freshly-loaded defaults (no draft).
  function applyDefaults(tpl: BillTemplate | null, prefill: MoveOutPrefill) {
    setKeyFee(prefill.keyFee)
    setDeposit(room?.deposit ?? 0)
    setKeyCount(room?.keyCards ?? 0)
    setDeductions([])
    setExtraRefunds([])
    setNote('')
    const planned = room?.moveOutAt ? dayjs(room.moveOutAt) : null
    setMoveOutDate(planned && planned.isValid() ? planned : dayjs())
    const byItem = new Map(prefill.readings.map((r) => [r.itemId, r.before]))
    setMeterLines(
      (tpl?.items ?? [])
        .filter((it) => it.hasMeter)
        .map((it) => ({
          itemId: it.id,
          label: it.label,
          before: byItem.get(it.id) ?? 0,
          after: null,
          unitPrice: it.unitPrice,
          minCharge: it.minCharge ?? undefined,
          include: true,
        })),
    )
  }

  // Restore every input from an auto-saved draft.
  function applyDraft(draft: MoveOutDraft) {
    setDeposit(draft.deposit)
    setKeyCount(draft.keyCount)
    setKeyFee(draft.keyFee)
    setDeductions(draft.deductions ?? [])
    setExtraRefunds(draft.extraRefunds ?? [])
    setNote(draft.note ?? '')
    if (draft.moveOutDate) {
      const d = dayjs(draft.moveOutDate)
      if (d.isValid()) setMoveOutDate(d)
    }
    setMeterLines(
      (draft.meterLines ?? []).map((ln) => ({
        itemId: ln.itemId,
        label: ln.label,
        before: ln.before,
        after: ln.after ?? null,
        unitPrice: ln.unitPrice,
        minCharge: ln.minCharge ?? undefined,
        include: ln.include,
      })),
    )
    setRestoredAt(draft.updatedAt ?? '')
  }

  // Load the monthly template's meter items (water/electric) and auto-fill
  // the "before" with the NEWEST SAVED reading for this room (from any
  // source: monthly bill, move-in bill, or a save-without-billing meter
  // save) — served by the move-out prefill endpoint.
  // The current-meter field is deliberately left EMPTY for the owner.
  useEffect(() => {
    if (!open || !apartmentId || !room) return
    let alive = true
    setLoading(true)
    Promise.all([
      billTemplateApi.fetch(apartmentId),
      moveOutBillsApi.prefill(apartmentId, room.id).catch(() => ({ readings: [], keyFee: 0 })),
      moveOutBillsApi.getDraft(apartmentId, room.id).catch(() => null),
    ])
      .then(([tpl, prefill, draft]) => {
        if (!alive) return
        loadedRef.current = { tpl, prefill }
        if (draft && (draft.meterLines?.length || draft.deductions?.length || draft.extraRefunds?.length || draft.deposit > 0)) {
          applyDraft(draft)
        } else {
          applyDefaults(tpl, prefill)
        }
        // Arm auto-save only after this batch of state lands (the change
        // effects from hydration itself run before this timeout fires).
        setTimeout(() => {
          if (alive) hydratedRef.current = true
        }, 0)
      })
      .catch(() => {
        if (alive) void message.warning('โหลดค่ามิเตอร์ล่าสุดไม่สำเร็จ — สามารถทำรายการต่อได้โดยไม่มีค่าน้ำ/ค่าไฟ')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [open, apartmentId, room, message])

  function updateMeterLine(idx: number, patch: Partial<MeterLineDraft>) {
    setMeterLines((prev) => prev.map((ln, i) => (i === idx ? { ...ln, ...patch } : ln)))
  }

  function buildDraft(): MoveOutDraft {
    return {
      roomId: room?.id ?? '',
      moveOutDate: moveOutDate.format('YYYY-MM-DD'),
      deposit,
      keyCount,
      keyFee,
      meterLines: meterLines.map((ln) => ({
        itemId: ln.itemId,
        label: ln.label,
        before: ln.before,
        after: ln.after,
        unitPrice: ln.unitPrice,
        minCharge: ln.minCharge,
        include: ln.include,
      })),
      deductions,
      extraRefunds,
      note,
    }
  }

  // Debounced server-side auto-save: any edit after hydration re-arms a short
  // timer, so a killed tab (common on iPhone/iPad) loses at most ~a second of
  // typing. Best-effort — a failed save never interrupts the owner.
  useEffect(() => {
    if (!open || !room || issued || !hydratedRef.current) return
    if (saveTimerRef.current) clearTimeout(saveTimerRef.current)
    saveTimerRef.current = setTimeout(() => {
      moveOutBillsApi.saveDraft(apartmentId, buildDraft()).catch(() => undefined)
    }, 800)
    return () => {
      if (saveTimerRef.current) clearTimeout(saveTimerRef.current)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- state snapshot via buildDraft
  }, [open, room, issued, apartmentId, moveOutDate, deposit, keyCount, keyFee, meterLines, deductions, extraRefunds, note])

  // Closing the form mid-way flushes one immediate save so nothing typed in
  // the last second is lost either.
  function handleClose() {
    if (open && room && !issued && hydratedRef.current) {
      if (saveTimerRef.current) clearTimeout(saveTimerRef.current)
      moveOutBillsApi.saveDraft(apartmentId, buildDraft()).catch(() => undefined)
    }
    onClose()
  }

  async function handleDiscardDraft() {
    if (!room) return
    try {
      await moveOutBillsApi.deleteDraft(apartmentId, room.id)
    } catch {
      // best-effort — resetting the form is what matters
    }
    if (loadedRef.current) applyDefaults(loadedRef.current.tpl, loadedRef.current.prefill)
    setRestoredAt(null)
  }

  function addDeduction(label = '') {
    setDeductions((prev) => [...prev, { itemId: newDeductionId(), label, amount: 0 }])
  }

  function updateDeduction(idx: number, patch: Partial<DeductionLine>) {
    setDeductions((prev) => prev.map((d, i) => (i === idx ? { ...d, ...patch } : d)))
  }

  function removeDeduction(idx: number) {
    setDeductions((prev) => prev.filter((_, i) => i !== idx))
  }

  function addExtraRefund(label = '') {
    setExtraRefunds((prev) => [...prev, { itemId: newDeductionId(), label, amount: 0 }])
  }

  function updateExtraRefund(idx: number, patch: Partial<DeductionLine>) {
    setExtraRefunds((prev) => prev.map((d, i) => (i === idx ? { ...d, ...patch } : d)))
  }

  function removeExtraRefund(idx: number) {
    setExtraRefunds((prev) => prev.filter((_, i) => i !== idx))
  }

  const includedMeterLines = useMemo(
    () => meterLines.filter((ln) => ln.include),
    [meterLines],
  )
  const subtotal = useMemo(
    () =>
      includedMeterLines.reduce(
        (s, ln) =>
          ln.after == null
            ? s
            : s + computeLineTotal({ unitPrice: ln.unitPrice, minCharge: ln.minCharge }, meterQty(ln)),
        0,
      ),
    [includedMeterLines],
  )
  const deductionTotal = useMemo(
    () => deductions.reduce((s, d) => s + (d.amount > 0 ? d.amount : 0), 0),
    [deductions],
  )
  const extraRefundTotal = useMemo(
    () => extraRefunds.reduce((s, d) => s + (d.amount > 0 ? d.amount : 0), 0),
    [extraRefunds],
  )
  const keyDeposit = keyCount * keyFee
  const totalReturns = deposit + keyDeposit + extraRefundTotal
  const totalCharges = subtotal + deductionTotal
  const refund = Math.max(0, totalReturns - totalCharges)
  const due = Math.max(0, totalCharges - totalReturns)

  async function handleSubmit() {
    if (!room || !apartmentId) return
    if (deductions.some((d) => d.amount > 0 && !d.label.trim())) {
      void message.error('กรุณากรอกชื่อรายการหักให้ครบ')
      return
    }
    if (extraRefunds.some((d) => d.amount > 0 && !d.label.trim())) {
      void message.error('กรุณากรอกชื่อรายการคืนให้ครบ')
      return
    }
    const missingMeter = includedMeterLines.find((ln) => ln.after == null)
    if (missingMeter) {
      void message.error(
        `กรุณากรอกมิเตอร์ปัจจุบันของ "${missingMeter.label}" หรือเอาเครื่องหมายถูกออกเพื่อไม่คิดค่าใช้จ่าย`,
      )
      return
    }
    const badMeter = includedMeterLines.find((ln) => (ln.after ?? 0) < ln.before)
    if (badMeter) {
      void message.error(`มิเตอร์ปัจจุบันของ "${badMeter.label}" น้อยกว่าค่าก่อนหน้า`)
      return
    }
    setSubmitting(true)
    try {
      const bill = await moveOutBillsApi.create(apartmentId, {
        roomId: room.id,
        moveOutDate: moveOutDate.format('YYYY-MM-DD'),
        deposit,
        keyCount,
        keyFee,
        extraRefunds: extraRefunds.filter((d) => d.label.trim() && d.amount > 0),
        meterReadings: includedMeterLines.map((ln) => ({
          itemId: ln.itemId,
          before: ln.before,
          after: ln.after ?? ln.before,
        })),
        itemOverrides: includedMeterLines.map((ln) => ({
          itemId: ln.itemId,
          unitPrice: ln.unitPrice,
        })),
        deductions: deductions.filter((d) => d.label.trim() && d.amount > 0),
        note: note.trim() || undefined,
      })
      setIssued(bill)
      onIssued(bill)
      void message.success(`ย้ายออกห้อง ${room.number} เรียบร้อย`)
    } catch (err) {
      void message.error((err as { message?: string })?.message ?? 'สร้างบิลย้ายออกไม่สำเร็จ')
    } finally {
      setSubmitting(false)
    }
  }

  // After creation, flip to the fullscreen settlement receipt (same pattern
  // as the move-in bill modal). The room's tenant data is already cleared,
  // so the ส่ง LINE button relies on the LINE identity stored on the bill.
  if (issued) {
    return (
      <>
        <Modal
          open={open}
          footer={null}
          onCancel={onClose}
          width="100%"
          className="!m-0 !max-w-full !p-0"
          styles={{ body: { padding: 0, minHeight: '100vh', backgroundColor: '#f1f5f9' } }}
          destroyOnClose
          closeIcon={null}
        >
          <MoveOutBillPrintView
            bills={[issued]}
            onBack={onClose}
            headerExtra={
              issued.lineUserId ? (
                <Button
                  icon={<SendOutlined />}
                  onClick={() => setSendingLine(true)}
                  style={{ backgroundColor: '#06c755', borderColor: '#06c755', color: '#fff' }}
                >
                  ส่ง LINE
                </Button>
              ) : null
            }
          />
        </Modal>
        <SendBillToLineModal
          open={sendingLine}
          apartmentId={apartmentId}
          bill={sendingLine ? { kind: 'moveOut', data: issued } : null}
          onClose={() => setSendingLine(false)}
        />
      </>
    )
  }

  return (
    <Modal
      open={open}
      onCancel={handleClose}
      title={<span className="text-[#1e5a8a]">🚪 ย้ายออก · ห้อง {room?.number ?? ''}</span>}
      footer={[
        <Button key="cancel" onClick={handleClose} disabled={submitting}>
          ยกเลิก
        </Button>,
        <Button key="submit" type="primary" danger loading={submitting} disabled={loading} onClick={handleSubmit}>
          ยืนยันย้ายออก · {due > 0 ? `เก็บเพิ่ม ${thb.format(due)}` : `คืน ${thb.format(refund)}`} ฿
        </Button>,
      ]}
      destroyOnClose
      width={720}
    >
      {loading ? (
        <Skeleton active paragraph={{ rows: 8 }} />
      ) : (
        <div className="space-y-4">
          {restoredAt !== null && (
            <Alert
              type="info"
              showIcon
              message="กู้คืนข้อมูลที่กรอกค้างไว้ให้อัตโนมัติ"
              description="ระบบบันทึกร่างให้ระหว่างกรอกเสมอ ปิดหน้าจอไปก็กลับมากรอกต่อได้"
              action={
                <Button size="small" onClick={handleDiscardDraft}>
                  เริ่มกรอกใหม่
                </Button>
              }
            />
          )}
          <div className="rounded-lg bg-slate-50 p-3 text-xs sm:text-sm">
            <div>
              ผู้เช่า: <strong>{room?.tenantName || '—'}</strong>
              {room?.tenantPhone ? <span className="text-slate-500"> · {room.tenantPhone}</span> : null}
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <Text type="secondary" className="text-xs">วันที่ย้ายออก</Text>
              <DatePicker
                value={moveOutDate}
                onChange={(d) => d && setMoveOutDate(d)}
                className="!w-full"
                format={(v) => `${v.format('DD/MM')}/${v.year() + 543}`}
              />
            </div>
            <div>
              <Text type="secondary" className="text-xs">เงินประกันที่รับไว้ (บาท)</Text>
              <InputNumber
                min={0}
                step={500}
                value={deposit}
                onChange={(v) => setDeposit(v ?? 0)}
                className="!w-full"
                addonAfter="฿"
              />
            </div>
          </div>

          <div className="rounded-lg border border-slate-200 bg-slate-50/60 p-3">
            <div className="mb-2 flex items-center justify-between">
              <Text strong className="text-sm">เงินมัดจำกุญแจ/คีย์การ์ด</Text>
              <Text strong className="text-slate-700">+{thb.format(keyDeposit)} ฿</Text>
            </div>
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <Tooltip title="จำนวนกุญแจ/คีย์การ์ดที่คืน (ดึงจากข้อมูลห้อง)">
                <InputNumber
                  min={0}
                  value={keyCount}
                  onChange={(v) => setKeyCount(v ?? 0)}
                  size="small"
                  className="!w-[120px]"
                  addonBefore="จำนวน"
                />
              </Tooltip>
              <span className="text-slate-500">×</span>
              <Tooltip title="มัดจำต่อดอก (จำค่าล่าสุดของหอพักนี้)">
                <InputNumber
                  min={0}
                  step={50}
                  value={keyFee}
                  onChange={(v) => setKeyFee(v ?? 0)}
                  size="small"
                  className="!w-[140px]"
                  addonBefore="มัดจำ/ดอก"
                  addonAfter="฿"
                />
              </Tooltip>
            </div>
          </div>

          <div className="rounded-lg border border-sky-200 bg-sky-50/40 p-3 text-sm">
            <div className="mb-2 flex items-center justify-between">
              <Text strong className="text-sky-800">ค่าน้ำ-ค่าไฟงวดสุดท้าย (จดมิเตอร์วันย้ายออก)</Text>
              <Text strong className="text-sky-800">−{thb.format(subtotal)} ฿</Text>
            </div>
            {meterLines.length === 0 ? (
              <div className="text-xs italic text-slate-400">
                ไม่พบรายการมิเตอร์ในรูปแบบบิล — ข้ามค่าน้ำ/ค่าไฟงวดสุดท้าย
              </div>
            ) : (
              <div className="space-y-2">
                {meterLines.map((ln, idx) => {
                  const qty = meterQty(ln)
                  const amount =
                    ln.after == null
                      ? 0
                      : computeLineTotal({ unitPrice: ln.unitPrice, minCharge: ln.minCharge }, qty)
                  const floored =
                    ln.after != null && ln.minCharge != null && ln.unitPrice * qty < ln.minCharge
                  return (
                    <div key={ln.itemId} className="rounded border border-sky-100 bg-white p-2">
                      <div className="mb-1 flex items-center justify-between gap-2">
                        <Checkbox
                          checked={ln.include}
                          onChange={(e) => updateMeterLine(idx, { include: e.target.checked })}
                        >
                          <span className="text-sm">{ln.label}</span>
                        </Checkbox>
                        <Text strong className={ln.include ? 'text-sky-800' : '!text-slate-300'}>
                          {ln.include && ln.after == null ? '— รอจดมิเตอร์' : thb.format(ln.include ? amount : 0)}
                          {ln.include && floored && (
                            <span className="ml-1 text-[10px] font-normal text-amber-600">(ขั้นต่ำ)</span>
                          )}
                        </Text>
                      </div>
                      <div className="flex flex-wrap items-center gap-2 text-xs">
                        <Tooltip title="มิเตอร์ครั้งก่อน (ดึงจากบิลล่าสุด)">
                          <InputNumber
                            min={0}
                            value={ln.before}
                            onChange={(v) => updateMeterLine(idx, { before: v ?? 0 })}
                            size="small"
                            className="!w-[110px]"
                            addonBefore="ก่อน"
                            disabled={!ln.include}
                          />
                        </Tooltip>
                        <Tooltip title="มิเตอร์ปัจจุบัน — กรอกค่าที่จดวันย้ายออก">
                          <InputNumber
                            min={0}
                            value={ln.after}
                            onChange={(v) => updateMeterLine(idx, { after: v })}
                            size="small"
                            className="!w-[130px]"
                            addonBefore="ปัจจุบัน"
                            placeholder="จดวันนี้"
                            disabled={!ln.include}
                          />
                        </Tooltip>
                        <span className={ln.include ? 'text-slate-500' : 'text-slate-300'}>
                          = {thb.format(qty)} หน่วย
                        </span>
                        <Tooltip title="ราคาต่อหน่วย">
                          <InputNumber
                            min={0}
                            step={1}
                            value={ln.unitPrice}
                            onChange={(v) => updateMeterLine(idx, { unitPrice: v ?? 0 })}
                            size="small"
                            className="!w-[110px]"
                            addonAfter="฿"
                            disabled={!ln.include}
                          />
                        </Tooltip>
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>

          <div className="rounded-lg border border-amber-200 bg-amber-50/40 p-3 text-sm">
            <div className="mb-2 flex items-center justify-between">
              <Text strong className="text-amber-700">รายการหักอื่น ๆ</Text>
              <Text strong className="text-amber-700">−{thb.format(deductionTotal)} ฿</Text>
            </div>

            <div className="space-y-2">
              {deductions.map((d, idx) => (
                <div key={d.itemId} className="flex items-center gap-2">
                  <Input
                    placeholder="ชื่อรายการ เช่น ค่าทำความสะอาด"
                    value={d.label}
                    onChange={(e) => updateDeduction(idx, { label: e.target.value })}
                    className="!flex-1"
                    size="small"
                  />
                  <InputNumber
                    min={0}
                    step={100}
                    value={d.amount}
                    onChange={(v) => updateDeduction(idx, { amount: v ?? 0 })}
                    size="small"
                    className="!w-[130px]"
                    addonAfter="฿"
                  />
                  <Button
                    type="text"
                    danger
                    size="small"
                    icon={<DeleteOutlined />}
                    onClick={() => removeDeduction(idx)}
                    aria-label="ลบรายการหัก"
                  />
                </div>
              ))}
              {deductions.length === 0 && (
                <div className="text-xs italic text-slate-400">ไม่มีรายการหักเพิ่มเติม</div>
              )}
            </div>

            <div className="mt-2 flex flex-wrap items-center gap-1.5">
              <Button size="small" type="dashed" icon={<PlusOutlined />} onClick={() => addDeduction()}>
                เพิ่มรายการหัก
              </Button>
              {DEDUCTION_PRESETS.filter(
                (p) => !deductions.some((d) => d.label === p),
              ).map((p) => (
                <Button key={p} size="small" type="dashed" className="!text-xs" onClick={() => addDeduction(p)}>
                  + {p}
                </Button>
              ))}
            </div>
          </div>

          <div className="rounded-lg border border-emerald-200 bg-emerald-50/40 p-3 text-sm">
            <div className="mb-2 flex items-center justify-between">
              <Text strong className="text-emerald-700">รายการคืนเพิ่มเติม</Text>
              <Text strong className="text-emerald-700">+{thb.format(extraRefundTotal)} ฿</Text>
            </div>

            <div className="space-y-2">
              {extraRefunds.map((d, idx) => (
                <div key={d.itemId} className="flex items-center gap-2">
                  <Input
                    placeholder="ชื่อรายการ เช่น ค่าเช่าจ่ายล่วงหน้า"
                    value={d.label}
                    onChange={(e) => updateExtraRefund(idx, { label: e.target.value })}
                    className="!flex-1"
                    size="small"
                  />
                  <InputNumber
                    min={0}
                    step={100}
                    value={d.amount}
                    onChange={(v) => updateExtraRefund(idx, { amount: v ?? 0 })}
                    size="small"
                    className="!w-[130px]"
                    addonAfter="฿"
                  />
                  <Button
                    type="text"
                    danger
                    size="small"
                    icon={<DeleteOutlined />}
                    onClick={() => removeExtraRefund(idx)}
                    aria-label="ลบรายการคืน"
                  />
                </div>
              ))}
              {extraRefunds.length === 0 && (
                <div className="text-xs italic text-slate-400">
                  ไม่มีรายการคืนเพิ่มเติม (เช่น ค่าเช่าที่จ่ายล่วงหน้า)
                </div>
              )}
            </div>

            <div className="mt-2">
              <Button size="small" type="dashed" icon={<PlusOutlined />} onClick={() => addExtraRefund()}>
                เพิ่มรายการคืน
              </Button>
            </div>
          </div>

          <div
            className={`rounded-lg px-3 py-2 text-right ${
              due > 0 ? 'bg-red-50' : 'bg-emerald-50'
            }`}
          >
            <Text type="secondary" className="mr-3 text-xs">
              คืน {thb.format(totalReturns)} − หัก {thb.format(totalCharges)}
            </Text>
            {due > 0 ? (
              <Text strong className="!text-base text-red-700">
                เรียกเก็บเพิ่มจากผู้เช่า {thb.format(due)} ฿
              </Text>
            ) : (
              <Text strong className="!text-base text-emerald-700">
                คืนเงินให้ผู้เช่า {thb.format(refund)} ฿
              </Text>
            )}
          </div>

          <div>
            <Text type="secondary" className="text-xs">หมายเหตุ (แสดงในบิล)</Text>
            <Input.TextArea
              rows={2}
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="เช่น คืนกุญแจครบ สภาพห้องเรียบร้อย"
            />
          </div>

          <Alert
            type="info"
            showIcon
            message="เมื่อยืนยัน ระบบจะ"
            description={
              <ul className="ml-4 list-disc text-xs">
                <li>สร้างบิลย้ายออก / ใบคืนเงินประกัน (PDF · ส่ง LINE ได้)</li>
                <li>บันทึกค่ามิเตอร์สุดท้าย (ต่อเนื่องให้ผู้เช่ารายถัดไป)</li>
                <li>
                  บันทึกรายการ{due > 0 ? ' "ค่าเสียหายย้ายออก" ในรายรับ' : ' "คืนเงินประกัน" ในรายจ่าย'}
                  {' '}(สถานะ "ค้างชำระ")
                </li>
                <li>บันทึกวันที่ย้ายออกลงข้อมูลห้อง</li>
                <li>
                  <strong>ไม่ล้างข้อมูลผู้เช่าอัตโนมัติ</strong> — เมื่อรับกุญแจคืนเรียบร้อย
                  ไปที่ แก้ไขข้อมูลห้อง → ล้างข้อมูลผู้เช่า
                </li>
              </ul>
            }
          />
        </div>
      )}
    </Modal>
  )
}
