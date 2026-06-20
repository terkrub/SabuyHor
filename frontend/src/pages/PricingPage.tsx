import { ContentPageView } from '../components/marketing/ContentPageView'
import { PRICING_PAGE } from '../content/seo'

const PACKAGES: [string, string, string][] = [
  ['฿100', '100 เครดิต', ''],
  ['฿300', '309 เครดิต', '+3%'],
  ['฿500', '525 เครดิต', '+5%'],
  ['฿1,000', '1,100 เครดิต', '+10%'],
]

function CreditLadder() {
  return (
    <div className="lp-reveal mt-12 grid items-stretch gap-6 lg:grid-cols-2">
      <div className="lp-perf relative overflow-hidden rounded-3xl bg-gradient-to-br from-[#0a2540] to-[#1e5a8a] p-8 text-white shadow-xl ring-1 ring-white/10">
        <div className="absolute right-5 top-5 rounded-full bg-[#e9b949] px-2.5 py-1 text-[11px] font-bold text-[#0a2540]">
          เริ่มที่นี่
        </div>
        <div className="mt-2 text-sm font-medium text-[#aebfd2]">เริ่มต้นใช้งาน</div>
        <div className="font-display mt-1 flex items-baseline gap-2">
          <span className="text-5xl font-bold">ฟรี</span>
          <span className="text-[#e9b949]">+ 500 เครดิต</span>
        </div>
        <p className="mt-3 text-sm text-[#cdd9e6]">
          สมัครแล้วได้ 500 เครดิตทันที พอออกบิลได้ถึง 500 ห้อง ไม่ต้องใช้บัตรเครดิต
        </p>
      </div>
      <div className="rounded-3xl border border-[#e7ddc9] bg-white p-8 shadow-sm">
        <div className="text-sm font-medium text-[#0f172a]/60">เติมเมื่อใช้หมด</div>
        <div className="font-display mt-1 text-2xl font-bold text-[#0f172a]">
          1 เครดิต = ออกบิล 1 ห้อง
        </div>
        <ul className="font-display mt-5 space-y-3 text-sm">
          {PACKAGES.map(([price, credits, bonus]) => (
            <li key={price} className="flex items-center gap-3">
              <span className="tnum font-semibold text-[#0f172a]">{price}</span>
              <span
                className="flex-1 border-b border-dotted border-[#d8cdb5]"
                aria-hidden
              />
              <span className="tnum text-[#0f172a]/70">{credits}</span>
              {bonus && (
                <span className="tnum rounded bg-[#0f766e]/10 px-1.5 py-0.5 text-xs font-medium text-[#0f766e]">
                  {bonus}
                </span>
              )}
            </li>
          ))}
        </ul>
        <p className="mt-5 text-xs text-[#0f172a]/45">
          เติมผ่านพร้อมเพย์ แนบสลิป ระบบเติมเครดิตให้อัตโนมัติ
        </p>
      </div>
    </div>
  )
}

export function PricingPage() {
  return (
    <ContentPageView
      content={PRICING_PAGE}
      path="/pricing"
      crumbLabel="ราคา"
      eyebrow="จ่ายเท่าที่ใช้ · ไม่มีรายเดือน"
      afterSections={<CreditLadder />}
      cta={{
        heading: 'เริ่มฟรี ไม่มีค่ารายเดือน',
        sub: 'รับ 500 เครดิตทันทีที่สมัคร จ่ายเฉพาะตอนออกบิลเท่านั้น',
      }}
    />
  )
}
