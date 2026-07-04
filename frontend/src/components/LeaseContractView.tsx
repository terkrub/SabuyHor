import { type LeaseClause, type LeaseHeaderSnapshot } from '../lib/leaseContract'

const thb = new Intl.NumberFormat('th-TH')

const THAI_MONTHS = [
  'มกราคม', 'กุมภาพันธ์', 'มีนาคม', 'เมษายน', 'พฤษภาคม', 'มิถุนายน',
  'กรกฎาคม', 'สิงหาคม', 'กันยายน', 'ตุลาคม', 'พฤศจิกายน', 'ธันวาคม',
]

function thaiDate(yyyymmdd?: string): string {
  if (!yyyymmdd) return '—'
  const [y, m, d] = yyyymmdd.split('-').map(Number)
  if (!y || !m || !d) return yyyymmdd
  return `${d} ${THAI_MONTHS[m - 1]} ${y + 543}`
}

function thaiDateTime(iso?: string): string {
  if (!iso) return '—'
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return iso
  const hh = String(t.getHours()).padStart(2, '0')
  const mm = String(t.getMinutes()).padStart(2, '0')
  return `${t.getDate()} ${THAI_MONTHS[t.getMonth()]} ${t.getFullYear() + 543} เวลา ${hh}:${mm} น.`
}

/** The minimal shape the view needs — a full LeaseContract satisfies it, and
 *  the template page can feed a preview object built from sample vars. */
export type LeaseViewData = {
  contractNumber?: string
  roomNumber: string
  tenantName: string
  tenantPhone?: string
  tenantIdCard?: string
  tenantAddress?: string
  rentAmount: number
  depositAmount: number
  contractMonths: number
  startDate?: string
  endDate?: string
  /** Optional because list-projection rows omit clauses — the full document
   *  (GetByID / public fetch) always carries them. */
  clauses?: LeaseClause[]
  headerSnapshot: LeaseHeaderSnapshot
  status?: string
  signedAt?: string
  signedIp?: string
  tenantSignatureDataUrl?: string
  contentHash?: string
  createdAt?: string
}

type Props = {
  contract: LeaseViewData
  /** Extra classes on the page container (e.g. drop shadow off in drawers). */
  className?: string
}

/**
 * A4 lease document — used by the owner's contracts page (drawer + PDF
 * capture), the template live preview, and the tenant's public signing page.
 * Layout follows the bill print views (.pdf-page, 210mm) with the lease's
 * teal accent.
 */
export function LeaseContractView({ contract: c, className }: Props) {
  const h = c.headerSnapshot
  const signed = c.status === 'signed'

  return (
    <div
      className={`pdf-page print-page mx-auto w-full max-w-[210mm] bg-white p-6 sm:rounded-xl sm:p-10 ${className ?? 'my-6 shadow-lg sm:my-8'}`}
      style={{ pageBreakAfter: 'always' }}
    >
      {/* Header */}
      <div className="mb-4 border-b-2 border-[#0f766e] pb-4 text-center">
        {h.logoDataUrl && (
          <img
            src={h.logoDataUrl}
            alt="logo"
            style={{ height: h.logoSize || 64, maxWidth: '60%' }}
            className="mx-auto mb-2 rounded-lg object-contain"
          />
        )}
        <h1 className="mb-1 text-xl font-bold text-slate-900 sm:text-2xl">
          {h.title || 'สัญญาเช่าห้องพัก'}
        </h1>
        {h.businessName && (
          <div className="text-base font-semibold text-[#0f766e] sm:text-lg">{h.businessName}</div>
        )}
        {h.address && <div className="text-xs text-slate-500 sm:text-sm">{h.address}</div>}
      </div>

      {/* Contract meta */}
      <div className="mb-4 grid grid-cols-2 gap-2 rounded-lg bg-slate-50 p-3 text-xs sm:text-sm">
        <div>
          <span className="text-slate-500">เลขที่สัญญา: </span>
          <strong className="text-[#0f766e]">{c.contractNumber || '—'}</strong>
        </div>
        <div className="text-right">
          <span className="text-slate-500">ห้อง: </span>
          <strong>{c.roomNumber}</strong>
        </div>
        <div>
          <span className="text-slate-500">เริ่มสัญญา: </span>
          <strong>{thaiDate(c.startDate)}</strong>
        </div>
        <div className="text-right">
          <span className="text-slate-500">สิ้นสุดสัญญา: </span>
          <strong>{thaiDate(c.endDate)}</strong>
        </div>
        <div>
          <span className="text-slate-500">ค่าเช่า: </span>
          <strong>{thb.format(c.rentAmount)} บาท/เดือน</strong>
        </div>
        <div className="text-right">
          <span className="text-slate-500">เงินประกัน: </span>
          <strong>{thb.format(c.depositAmount)} บาท</strong>
        </div>
      </div>

      {/* Parties */}
      <div className="mb-5 text-sm leading-relaxed text-slate-800">
        สัญญาฉบับนี้ทำขึ้นระหว่าง{' '}
        <strong>{h.lessorName || h.businessName || '(ผู้ให้เช่า)'}</strong>{' '}
        ซึ่งต่อไปในสัญญานี้เรียกว่า “ผู้ให้เช่า” ฝ่ายหนึ่ง กับ{' '}
        <strong>{c.tenantName}</strong>
        {c.tenantPhone ? ` (โทร ${c.tenantPhone})` : ''}
        {c.tenantIdCard ? ` เลขบัตรประชาชน ${c.tenantIdCard}` : ''}
        {c.tenantAddress ? ` ที่อยู่ ${c.tenantAddress}` : ''}{' '}
        ซึ่งต่อไปในสัญญานี้เรียกว่า “ผู้เช่า” อีกฝ่ายหนึ่ง
        โดยทั้งสองฝ่ายตกลงทำสัญญากันดังต่อไปนี้
      </div>

      {/* Clauses */}
      <div className="mb-8 space-y-3">
        {(c.clauses ?? []).map((cl) => (
          <div key={cl.id} className="text-sm leading-relaxed">
            {cl.title && <div className="font-semibold text-slate-900">{cl.title}</div>}
            {cl.body && (
              <div className="whitespace-pre-wrap pl-4 text-slate-700">{cl.body}</div>
            )}
          </div>
        ))}
      </div>

      {/* Signature block */}
      <div className="lease-signatures grid grid-cols-2 gap-6">
        <div className="text-center">
          <div className="flex h-20 items-end justify-center">
            {h.ownerSignatureDataUrl ? (
              <img
                src={h.ownerSignatureDataUrl}
                alt="ลายเซ็นผู้ให้เช่า"
                className="max-h-20 object-contain"
              />
            ) : (
              <div className="mb-1 w-40 border-b border-slate-400" />
            )}
          </div>
          <div className="mt-1 text-sm text-slate-800">
            ( {h.lessorName || h.businessName || ' '.repeat(20)} )
          </div>
          <div className="text-xs text-slate-500">ผู้ให้เช่า</div>
          {c.createdAt && (
            <div className="mt-0.5 text-[11px] text-slate-400">
              วันที่ {thaiDate(c.createdAt.slice(0, 10))}
            </div>
          )}
        </div>
        <div className="text-center">
          <div className="flex h-20 items-end justify-center">
            {c.tenantSignatureDataUrl ? (
              <img
                src={c.tenantSignatureDataUrl}
                alt="ลายเซ็นผู้เช่า"
                className="max-h-20 object-contain"
              />
            ) : (
              <div className="mb-1 w-40 border-b border-slate-400" />
            )}
          </div>
          <div className="mt-1 text-sm text-slate-800">( {c.tenantName} )</div>
          <div className="text-xs text-slate-500">ผู้เช่า</div>
          {signed && c.signedAt && (
            <div className="mt-0.5 text-[11px] text-slate-400">
              เซ็นเมื่อ {thaiDateTime(c.signedAt)}
            </div>
          )}
        </div>
      </div>

      {/* Evidence footer */}
      {signed && (
        <div className="mt-6 rounded-lg bg-slate-50 px-3 py-2 text-center text-[11px] leading-relaxed text-slate-500">
          ลงลายมือชื่ออิเล็กทรอนิกส์เมื่อ {thaiDateTime(c.signedAt)}
          {c.signedIp ? ` · IP ${c.signedIp}` : ''}
          {c.contentHash ? ` · รหัสเอกสาร ${c.contentHash.slice(0, 16)}` : ''}
        </div>
      )}
      <div className="mt-2 text-center text-[10px] text-slate-400">
        เอกสารฉบับนี้ลงลายมือชื่อด้วยวิธีการทางอิเล็กทรอนิกส์ตาม พ.ร.บ.ว่าด้วยธุรกรรมทางอิเล็กทรอนิกส์ พ.ศ. 2544
      </div>
    </div>
  )
}
