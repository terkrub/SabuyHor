import { App as AntApp, Modal, Progress } from 'antd'
import { useEffect, useMemo, useRef, useState } from 'react'
import { captureBill } from '../lib/billCapture'
import { exportBillsToPdf } from '../lib/pdfExport'
import { type GeneratedBill } from '../lib/billTemplate'
import { lineSendApi } from '../lib/lineSettings'
import { useServiceRates } from '../lib/serviceRates'

const THAI_MONTHS = [
  'มกราคม', 'กุมภาพันธ์', 'มีนาคม', 'เมษายน',
  'พฤษภาคม', 'มิถุนายน', 'กรกฎาคม', 'สิงหาคม',
  'กันยายน', 'ตุลาคม', 'พฤศจิกายน', 'ธันวาคม',
]

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

/** Render YYYY-MM-DD as "DD เดือนไทย พ.ศ." for the print view's
 *  prominent due-date line. Falls back to the raw string if parsing
 *  fails so we never silently drop the field. */
function formatDueDate(yyyyMmDd: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(yyyyMmDd)
  if (!m) return yyyyMmDd
  const year = Number(m[1])
  const month = Number(m[2])
  const day = Number(m[3])
  if (!year || !month || !day) return yyyyMmDd
  return `${day} ${THAI_MONTHS[month - 1] ?? ''} ${year + 543}`.trim()
}

type Props = {
  bills: GeneratedBill[]
  onBack?: () => void
  /** When true, automatically trigger handleSendAllToLine() on mount.
   *  Used by BillHistoryPage's "ส่ง LINE ค้างชำระทั้งหมด" one-click flow.
   *  Only fires once per mount; the existing confirm modal still appears
   *  so the owner has a final chance to cancel. */
  autoSendAll?: boolean
  /** Credits charged per bill sent (1, or 2 when slip auto-verify is on).
   *  When set, the bulk-send confirm shows the exact per-bill cost. */
  creditPerBill?: number
  /** Called after a send batch so the host can refresh the credit balance.
   *  Its presence also marks an authenticated (charged) context — the credit
   *  note in the confirm only shows when this is provided, so the public bill
   *  page stays unaffected. */
  onCreditsChanged?: () => void
}

export function BillPrintView({ bills, onBack, autoSendAll, creditPerBill, onCreditsChanged }: Props) {
  const { message, modal } = AntApp.useApp()
  const rates = useServiceRates()
  const pagesRef = useRef<HTMLDivElement>(null)
  const [pdfLoading, setPdfLoading] = useState(false)
  const [sendingLine, setSendingLine] = useState(false)
  const [sendProgress, setSendProgress] = useState({ current: 0, total: 0 })
  // Guard so the autoSendAll effect doesn't refire after sending finishes.
  const autoSentRef = useRef(false)

  // Bills with persisted IDs are the only ones the LINE batch-send can
  // target. Pure preview bills (no `id`) hide the button entirely.
  const sendableBills = useMemo(
    () =>
      bills
        .map((bill, idx) => ({ bill, idx }))
        .filter((entry) => !!entry.bill.id),
    [bills],
  )

  async function handleDownloadPdf() {
    if (!pagesRef.current) return
    setPdfLoading(true)
    try {
      const filenames = bills.map(bill => `bill-${bill.roomNumber}-${bill.month}-${bill.year}.pdf`)
      const zipFilename = bills.length > 0
        ? `bills-${bills.length}-rooms-${bills[0].month}-${bills[0].year}.zip`
        : undefined
      await exportBillsToPdf(pagesRef.current, filenames, zipFilename)
    } finally {
      setPdfLoading(false)
    }
  }

  async function handleSendAllToLine() {
    if (!pagesRef.current || sendableBills.length === 0) return

    const confirmed = await new Promise<boolean>((resolve) => {
      modal.confirm({
        title: `ส่งบิลทั้งหมด ${sendableBills.length} ใบทาง LINE?`,
        content: (
          <div className="text-sm">
            <div>
              แต่ละบิลจะถูกส่งให้เฉพาะผู้เช่าของห้องนั้นที่เชื่อม LINE ไว้แล้ว
              ห้องที่ยังไม่ได้เชื่อมจะข้ามและรายงานในตอนท้าย
            </div>
            {onCreditsChanged && (
              <div className="mt-2 text-slate-500">
                {creditPerBill
                  ? `ใช้ ${creditPerBill} เครดิตต่อใบ — สูงสุด ${sendableBills.length * creditPerBill} เครดิต`
                  : `การส่งใช้เครดิต (${rates.lineSendCharge} เครดิต/ใบ หรือ ${rates.lineSendVerifiedCharge} เมื่อเปิดตรวจสลิป)`}
                {' '}· บิลที่เคยส่งแล้วส่งซ้ำได้ฟรี
              </div>
            )}
          </div>
        ),
        okText: 'ส่ง',
        cancelText: 'ยกเลิก',
        onOk: () => resolve(true),
        onCancel: () => resolve(false),
      })
    })
    if (!confirmed) return

    setSendingLine(true)
    setSendProgress({ current: 0, total: sendableBills.length })

    // The print view renders one .pdf-page per bill in the same order as
    // `bills`. Use the original index to grab the matching DOM node.
    const pages = Array.from(
      pagesRef.current.querySelectorAll<HTMLElement>('.pdf-page'),
    )

    let success = 0
    let outOfCredits = false
    const failures: { billNumber: string; roomNumber: string; reason: string }[] = []

    for (let i = 0; i < sendableBills.length; i++) {
      const { bill, idx } = sendableBills[i]
      setSendProgress({ current: i + 1, total: sendableBills.length })

      try {
        const node = pages[idx]
        let imageDataUrl: string | undefined
        let pdfDataUrl: string | undefined
        if (node) {
          const captured = await captureBill(node)
          imageDataUrl = captured.pngDataUrl
          pdfDataUrl = captured.pdfDataUrl
        }
        // Privacy: backend resolves recipient from billId → roomId →
        // linked LINE user. We never name a recipient client-side.
        await lineSendApi.sendMonthlyBill(bill.id!, { imageDataUrl, pdfDataUrl })
        success++
      } catch (err: unknown) {
        const e = err as { code?: string; message?: string }
        failures.push({
          billNumber: bill.billNumber,
          roomNumber: bill.roomNumber,
          reason: e.message ?? 'ไม่ทราบสาเหตุ',
        })
        // No point hammering the rest once credits run out — stop early.
        if (e.code === 'insufficient_credit') {
          outOfCredits = true
          break
        }
      }
    }

    setSendingLine(false)
    // Sends deduct credits — refresh the host's balance regardless of outcome.
    if (success > 0) onCreditsChanged?.()

    if (failures.length === 0) {
      void message.success(`ส่งบิลทั้งหมด ${success} ใบสำเร็จ`)
    } else {
      modal.warning({
        title: `ส่งสำเร็จ ${success}/${sendableBills.length} ใบ`,
        width: 520,
        content: (
          <div>
            {outOfCredits && (
              <div className="mb-2 rounded bg-rose-50 px-3 py-2 text-sm text-rose-700">
                เครดิตไม่พอ — หยุดส่งบิลที่เหลือไว้ก่อน กรุณาเติมเครดิตแล้วส่งใหม่
              </div>
            )}
            <div className="mb-2 text-sm">
              บิลที่ส่งไม่สำเร็จ ({failures.length} ใบ):
            </div>
            <ul className="ml-4 list-disc text-xs">
              {failures.map((f) => (
                <li key={f.billNumber} className="mb-1">
                  <span className="font-mono">{f.billNumber}</span>{' '}
                  <span className="text-slate-500">(ห้อง {f.roomNumber})</span>
                  <div className="ml-2 text-slate-600">{f.reason}</div>
                </li>
              ))}
            </ul>
          </div>
        ),
      })
    }
  }

  // Auto-trigger bulk send when caller passes autoSendAll. useEffect runs
  // after DOM commit so pagesRef is populated by the time we fire. The
  // autoSentRef guard prevents a re-fire if React 18 StrictMode (or any
  // future re-mount) runs the effect twice — without the guard, StrictMode
  // would cancel the in-flight modal.confirm and silently drop the request.
  useEffect(() => {
    if (!autoSendAll || autoSentRef.current) return
    if (sendableBills.length === 0) return
    autoSentRef.current = true
    void handleSendAllToLine()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [autoSendAll, sendableBills.length])

  return (
    <div className="bill-print-container">
      {/* Print controls — hidden when printing */}
      <div className="no-print sticky top-0 z-10 flex items-center justify-between border-b border-slate-200 bg-white px-4 py-3 shadow-sm sm:px-6">
        <div className="text-sm text-slate-600">
          ตัวอย่างใบแจ้งหนี้ — <strong>{bills.length === 1 ? bills[0].billNumber : `จำนวน ${bills.length} ฉบับ`}</strong>
        </div>
        <div className="flex gap-2">
          {onBack && (
            <button
              onClick={onBack}
              className="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm text-slate-700 transition hover:bg-slate-50"
            >
              ← กลับ
            </button>
          )}
          {sendableBills.length > 0 && (
            <button
              onClick={handleSendAllToLine}
              disabled={sendingLine || pdfLoading}
              className="rounded-lg border border-[#06c755] bg-[#06c755] px-5 py-2 text-sm font-medium text-white shadow transition hover:bg-[#05b84d] disabled:opacity-60"
            >
              💬 ส่ง LINE ทั้งหมด ({sendableBills.length})
            </button>
          )}
          <button
            onClick={handleDownloadPdf}
            disabled={pdfLoading || sendingLine}
            className="rounded-lg border border-[#1e5a8a] bg-white px-5 py-2 text-sm font-medium text-[#1e5a8a] shadow transition hover:bg-slate-50 disabled:opacity-60"
          >
            {pdfLoading ? '⏳ กำลังสร้าง...' : '⬇️ ดาวน์โหลด PDF'}
          </button>
        </div>
      </div>

      {/* Send-progress overlay — shown only while batch send is in flight. */}
      <Modal
        open={sendingLine}
        closable={false}
        footer={null}
        maskClosable={false}
        keyboard={false}
        centered
        width={360}
      >
        <div className="text-center">
          <div className="mb-2 text-base font-medium">
            <span className="mr-1 text-[#06c755]">●</span>กำลังส่งบิลทาง LINE
          </div>
          <div className="mb-3 text-sm text-slate-500">
            {sendProgress.current} / {sendProgress.total}
          </div>
          <Progress
            percent={
              sendProgress.total > 0
                ? Math.round((sendProgress.current / sendProgress.total) * 100)
                : 0
            }
            strokeColor="#06c755"
          />
          <div className="mt-2 text-xs text-slate-400">
            กำลังสร้างภาพบิลและส่งให้ผู้เช่าทีละห้อง — กรุณารอสักครู่
          </div>
        </div>
      </Modal>

      {/* Pages */}
      <div ref={pagesRef} className="print-pages">
        {bills.map((bill, index) => (
          <div key={bill.billNumber || index} className="pdf-page print-page mx-auto my-6 w-full max-w-[210mm] bg-white p-6 shadow-lg sm:my-8 sm:rounded-xl sm:p-10" style={{ pageBreakAfter: 'always' }}>
        {/* ─── Header ─────────────────────────────────────── */}
        <div className="mb-4 border-b-2 border-[#1e5a8a] pb-4 text-center">
          {bill.logoDataUrl && (
            <img
              src={bill.logoDataUrl}
              alt="logo"
              style={{ height: bill.logoSize || 64, maxWidth: '60%' }}
              className="mx-auto mb-2 rounded-lg border border-slate-200 object-contain p-1"
            />
          )}
          <h1 className="mb-1 text-xl font-bold text-slate-900 sm:text-2xl">
            {bill.title || 'ใบแจ้งหนี้/ใบเสร็จรับเงิน'}
          </h1>
          {bill.businessName && (
            <div className="text-base font-semibold text-[#1e5a8a] sm:text-lg">
              {bill.businessName}
            </div>
          )}
          {bill.address && (
            <div className="text-xs text-slate-500 sm:text-sm">{bill.address}</div>
          )}
          {bill.contactLine && (
            <div className="text-xs text-slate-500 sm:text-sm">{bill.contactLine}</div>
          )}
        </div>

        {/* ─── Room / Tenant / Period ─────────────────────── */}
        <div className="mb-4 grid grid-cols-2 gap-2 rounded-lg bg-slate-50 p-3 text-xs sm:grid-cols-4 sm:text-sm">
          <div>
            <span className="text-slate-500">เลขที่บิล: </span>
            <strong className="text-[#1e5a8a]">{bill.billNumber}</strong>
          </div>
          <div>
            <span className="text-slate-500">ห้องเลขที่: </span>
            <strong className="text-[#1e5a8a]">{bill.roomNumber}</strong>
          </div>
          <div>
            <span className="text-slate-500">ชื่อผู้เช่า: </span>
            <strong>{bill.tenantName || '—'}</strong>
          </div>
          <div>
            <span className="text-slate-500">ประจำเดือน: </span>
            <strong>
              {THAI_MONTHS[bill.month - 1]} {bill.year + 543}
            </strong>
          </div>
        </div>

        {/* ─── Items Table ────────────────────────────────── */}
        <div className="mb-4 overflow-x-auto">
          <table className="w-full border-collapse text-xs sm:text-sm">
            <thead>
              <tr className="bg-[#1e5a8a] text-white">
                <th className="rounded-tl-lg px-3 py-2 text-left font-medium">
                  รายการ
                </th>
                <th className="px-3 py-2 text-center font-medium">ก่อน</th>
                <th className="px-3 py-2 text-center font-medium">หลัง</th>
                <th className="px-3 py-2 text-center font-medium">หน่วย</th>
                <th className="px-3 py-2 text-center font-medium">ราคา/หน่วย</th>
                <th className="rounded-tr-lg px-3 py-2 text-right font-medium">
                  จำนวนเงิน
                </th>
              </tr>
            </thead>
            <tbody>
              {bill.lines.map((line, idx) => (
                <tr
                  key={line.itemId}
                  className={idx % 2 === 0 ? 'bg-white' : 'bg-slate-50'}
                >
                  <td className="border-b border-slate-100 px-3 py-2">
                    {line.label}
                  </td>
                  <td className="border-b border-slate-100 px-3 py-2 text-center">
                    {line.hasMeter ? thb.format(line.before ?? 0) : '—'}
                  </td>
                  <td className="border-b border-slate-100 px-3 py-2 text-center">
                    {line.hasMeter ? thb.format(line.after ?? 0) : '—'}
                  </td>
                  <td className="border-b border-slate-100 px-3 py-2 text-center">
                    {thb.format(line.qty)}
                  </td>
                  <td className="border-b border-slate-100 px-3 py-2 text-center">
                    {thb.format(line.unitPrice)}
                  </td>
                  <td className="border-b border-slate-100 px-3 py-2 text-right font-semibold">
                    {thb.format(line.amount)}
                  </td>
                </tr>
              ))}
            </tbody>
            <tfoot>
              {(bill.penaltyAmount ?? 0) > 0 ? (
                <>
                  {/* Overdue: break the total into base + late fee so the
                      rendered image / public page matches the LINE flex. */}
                  <tr className="bg-[#1e5a8a]/5">
                    <td colSpan={5} className="px-3 py-2 text-right text-slate-600">
                      รวมค่าบิล
                    </td>
                    <td className="px-3 py-2 text-right font-semibold">
                      {thb.format(bill.grandTotal)}
                    </td>
                  </tr>
                  <tr className="bg-red-50">
                    <td colSpan={5} className="px-3 py-2 text-right text-red-600">
                      ค่าปรับชำระล่าช้า
                      {bill.daysOverdue
                        ? ` (ค้าง ${bill.daysOverdue} วัน${bill.penaltyPerDay ? ` × ${thb.format(bill.penaltyPerDay)} บาท/วัน` : ''})`
                        : ''}
                    </td>
                    <td className="px-3 py-2 text-right font-semibold text-red-600">
                      +{thb.format(bill.penaltyAmount ?? 0)}
                    </td>
                  </tr>
                  <tr className="bg-red-50/60 font-bold">
                    <td colSpan={5} className="px-3 py-3 text-right text-red-700">
                      ยอดชำระทั้งสิ้น
                    </td>
                    <td className="px-3 py-3 text-right text-base text-red-700 sm:text-lg">
                      {thb.format(bill.grandTotal + (bill.penaltyAmount ?? 0))}
                    </td>
                  </tr>
                </>
              ) : (
                <tr className="bg-[#1e5a8a]/5 font-bold">
                  <td
                    colSpan={5}
                    className="px-3 py-3 text-right text-[#1e5a8a]"
                  >
                    รวมทั้งสิ้น
                  </td>
                  <td className="px-3 py-3 text-right text-base text-[#1e5a8a] sm:text-lg">
                    {thb.format(bill.grandTotal)}
                  </td>
                </tr>
              )}
            </tfoot>
          </table>
        </div>

        {/* ─── Payment Info + QR ──────────────────────────── */}
        <div className="mb-4 flex flex-col gap-3 rounded-xl border border-dashed border-slate-300 p-4 sm:flex-row">
          <div className="flex-1 space-y-1 text-xs sm:text-sm">
            <div className="mb-2 font-semibold text-slate-700">
              💳 ข้อมูลการชำระเงิน
            </div>
            {bill.bankName && (
              <div>
                ธนาคาร: <strong>{bill.bankName}</strong>
              </div>
            )}
            {bill.bankAccountName && (
              <div>
                ชื่อบัญชี: <strong>{bill.bankAccountName}</strong>
              </div>
            )}
            {bill.bankAccountNumber && (
              <div>
                เลขบัญชี:{' '}
                <strong className="font-mono tracking-wider">
                  {bill.bankAccountNumber}
                </strong>
              </div>
            )}
            {!bill.bankName && !bill.bankAccountName && !bill.bankAccountNumber && (
              <div className="italic text-slate-400">ยังไม่ได้ตั้งค่า</div>
            )}
          </div>
          {bill.qrDataUrl && (
            <div className="flex flex-col items-center gap-1">
              <img
                src={bill.qrDataUrl}
                alt="QR Code"
                className="h-24 w-24 rounded-lg border border-slate-200 object-contain p-1 sm:h-28 sm:w-28"
              />
              {bill.qrCaption && (
                <div className="text-center text-[10px] text-slate-500 sm:text-xs">
                  {bill.qrCaption}
                </div>
              )}
            </div>
          )}
        </div>

        {/* ─── Notices ────────────────────────────────────── */}
        {(bill.dueDate || bill.dueNotice || bill.lateFeeNotice) && (
          <div className="rounded-lg bg-red-50 px-4 py-3 text-xs text-red-700 sm:text-sm">
            {bill.dueDate && (
              <div className="mb-1 font-semibold">
                📅 ครบกำหนดชำระ: {formatDueDate(bill.dueDate)}
              </div>
            )}
            {bill.dueNotice && (
              <div className="mb-1">
                ⚠️ {bill.dueNotice}
              </div>
            )}
            {bill.lateFeeNotice && <div>⚠️ {bill.lateFeeNotice}</div>}
          </div>
        )}

        {/* ─── Footer ─────────────────────────────────────── */}
        <div className="mt-6 border-t border-slate-200 pt-4 text-center text-[10px] text-slate-400 sm:text-xs">
          วันที่ออกบิล: {bill.billDate} · เลขที่: {bill.billNumber}
        </div>
          </div>
        ))}
      </div>
    </div>
  )
}
