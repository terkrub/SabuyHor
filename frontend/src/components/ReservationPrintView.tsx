import { useRef, useState } from 'react'
import { exportBillsToPdf } from '../lib/pdfExport'
import { type Reservation } from '../lib/reservationTemplate'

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
  reservations: Reservation[]
  onBack?: () => void
}

export function ReservationPrintView({ reservations, onBack }: Props) {
  const pagesRef = useRef<HTMLDivElement>(null)
  const [pdfLoading, setPdfLoading] = useState(false)

  async function handleDownloadPdf() {
    if (!pagesRef.current) return
    setPdfLoading(true)
    try {
      const filenames = reservations.map(r => `reservation-${r.roomNumber}-${r.reservationDate}.pdf`)
      const zipFilename = reservations.length > 1
        ? `reservations-${reservations.length}.zip`
        : undefined
      await exportBillsToPdf(pagesRef.current, filenames, zipFilename)
    } finally {
      setPdfLoading(false)
    }
  }

  return (
    <div className="bill-print-container">
      <div className="no-print sticky top-0 z-10 flex items-center justify-between border-b border-slate-200 bg-white px-4 py-3 shadow-sm sm:px-6">
        <div className="text-sm text-slate-600">
          ใบจองห้อง — <strong>
            {reservations.length === 1 ? reservations[0].reservationNumber : `จำนวน ${reservations.length} ฉบับ`}
          </strong>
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

      <div ref={pagesRef} className="print-pages">
        {reservations.map((res, idx) => {
          const t = res.templateSnapshot
          return (
            <div
              key={res.id || idx}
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
                  {t.title || 'สัญญาจองห้อง / ใบเสร็จมัดจำ'}
                </h1>
                {t.businessName && <div className="text-base font-semibold text-[#1e5a8a] sm:text-lg">{t.businessName}</div>}
                {t.address && <div className="text-xs text-slate-500 sm:text-sm">{t.address}</div>}
                {t.contactLine && <div className="text-xs text-slate-500 sm:text-sm">{t.contactLine}</div>}
              </div>

              <div className="mb-4 grid grid-cols-2 gap-2 rounded-lg bg-slate-50 p-3 text-xs sm:text-sm">
                <div>
                  <span className="text-slate-500">หมายเลขห้อง: </span>
                  <strong className="text-[#1e5a8a]">{res.roomNumber}</strong>
                </div>
                <div className="text-right">
                  <span className="text-slate-500">วันที่ออกใบจอง: </span>
                  <strong>{formatThaiDate(res.reservationDate)}</strong>
                </div>
                <div className="col-span-2">
                  <span className="text-slate-500">ชื่อผู้จอง: </span>
                  <strong>{res.prospectName}</strong>
                  {res.prospectPhone && (
                    <span className="ml-3 text-slate-500">โทร {res.prospectPhone}</span>
                  )}
                </div>
              </div>

              <div className="mb-4 overflow-x-auto">
                <table className="w-full border-collapse text-xs sm:text-sm">
                  <thead>
                    <tr className="bg-[#1e5a8a] text-white">
                      <th className="rounded-tl-lg px-3 py-2 text-left font-medium">รายการ</th>
                      <th className="px-3 py-2 text-center font-medium">หมายเลขห้อง</th>
                      <th className="px-3 py-2 text-center font-medium">วันที่ย้ายเข้า</th>
                      <th className="rounded-tr-lg px-3 py-2 text-right font-medium">จำนวนเงิน (บาท)</th>
                    </tr>
                  </thead>
                  <tbody>
                    {res.lines.map((line, i) => (
                      <tr key={line.itemId || i} className={i % 2 === 0 ? 'bg-white' : 'bg-slate-50'}>
                        <td className="border-b border-slate-100 px-3 py-2">{i + 1}. {line.label}</td>
                        <td className="border-b border-slate-100 px-3 py-2 text-center">{res.roomNumber}</td>
                        <td className="border-b border-slate-100 px-3 py-2 text-center">{formatThaiDate(res.moveInTargetDate)}</td>
                        <td className="border-b border-slate-100 px-3 py-2 text-right font-semibold">{thb.format(line.amount)}</td>
                      </tr>
                    ))}
                  </tbody>
                  <tfoot>
                    <tr className="bg-[#1e5a8a]/5 font-bold">
                      <td colSpan={3} className="px-3 py-3 text-left text-[#1e5a8a]">รวมเป็นเงินทั้งสิ้น</td>
                      <td className="px-3 py-3 text-right text-base text-[#1e5a8a] sm:text-lg">{thb.format(res.total)}</td>
                    </tr>
                  </tfoot>
                </table>
              </div>

              {t.notice && (
                <div className="mb-4 rounded-lg bg-red-50 px-4 py-3 text-center text-xs text-red-700 sm:text-sm">
                  <div className="mb-1 font-semibold">หมายเหตุสำคัญ</div>
                  <div>⚠️ {t.notice}</div>
                </div>
              )}

              <div className="flex flex-col gap-3 rounded-xl border border-dashed border-slate-300 p-4 sm:flex-row">
                <div className="flex-1 space-y-1 text-xs sm:text-sm">
                  <div className="mb-2 font-semibold text-slate-700">💳 ข้อมูลการชำระเงิน</div>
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

              <div className="mt-6 border-t border-slate-200 pt-4 text-center text-[10px] text-slate-400 sm:text-xs">
                เลขใบจอง: {res.reservationNumber}
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}
