import { useRef, useState } from 'react'
import { exportBillsToPdf } from '../lib/pdfExport'
import { type GeneratedBill } from '../lib/billTemplate'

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

type Props = {
  bills: GeneratedBill[]
  onBack?: () => void
}

export function BillPrintView({ bills, onBack }: Props) {
  const pagesRef = useRef<HTMLDivElement>(null)
  const [pdfLoading, setPdfLoading] = useState(false)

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
          <button
            onClick={handleDownloadPdf}
            disabled={pdfLoading}
            className="rounded-lg border border-[#1e5a8a] bg-white px-5 py-2 text-sm font-medium text-[#1e5a8a] shadow transition hover:bg-slate-50 disabled:opacity-60"
          >
            {pdfLoading ? '⏳ กำลังสร้าง...' : '⬇️ ดาวน์โหลด PDF'}
          </button>
        </div>
      </div>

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
              className="mx-auto mb-2 h-16 w-16 rounded-lg border border-slate-200 object-contain p-1"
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
        {(bill.dueNotice || bill.lateFeeNotice) && (
          <div className="rounded-lg bg-red-50 px-4 py-3 text-xs text-red-700 sm:text-sm">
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
