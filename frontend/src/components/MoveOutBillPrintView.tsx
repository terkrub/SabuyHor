import { useRef, useState } from 'react'
import { exportBillsToPdf } from '../lib/pdfExport'
import { type MoveOutBill } from '../lib/moveOutBills'

const thb = new Intl.NumberFormat('th-TH', {
  style: 'decimal',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

function formatThaiDate(yyyymmdd: string): string {
  if (!yyyymmdd) return '—'
  const [y, m, d] = yyyymmdd.split('-')
  if (!y || !m || !d) return yyyymmdd
  return `${d}/${m}/${Number(y) + 543}`
}

type Props = {
  bills: MoveOutBill[]
  onBack?: () => void
  /** Extra header actions (e.g. the ส่ง LINE button right after issuance). */
  headerExtra?: React.ReactNode
}

export function MoveOutBillPrintView({ bills, onBack, headerExtra }: Props) {
  const pagesRef = useRef<HTMLDivElement>(null)
  const [pdfLoading, setPdfLoading] = useState(false)

  async function handleDownloadPdf() {
    if (!pagesRef.current) return
    setPdfLoading(true)
    try {
      const filenames = bills.map(b => `move-out-${b.roomNumber}-${b.billDate}.pdf`)
      const zipFilename = bills.length > 1 ? `move-out-bills-${bills.length}.zip` : undefined
      await exportBillsToPdf(pagesRef.current, filenames, zipFilename)
    } finally {
      setPdfLoading(false)
    }
  }

  return (
    <div className="bill-print-container">
      <div className="no-print sticky top-0 z-10 flex items-center justify-between border-b border-slate-200 bg-white px-4 py-3 shadow-sm sm:px-6">
        <div className="text-sm text-slate-600">
          บิลย้ายออก — <strong>
            {bills.length === 1 ? bills[0].billNumber : `จำนวน ${bills.length} ฉบับ`}
          </strong>
        </div>
        <div className="flex gap-2">
          {headerExtra}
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

      <div ref={pagesRef} className="print-pages">
        {bills.map((bill, idx) => {
          const t = bill.templateSnapshot
          // Older records may lack the utility-lines fields; Go also encodes
          // nil slices as JSON null, so guard all list fields defensively.
          const lines = bill.lines ?? []
          const deductionLines = bill.deductionLines ?? []
          const extraRefunds = bill.extraRefunds ?? []
          const totalCharges = (bill.subtotal ?? 0) + bill.deductionTotal
          return (
            <div
              key={bill.id || idx}
              className="pdf-page print-page mx-auto my-6 w-full max-w-[210mm] bg-white p-6 shadow-lg sm:my-8 sm:rounded-xl sm:p-10"
              style={{ pageBreakAfter: 'always' }}
            >
              <div className="mb-4 border-b-2 border-[#1e5a8a] pb-4 text-center">
                {t.logoDataUrl && (
                  <img
                    src={t.logoDataUrl}
                    alt="logo"
                    style={{ height: t.logoSize || 64, maxWidth: '60%' }}
                    className="mx-auto mb-2 rounded-lg border border-slate-200 object-contain p-1"
                  />
                )}
                <h1 className="mb-1 text-xl font-bold text-slate-900 sm:text-2xl">
                  {t.title || 'บิลย้ายออก / คืนเงินประกัน'}
                </h1>
                {t.businessName && <div className="text-base font-semibold text-[#1e5a8a] sm:text-lg">{t.businessName}</div>}
                {t.address && <div className="text-xs text-slate-500 sm:text-sm">{t.address}</div>}
                {t.contactLine && <div className="text-xs text-slate-500 sm:text-sm">{t.contactLine}</div>}
              </div>

              <div className="mb-4 grid grid-cols-2 gap-2 rounded-lg bg-slate-50 p-3 text-xs sm:grid-cols-4 sm:text-sm">
                <div>
                  <span className="text-slate-500">เลขที่บิล: </span>
                  <strong className="text-[#1e5a8a]">{bill.billNumber}</strong>
                </div>
                <div>
                  <span className="text-slate-500">หมายเลขห้อง: </span>
                  <strong className="text-[#1e5a8a]">{bill.roomNumber}</strong>
                </div>
                <div>
                  <span className="text-slate-500">ผู้เช่า: </span>
                  <strong>{bill.tenantName || '—'}</strong>
                </div>
                <div>
                  <span className="text-slate-500">วันที่ย้ายออก: </span>
                  <strong>{formatThaiDate(bill.moveOutDate)}</strong>
                </div>
              </div>

              <div className="mb-4 overflow-x-auto">
                <table className="w-full border-collapse text-xs sm:text-sm">
                  <thead>
                    <tr className="bg-[#1e5a8a] text-white">
                      <th className="rounded-tl-lg px-3 py-2 text-left font-medium">รายการ</th>
                      <th className="px-3 py-2 text-center font-medium">มิเตอร์ก่อนหน้า</th>
                      <th className="px-3 py-2 text-center font-medium">มิเตอร์วันย้ายออก</th>
                      <th className="px-3 py-2 text-center font-medium">จำนวนหน่วย</th>
                      <th className="px-3 py-2 text-center font-medium">ราคาต่อหน่วย</th>
                      <th className="rounded-tr-lg px-3 py-2 text-right font-medium">จำนวนเงิน (บาท)</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr className="bg-white">
                      <td className="border-b border-slate-100 px-3 py-2">เงินประกันที่รับไว้</td>
                      <td colSpan={4} className="border-b border-slate-100 px-3 py-2 text-center text-slate-300">—</td>
                      <td className="border-b border-slate-100 px-3 py-2 text-right font-semibold">
                        {thb.format(bill.deposit)}
                      </td>
                    </tr>
                    {(bill.keyDeposit ?? 0) > 0 && (
                      <tr className="bg-white">
                        <td className="border-b border-slate-100 px-3 py-2">
                          เงินมัดจำกุญแจ/คีย์การ์ด ({bill.keyCount} × {thb.format(bill.keyFee)})
                        </td>
                        <td colSpan={4} className="border-b border-slate-100 px-3 py-2 text-center text-slate-300">—</td>
                        <td className="border-b border-slate-100 px-3 py-2 text-right font-semibold">
                          {thb.format(bill.keyDeposit)}
                        </td>
                      </tr>
                    )}
                    {extraRefunds.map((d, i) => (
                      <tr key={d.itemId || `r${i}`} className="bg-emerald-50/40">
                        <td className="border-b border-emerald-100 px-3 py-2">{d.label}</td>
                        <td colSpan={4} className="border-b border-emerald-100 px-3 py-2 text-center text-slate-300">—</td>
                        <td className="border-b border-emerald-100 px-3 py-2 text-right font-semibold text-emerald-700">
                          {thb.format(d.amount)}
                        </td>
                      </tr>
                    ))}
                    {(lines.length > 0 || deductionLines.length > 0) && (
                      <tr className="bg-amber-50">
                        <td colSpan={6} className="px-3 py-1.5 text-center text-xs font-semibold text-amber-700">
                          หัก — ค่าใช้จ่ายงวดสุดท้ายและรายการหักอื่น ๆ
                        </td>
                      </tr>
                    )}
                    {lines.map((line, i) => (
                      <tr key={line.itemId || `l${i}`} className="bg-amber-50/50">
                        <td className="border-b border-amber-100 px-3 py-2">{line.label}</td>
                        <td className="border-b border-amber-100 px-3 py-2 text-center">
                          {line.hasMeter ? thb.format(line.before ?? 0) : '—'}
                        </td>
                        <td className="border-b border-amber-100 px-3 py-2 text-center">
                          {line.hasMeter ? thb.format(line.after ?? 0) : '—'}
                        </td>
                        <td className="border-b border-amber-100 px-3 py-2 text-center">{thb.format(line.qty)}</td>
                        <td className="border-b border-amber-100 px-3 py-2 text-center">{thb.format(line.unitPrice)}</td>
                        <td className="border-b border-amber-100 px-3 py-2 text-right font-semibold text-amber-700">
                          −{thb.format(line.amount)}
                        </td>
                      </tr>
                    ))}
                    {deductionLines.map((d, i) => (
                      <tr key={d.itemId || `d${i}`} className="bg-amber-50/50">
                        <td className="border-b border-amber-100 px-3 py-2">{d.label}</td>
                        <td colSpan={4} className="border-b border-amber-100 px-3 py-2 text-center text-slate-300">—</td>
                        <td className="border-b border-amber-100 px-3 py-2 text-right font-semibold text-amber-700">
                          −{thb.format(d.amount)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                  <tfoot>
                    {totalCharges > 0 && (
                      <tr>
                        <td colSpan={5} className="px-3 py-1 text-right text-xs text-amber-700">รวมหักทั้งสิ้น</td>
                        <td className="px-3 py-1 text-right text-xs text-amber-700">−{thb.format(totalCharges)}</td>
                      </tr>
                    )}
                    {bill.dueAmount > 0 ? (
                      <tr className="bg-red-50 font-bold">
                        <td colSpan={5} className="px-3 py-3 text-right text-red-700">เรียกเก็บเพิ่มจากผู้เช่า</td>
                        <td className="px-3 py-3 text-right text-base text-red-700 sm:text-lg">
                          {thb.format(bill.dueAmount)}
                        </td>
                      </tr>
                    ) : (
                      <tr className="bg-emerald-50 font-bold">
                        <td colSpan={5} className="px-3 py-3 text-right text-emerald-700">คืนเงินให้ผู้เช่า</td>
                        <td className="px-3 py-3 text-right text-base text-emerald-700 sm:text-lg">
                          {thb.format(bill.refundAmount)}
                        </td>
                      </tr>
                    )}
                  </tfoot>
                </table>
              </div>

              <div className="mb-4 grid grid-cols-2 gap-2 rounded-lg bg-slate-50 p-3 text-xs sm:text-sm">
                <div>
                  <span className="text-slate-500">วันที่ย้ายเข้า: </span>
                  <strong>{formatThaiDate(bill.moveInDate)}</strong>
                </div>
                <div>
                  <span className="text-slate-500">เบอร์ติดต่อผู้เช่า: </span>
                  <strong>{bill.tenantPhone || '—'}</strong>
                </div>
              </div>

              {bill.dueAmount > 0 && (
                <div className="mb-4 flex flex-col gap-3 rounded-xl border border-dashed border-slate-300 p-4 sm:flex-row">
                  <div className="flex-1 space-y-1 text-xs sm:text-sm">
                    <div className="mb-2 font-semibold text-slate-700">💳 ช่องทางชำระยอดคงค้าง</div>
                    {t.bankName && <div>ธนาคาร: <strong>{t.bankName}</strong></div>}
                    {t.bankAccountName && <div>ชื่อบัญชี: <strong>{t.bankAccountName}</strong></div>}
                    {t.bankAccountNumber && (
                      <div>เลขบัญชี: <strong className="font-mono tracking-wider">{t.bankAccountNumber}</strong></div>
                    )}
                    {!t.bankName && !t.bankAccountName && !t.bankAccountNumber && (
                      <div className="italic text-slate-400">ยังไม่ได้ตั้งค่า</div>
                    )}
                  </div>
                  {t.qrDataUrl && (
                    <div className="flex flex-col items-center gap-1">
                      <img src={t.qrDataUrl} alt="QR" className="h-24 w-24 rounded-lg border border-slate-200 object-contain p-1 sm:h-28 sm:w-28" />
                      {t.qrCaption && (
                        <div className="text-center text-[10px] text-slate-500 sm:text-xs">{t.qrCaption}</div>
                      )}
                    </div>
                  )}
                </div>
              )}

              {bill.note && (
                <div className="mb-4 rounded-lg bg-slate-50 px-4 py-3 text-xs text-slate-600 sm:text-sm">
                  หมายเหตุ: {bill.note}
                </div>
              )}

              <div className="mt-8 grid grid-cols-2 gap-8 text-center text-xs sm:text-sm">
                <div>
                  <div className="mx-auto mb-1 h-10 w-40 border-b border-slate-400" />
                  <div className="text-slate-600">ผู้คืนเงิน / เจ้าของหอพัก</div>
                </div>
                <div>
                  <div className="mx-auto mb-1 h-10 w-40 border-b border-slate-400" />
                  <div className="text-slate-600">ผู้รับเงิน / ผู้เช่า</div>
                </div>
              </div>

              <div className="mt-6 border-t border-slate-200 pt-4 text-center text-[10px] text-slate-400 sm:text-xs">
                วันที่ออกบิล: {formatThaiDate(bill.billDate)} · เลขที่: {bill.billNumber}
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}
