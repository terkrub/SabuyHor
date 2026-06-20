import { Navigate } from 'react-router-dom'
import { GoldButton } from '../components/marketing/GoldButton'
import { JsonLd } from '../components/marketing/JsonLd'
import { MarketingShell } from '../components/marketing/MarketingShell'
import { HOME_ENRICH } from '../content/seo'
import { authStorage } from '../lib/authStorage'
import { useSeo } from '../lib/useSeo'

/**
 * Public marketing landing page (route "/") — "Daybreak Ledger" design.
 * A deep navy blueprint ground where the product floats as gold-lit glass,
 * threaded by a single gold ledger-line spine. Logged-in visitors are bounced
 * to the app. Copy is Thai-first and keyword-rich for SEO; the FAQ structured
 * data is rendered here (matching the visible FAQ) and the page is prerendered.
 */

const FEATURES = [
  {
    icon: '🧾',
    title: 'ออกบิล + จดมิเตอร์',
    desc: 'สร้างบิลค่าเช่า ค่าน้ำ ค่าไฟ จดมิเตอร์อัตโนมัติจากเดือนก่อน คิดค่าปรับล่าช้าให้เอง',
  },
  {
    icon: '💬',
    title: 'ส่งบิลผ่าน LINE',
    desc: 'ส่งบิลถึงผู้เช่าทุกห้องในคลิกเดียว และเตือนบิลค้างชำระซ้ำให้อัตโนมัติ ผ่าน LINE ที่ผู้เช่าใช้อยู่แล้ว',
    line: true,
  },
  {
    icon: '🤖',
    title: 'ผู้ช่วย AI บน LINE',
    desc: 'ผู้เช่าถามยอด ขอเลื่อนวันชำระ หรือแจ้งย้ายออกได้เอง ผ่าน AI ตลอด 24 ชม.',
  },
  {
    icon: '✅',
    title: 'ตรวจสลิปอัตโนมัติ',
    desc: 'ผู้เช่าส่งสลิป ระบบตรวจยอดและบัญชีปลายทางให้ ตัดยอดค้างชำระทันที',
  },
  {
    icon: '📊',
    title: 'การเงินครบจบ',
    desc: 'สรุปรายรับ–รายจ่าย ยอดค้างชำระ รายเดือน/รายปี เห็นภาพรวมทั้งหอ',
  },
  {
    icon: '⚙️',
    title: 'ปรับแต่งได้ทุกอย่าง',
    desc: 'หัวบิล โลโก้ บัญชีรับเงิน ค่าปรับ ใบจอง บิลแรกเข้า ตั้งได้ดั่งใจ',
  },
]

const STEPS = [
  { n: '01', title: 'สร้างหอพักและห้อง', desc: 'เพิ่มหอ ห้องพัก และผู้เช่า ตั้งค่าบิลครั้งเดียวจบ' },
  { n: '02', title: 'ออกบิลรายเดือน', desc: 'ระบบจดมิเตอร์ คิดค่าน้ำ-ไฟ-ค่าเช่า และค่าปรับให้อัตโนมัติ' },
  { n: '03', title: 'ส่ง LINE & รับเงิน', desc: 'ส่งบิลผ่าน LINE ผู้เช่าโอนแล้วส่งสลิป ระบบตัดยอดให้เอง' },
]

const FAQS = [
  {
    q: 'สบายหอ ใช้ฟรีไหม?',
    a: 'เริ่มใช้ฟรี รับ 500 เครดิตทันทีที่สมัคร ไม่ต้องใช้บัตรเครดิต ไม่มีค่ารายเดือน — จ่ายเฉพาะเมื่อออกบิลเท่านั้น (1 เครดิต = ออกบิล 1 ห้อง) เดือนไหนไม่ออกบิล ก็ไม่เสียเงิน',
  },
  {
    q: 'ระบบช่วยทวงค่าเช่าที่ค้างชำระยังไง?',
    a: 'ตั้งค่าปรับล่าช้าครั้งเดียว เมื่อบิลเกินกำหนดชำระ ระบบจะส่งข้อความเตือนผ่าน LINE ให้ผู้เช่าอัตโนมัติทุก 5 วัน พร้อมคำนวณค่าปรับสะสมรวมในยอดที่ต้องชำระให้เอง คุณไม่ต้องไล่ทวงทีละห้อง และยกเว้นค่าปรับให้รายห้องได้เมื่อต้องการ',
  },
  {
    q: 'ส่งบิลค่าเช่าผ่าน LINE ได้อย่างไร?',
    a: 'เชื่อม LINE Official Account ของหอพักกับสบายหอ แล้วกดส่งบิลให้ผู้เช่าทุกห้องได้ในคลิกเดียว ผู้เช่าได้รับบิลพร้อม QR จ่ายเงินใน LINE ทันที',
  },
  {
    q: 'ตรวจสลิปอัตโนมัติทำงานยังไง?',
    a: 'เมื่อผู้เช่าส่งสลิปการโอนกลับมาทาง LINE ระบบจะอ่าน QR บนสลิป ตรวจสอบยอดเงินและบัญชีปลายทางให้อัตโนมัติ แล้วตัดยอดค้างชำระของห้องนั้นทันที',
  },
  {
    q: 'เหมาะกับหอพักหรืออพาร์ทเม้นท์ขนาดไหน?',
    a: 'เหมาะกับหอพัก อพาร์ทเม้นท์ ห้องเช่า และบ้านเช่า ตั้งแต่ไม่กี่ห้องจนถึงหลายร้อยห้อง เพราะจ่ายตามจำนวนบิลที่ออกจริง จึงคุ้มทั้งหอเล็กและหอใหญ่',
  },
  {
    q: 'ต้องติดตั้งโปรแกรมไหม?',
    a: 'ไม่ต้องติดตั้ง ใช้งานผ่านเว็บได้เลยทั้งบนคอมพิวเตอร์ มือถือ และแท็บเล็ต ข้อมูลซิงก์อัตโนมัติทุกเครื่อง',
  },
]

const SHOTS = [
  {
    src: '/screenshots/overview.jpg',
    n: '01',
    title: 'เห็นภาพรวมหอพักในหน้าเดียว',
    desc: 'อัตราการเข้าพัก รายรับ–รายจ่าย และยอดค้างชำระ อัปเดตให้แบบเรียลไทม์',
    chip: 'อัปเดตเรียลไทม์',
    alt: 'หน้าภาพรวมหอพักของสบายหอ แสดงอัตราการเข้าพักและสรุปการเงิน',
  },
  {
    src: '/screenshots/bill-template.jpg',
    n: '02',
    title: 'ออกบิลสวย ปรับแต่งได้ทุกอย่าง',
    desc: 'ตั้งค่าหัวบิล โลโก้ ค่าน้ำ-ไฟ และค่าปรับ พร้อมดูตัวอย่างใบแจ้งหนี้ทันที',
    chip: 'ตั้งค่าครั้งเดียว',
    alt: 'หน้าออกแบบบิลค่าเช่าและตัวอย่างใบแจ้งหนี้ในสบายหอ',
  },
  {
    src: '/screenshots/topup.jpg',
    n: '03',
    title: 'เติมเครดิตเท่าที่ใช้',
    desc: 'เลือกแพ็กเกจ จ่ายผ่านพร้อมเพย์ แนบสลิป ระบบเติมเครดิตให้อัตโนมัติ',
    chip: 'จ่ายเท่าที่ใช้',
    alt: 'หน้าเติมเครดิตของสบายหอ แสดงแพ็กเกจและโบนัส',
  },
]

function BrowserFrame({ src, alt }: { src: string; alt: string }) {
  return (
    <div className="overflow-hidden rounded-2xl border border-white/10 bg-[#0a2540] shadow-2xl ring-1 ring-black/5">
      <div className="flex items-center gap-2 bg-[#0a2540] px-3.5 py-2.5">
        <span className="h-2.5 w-2.5 rounded-full bg-[#e9b949]" />
        <span className="ml-1 rounded-md bg-white/10 px-2 py-0.5 text-[11px] text-white/55">
          sabaihor.com
        </span>
      </div>
      <img
        src={src}
        alt={alt}
        width={1280}
        height={820}
        loading="lazy"
        decoding="async"
        className="block w-full"
      />
    </div>
  )
}

/** Overdue-reminder mockup: the auto late-fee chase the worker sends on LINE. */
function ReminderMock() {
  return (
    <div
      className="w-full max-w-[330px] overflow-hidden rounded-2xl bg-white shadow-[0_40px_80px_-20px_rgba(0,0,0,0.5)] ring-1 ring-white/10"
      role="img"
      aria-label="ตัวอย่างข้อความเตือนค่าเช่าค้างชำระพร้อมค่าปรับล่าช้า ที่ส่งอัตโนมัติทาง LINE"
    >
      <div className="flex items-center gap-2 bg-[#06c755] px-4 py-2.5 text-sm font-semibold text-white">
        <span className="text-base">🔔</span> แจ้งเตือนอัตโนมัติ
      </div>
      <div className="space-y-2.5 p-4 text-sm">
        <div className="font-display font-semibold text-rose-600">บิลค้างชำระ 5 วัน</div>
        <div className="text-slate-700">ห้อง 101 · คุณนภา · บิลเดือนมิถุนายน</div>
        <div className="space-y-1 rounded-xl bg-slate-50 p-3 text-slate-600">
          <div className="flex justify-between"><span>ยอดบิลเดิม</span><span className="tnum">4,320</span></div>
          <div className="flex justify-between text-rose-600">
            <span>ค่าปรับล่าช้า (5 วัน)</span><span className="tnum">+250</span>
          </div>
          <div className="flex justify-between border-t border-slate-200 pt-1.5 font-semibold text-slate-800">
            <span>รวมที่ต้องชำระ</span>
            <span className="font-display tnum text-[#1e5a8a]">฿4,570</span>
          </div>
        </div>
        <div className="rounded-lg bg-[#1e5a8a] py-1.5 text-center text-xs font-medium text-white">
          จ่ายด้วย QR
        </div>
      </div>
    </div>
  )
}

/** The hero signature: a tenant bill on LINE getting auto-verified. */
function LineChatMock() {
  return (
    <div
      className="w-full max-w-[330px] overflow-hidden rounded-[26px] bg-white shadow-[0_40px_90px_-20px_rgba(0,0,0,0.55)] ring-1 ring-white/10"
      role="img"
      aria-label="ตัวอย่างการส่งบิลค่าเช่าและตรวจสลิปอัตโนมัติผ่าน LINE"
    >
      <div className="flex items-center gap-2 bg-[#06c755] px-4 py-3 text-white">
        <span className="flex h-7 w-7 items-center justify-center rounded-full bg-white/25 text-sm font-bold">ห</span>
        <div className="leading-tight">
          <div className="text-sm font-semibold">หอพักสบาย</div>
          <div className="text-[11px] text-white/80">ออฟฟิเชียล</div>
        </div>
      </div>
      <div className="space-y-3 bg-[#8ab4d6]/20 px-3 py-4">
        <div className="ml-1 max-w-[88%] rounded-2xl rounded-tl-sm bg-white p-3 shadow-sm">
          <div className="mb-2 border-b border-dashed border-slate-200 pb-2">
            <div className="text-[11px] text-slate-400">บิลค่าเช่า · มิถุนายน</div>
            <div className="font-display text-sm font-semibold text-slate-800">ห้อง 101 · คุณสมชาย</div>
          </div>
          <div className="space-y-1 text-xs text-slate-600">
            <div className="flex justify-between"><span>ค่าเช่า</span><span className="tnum">3,500</span></div>
            <div className="flex justify-between"><span>ค่าน้ำ-ไฟ</span><span className="tnum">820</span></div>
          </div>
          <div className="mt-2 flex items-center justify-between border-t border-slate-100 pt-2">
            <span className="text-xs text-slate-500">รวม</span>
            <span className="font-display tnum text-lg font-bold text-[#1e5a8a]">฿4,320</span>
          </div>
          <div className="mt-2 rounded-lg bg-[#1e5a8a] py-1.5 text-center text-xs font-medium text-white">ดูบิล & จ่ายด้วย QR</div>
        </div>
        <div className="ml-auto max-w-[70%] rounded-2xl rounded-tr-sm bg-[#dcf8c6] p-2.5 shadow-sm">
          <div className="flex h-20 items-center justify-center rounded-lg bg-white/70 text-3xl">🧾</div>
          <div className="mt-1 text-right text-[10px] text-slate-500">ส่งสลิปแล้ว 09:24</div>
        </div>
        <div className="ml-1 max-w-[88%] rounded-2xl rounded-tl-sm bg-white p-3 shadow-sm">
          <div className="flex items-center gap-2 text-sm">
            <span className="text-lg text-[#0f766e]">✅</span>
            <span className="text-slate-700">ได้รับเงินแล้วค่ะ — ตรวจสลิปอัตโนมัติ</span>
          </div>
          <div className="mt-1 pl-7 text-xs text-[#0f766e]">ห้อง 101 ชำระครบ ฿4,320</div>
        </div>
      </div>
    </div>
  )
}

export function LandingPage() {
  const authed = !!authStorage.getToken()
  const faqs = [...FAQS, ...HOME_ENRICH.faq]

  useSeo({
    title: 'สบายหอ | ระบบจัดการหอพัก ออกบิล+ส่ง LINE เริ่มฟรี 500 เครดิต',
    description:
      'สบายหอ ระบบจัดการหอพักและอพาร์ทเม้นท์ออนไลน์ ออกบิลค่าเช่า จดมิเตอร์น้ำ-ไฟ ส่งบิลผ่าน LINE ตรวจสลิปอัตโนมัติ จ่ายเท่าที่ใช้ ไม่มีค่ารายเดือน เริ่มฟรีรับ 500 เครดิต',
    path: '/',
  })

  if (authed) return <Navigate to="/apartments" replace />

  return (
    <MarketingShell>
      <JsonLd
        data={{
          '@context': 'https://schema.org',
          '@type': 'FAQPage',
          mainEntity: faqs.map((f) => ({
            '@type': 'Question',
            name: f.q,
            acceptedAnswer: { '@type': 'Answer', text: f.a },
          })),
        }}
      />

      {/* ── Hero (Blueprint Navy) ──────────────────────────────────── */}
      <section className="relative overflow-hidden bg-[#0a2540] pt-28 pb-20 text-white sm:pt-32 lg:pb-28">
        <div className="lp-grid pointer-events-none absolute inset-0 opacity-90" aria-hidden />
        <div
          className="pointer-events-none absolute inset-0"
          style={{ background: 'radial-gradient(52% 56% at 74% 36%, rgba(233,185,73,0.20), transparent 70%)' }}
          aria-hidden
        />
        <div className="relative mx-auto grid max-w-6xl items-center gap-12 px-4 sm:px-6 lg:grid-cols-[1.05fr_1fr] lg:gap-8">
          <div className="lp-reveal">
            <span className="lp-eyebrow text-[#e9b949]">ระบบจัดการหอพัก &amp; อพาร์ทเม้นท์ออนไลน์</span>
            <h1 className="font-display mt-5 font-bold leading-[1.1] tracking-tight" style={{ fontSize: 'clamp(2.25rem,4.8vw,3.5rem)' }}>
              จัดการหอพักทั้งหลัง<br />
              <span className="text-[#e9b949]">จบในแอปเดียว</span>
            </h1>
            <p className="mt-5 max-w-xl text-lg leading-relaxed text-[#cdd9e6]">
              ออกบิลค่าเช่า จดมิเตอร์น้ำ-ไฟ ส่งบิลให้ผู้เช่าผ่าน <strong className="text-[#06c755]">LINE</strong>{' '}
              และตรวจสลิปอัตโนมัติ — <strong className="text-white">จ่ายเท่าที่ใช้ ไม่มีค่ารายเดือน</strong>
            </p>
            <div className="mt-8 flex flex-wrap items-center gap-3">
              <GoldButton to="/register" className="px-7 py-3.5 text-base">
                เริ่มใช้ฟรี — รับ 500 เครดิต
              </GoldButton>
              <a
                href="#features"
                className="rounded-full border border-white/25 !bg-white/5 px-6 py-3.5 text-base font-medium !text-white backdrop-blur transition hover:!bg-white/10"
              >
                ดูฟีเจอร์ทั้งหมด
              </a>
            </div>
            <div className="mt-7 flex flex-wrap gap-x-5 gap-y-2 text-sm text-[#aebfd2]">
              {['ไม่ต้องใช้บัตรเครดิต', 'ตั้งค่าเสร็จใน 5 นาที', 'ไม่มีผู้เช่า ไม่ต้องจ่าย'].map((t) => (
                <span key={t} className="inline-flex items-center gap-1.5">
                  <span className="text-[#06c755]">✓</span> {t}
                </span>
              ))}
            </div>
          </div>
          {/* Stacked-glass LINE flow */}
          <div className="lp-reveal relative mx-auto flex min-h-[440px] w-full max-w-[360px] items-center justify-center lg:mx-0 lg:ml-auto">
            <div className="absolute right-0 top-2 w-[230px] rotate-3 rounded-2xl bg-white/95 p-3 shadow-2xl ring-1 ring-white/10">
              <div className="flex items-center gap-2 rounded-lg bg-[#06c755] px-2.5 py-1.5 text-xs font-semibold text-white">✅ ตรวจสลิปอัตโนมัติ</div>
              <div className="mt-2 flex items-center justify-between text-sm">
                <span className="text-slate-500">ห้อง 101</span>
                <span className="font-display tnum font-bold text-[#0f766e]">฿4,320 ✓</span>
              </div>
              <div className="text-[11px] text-[#0f766e]">ชำระครบแล้ว</div>
            </div>
            <div className="relative mt-16 -rotate-1">
              <LineChatMock />
            </div>
          </div>
        </div>
      </section>

      {/* ── Pain → value (Porcelain) ───────────────────────────────── */}
      <section className="border-y border-[#e7ddc9] bg-[#f6f4ee]">
        <div className="lp-reveal mx-auto max-w-4xl px-4 py-14 text-center sm:px-6">
          <h2 className="font-display text-2xl font-bold text-[#0f172a] sm:text-3xl">
            เลิกจดมิเตอร์ในสมุด เลิก<span className="relative whitespace-nowrap text-[#c2901f]">ไล่ทวงทีละห้อง</span>
          </h2>
          <p className="mx-auto mt-3 max-w-2xl text-[#0f172a]/70">
            งานเก็บค่าเช่าที่เคยกินเวลาทั้งสุดสัปดาห์ — ออกบิล ส่งบิล ตามเงิน เช็กสลิป
            ให้สบายหอทำให้อัตโนมัติ คุณแค่กดยืนยัน
          </p>
        </div>
      </section>

      {/* ── Product showcase (real screenshots) ────────────────────── */}
      <section className="mx-auto max-w-6xl px-4 py-20 sm:px-6">
        <div className="lp-reveal mx-auto max-w-2xl text-center">
          <span className="lp-eyebrow text-[#c2901f]">ของจริง ไม่ใช่ภาพตกแต่ง</span>
          <h2 className="font-display mt-3 text-3xl font-bold text-[#0f172a] sm:text-4xl">เห็นของจริงก่อนเริ่มใช้</h2>
          <p className="mt-3 text-[#0f172a]/70">ภาพหน้าจอจริงจากระบบ — ใช้งานง่าย เห็นครบในที่เดียว</p>
        </div>
        <div className="mt-14 space-y-16">
          {SHOTS.map((s, i) => (
            <div key={s.src} className="lp-reveal grid items-center gap-8 lg:grid-cols-2 lg:gap-12">
              <div className={`relative ${i % 2 === 1 ? 'lg:order-2' : ''}`}>
                <div
                  className="pointer-events-none absolute -inset-6 -z-10"
                  style={{ background: 'radial-gradient(50% 50% at 50% 60%, rgba(233,185,73,0.16), transparent 70%)' }}
                  aria-hidden
                />
                <BrowserFrame src={s.src} alt={s.alt} />
              </div>
              <div className={i % 2 === 1 ? 'lg:order-1' : ''}>
                <div className="flex items-center gap-3">
                  <span className="font-display tnum flex h-9 w-9 items-center justify-center rounded-lg bg-[#0a2540] text-sm font-bold text-[#e9b949]">{s.n}</span>
                  <span className="rounded-full bg-[#0f766e]/10 px-3 py-1 text-xs font-medium text-[#0f766e]">{s.chip}</span>
                </div>
                <h3 className="font-display mt-4 text-2xl font-bold text-[#0f172a]">{s.title}</h3>
                <p className="mt-3 text-[#0f172a]/70">{s.desc}</p>
              </div>
            </div>
          ))}
        </div>
      </section>

      {/* ── Features ───────────────────────────────────────────────── */}
      <section id="features" className="scroll-mt-24 border-y border-[#e7ddc9] bg-[#f6f4ee]">
        <div className="mx-auto max-w-6xl px-4 py-20 sm:px-6">
          <div className="lp-reveal mx-auto max-w-2xl text-center">
            <span className="lp-eyebrow text-[#c2901f]">ฟีเจอร์</span>
            <h2 className="font-display mt-3 text-3xl font-bold text-[#0f172a] sm:text-4xl">ทุกอย่างที่หอพักต้องใช้ ในที่เดียว</h2>
            <p className="mt-3 text-[#0f172a]/70">ตั้งแต่ออกบิลจนถึงรับเงิน — ครบทั้งวงจร พร้อมผู้ช่วย AI บน LINE</p>
          </div>
          <div className="mt-12 grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
            {FEATURES.map((f) => (
              <div
                key={f.title}
                className="lp-reveal group relative overflow-hidden rounded-2xl border border-[#e7ddc9] bg-white p-6 shadow-sm transition duration-200 hover:-translate-y-1 hover:shadow-lg"
              >
                <span className="absolute inset-x-0 top-0 h-[3px] bg-gradient-to-r from-[#e9b949] to-transparent opacity-70 transition group-hover:opacity-100" aria-hidden />
                <div className="flex h-12 w-12 items-center justify-center rounded-xl bg-gradient-to-br from-[#0e3052] to-[#0f766e] text-xl text-white shadow-sm">
                  {f.icon}
                </div>
                <h3 className="font-display mt-4 flex items-center gap-2 text-lg font-semibold text-[#0f172a]">
                  {f.title}
                  {f.line && <span className="rounded bg-[#06c755]/10 px-1.5 py-0.5 text-[10px] font-semibold text-[#06c755]">LINE</span>}
                </h3>
                <p className="mt-1.5 text-sm leading-relaxed text-[#0f172a]/70">{f.desc}</p>
              </div>
            ))}
          </div>
          <div className="lp-reveal mt-10 text-center">
            <a href="/features" className="font-semibold !text-[#0f766e] hover:!text-[#0a2540]">
              ดูรายละเอียดทุกฟีเจอร์ →
            </a>
          </div>
        </div>
      </section>

      {/* ── Spotlight: auto late-fee chase (darkest band) ──────────── */}
      <section className="relative overflow-hidden bg-[#0a2540] text-white">
        <div className="lp-grid pointer-events-none absolute inset-0 opacity-80" aria-hidden />
        <div
          className="pointer-events-none absolute inset-0"
          style={{ background: 'radial-gradient(46% 60% at 24% 76%, rgba(233,185,73,0.16), transparent 70%)' }}
          aria-hidden
        />
        <div className="relative mx-auto grid max-w-6xl items-center gap-12 px-4 py-20 sm:px-6 lg:grid-cols-2">
          <div className="lp-reveal flex justify-center lg:order-2 lg:justify-end">
            <div className="rotate-1"><ReminderMock /></div>
          </div>
          <div className="lp-reveal lg:order-1">
            <span className="lp-eyebrow text-[#e9b949]">ทวงค่าเช่าอัตโนมัติ</span>
            <h2 className="font-display mt-4 text-3xl font-bold sm:text-4xl">ไม่ต้องไล่ทวงค่าเช่าเอง</h2>
            <p className="mt-4 max-w-lg text-[#cdd9e6]">
              ตั้งค่าปรับล่าช้าครั้งเดียว — บิลที่เกินกำหนด ระบบจะส่งข้อความเตือนผ่าน <strong className="text-[#06c755]">LINE</strong>{' '}
              ให้ผู้เช่าเองทุก 5 วัน พร้อม <strong className="text-white">คิดค่าปรับสะสมรวมในยอดที่ต้องจ่าย</strong> ให้อัตโนมัติ
            </p>
            <ul className="mt-6 space-y-2.5 text-sm text-[#cdd9e6]">
              {['คำนวณค่าปรับต่อวันให้เอง ตามที่คุณตั้ง', 'เตือนซ้ำอัตโนมัติจนกว่าจะชำระ', 'ยกเว้นค่าปรับให้รายห้องได้ เมื่อต้องการ'].map((t) => (
                <li key={t} className="flex items-center gap-2.5"><span className="text-[#e9b949]">✓</span> {t}</li>
              ))}
            </ul>
          </div>
        </div>
      </section>

      {/* ── How it works (Porcelain ledger trail) ──────────────────── */}
      <section className="border-y border-[#e7ddc9] bg-[#f6f4ee]">
        <div className="mx-auto max-w-5xl px-4 py-20 sm:px-6">
          <h2 className="lp-reveal font-display text-center text-3xl font-bold text-[#0f172a] sm:text-4xl">เริ่มใช้ง่ายใน 3 ขั้นตอน</h2>
          <div className="relative mt-12 grid gap-6 md:grid-cols-3">
            <div className="absolute left-[16%] right-[16%] top-9 hidden border-t-2 border-dashed border-[#c2901f]/40 md:block" aria-hidden />
            {STEPS.map((s) => (
              <div key={s.n} className="lp-reveal relative rounded-2xl border border-[#e7ddc9] bg-white p-6 text-center shadow-sm">
                <span className="font-display tnum mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-[#e9b949] text-lg font-bold text-[#0a2540] shadow">{s.n}</span>
                <h3 className="font-display mt-4 text-lg font-semibold text-[#0f172a]">{s.title}</h3>
                <p className="mt-1.5 text-sm text-[#0f172a]/70">{s.desc}</p>
              </div>
            ))}
          </div>
        </div>
      </section>

      {/* ── Who it's for (use-cases, SEO) ──────────────────────────── */}
      <section className="mx-auto max-w-6xl px-4 py-20 sm:px-6">
        <div className="lp-reveal mx-auto max-w-2xl text-center">
          <span className="lp-eyebrow justify-center text-[#c2901f]">เหมาะกับใคร</span>
          <h2 className="font-display mt-3 text-3xl font-bold text-[#0f172a] sm:text-4xl">ใช้ได้กับที่พักให้เช่าทุกแบบ</h2>
          <p className="mt-3 text-[#0f172a]/70">หอพัก อพาร์ทเม้นท์ ห้องเช่า หรือบ้านเช่า — สบายหอปรับให้เข้ากับการเก็บค่าเช่าของคุณ</p>
        </div>
        <div className="mt-12 grid gap-5 sm:grid-cols-2 lg:grid-cols-4">
          {HOME_ENRICH.useCases.map((u) => (
            <div key={u.audience} className="lp-reveal rounded-2xl border border-[#e7ddc9] bg-white p-6 shadow-sm">
              <span className="inline-block rounded-full bg-[#0a2540] px-3 py-1 text-xs font-semibold text-[#e9b949]">{u.audience}</span>
              <h3 className="font-display mt-4 text-lg font-semibold text-[#0f172a]">{u.title}</h3>
              <p className="mt-2 text-sm leading-relaxed text-[#0f172a]/70">{u.description}</p>
            </div>
          ))}
        </div>
      </section>

      {/* ── Pricing wedge ──────────────────────────────────────────── */}
      <section id="pricing" className="scroll-mt-24 border-y border-[#e7ddc9] bg-[#f6f4ee]">
        <div className="mx-auto max-w-5xl px-4 py-20 sm:px-6">
          <div className="lp-reveal mx-auto max-w-2xl text-center">
            <span className="lp-eyebrow justify-center text-[#0f766e]">จ่ายเท่าที่ใช้ · ไม่มีรายเดือน</span>
            <h2 className="font-display mt-3 text-3xl font-bold text-[#0f172a] sm:text-4xl">ราคาที่ยุติธรรมกับเจ้าของหอ</h2>
            <p className="mt-3 text-[#0f172a]/70">ไม่มีค่ารายเดือน ไม่มีสัญญาผูกมัด — เดือนไหนไม่ออกบิล ก็ไม่เสียเงินสักบาท</p>
          </div>

          <div className="lp-reveal mt-12 grid items-stretch gap-6 lg:grid-cols-2">
            <div className="lp-perf relative overflow-hidden rounded-3xl bg-gradient-to-br from-[#0a2540] to-[#1e5a8a] p-8 text-white shadow-xl ring-1 ring-white/10">
              <div className="absolute right-5 top-5 rounded-full bg-[#e9b949] px-2.5 py-1 text-[11px] font-bold text-[#0a2540]">เริ่มที่นี่</div>
              <div className="mt-2 text-sm font-medium text-[#aebfd2]">เริ่มต้นใช้งาน</div>
              <div className="font-display mt-1 flex items-baseline gap-2">
                <span className="text-5xl font-bold">ฟรี</span>
                <span className="text-[#e9b949]">+ 500 เครดิต</span>
              </div>
              <p className="mt-3 text-sm text-[#cdd9e6]">สมัครแล้วได้ 500 เครดิตทันที พอออกบิลได้ถึง 500 ห้อง ไม่ต้องใช้บัตรเครดิต</p>
              <GoldButton to="/register" className="mt-7 w-full py-3">สมัครฟรีเลย</GoldButton>
            </div>

            <div className="rounded-3xl border border-[#e7ddc9] bg-white p-8 shadow-sm">
              <div className="text-sm font-medium text-[#0f172a]/60">เติมเมื่อใช้หมด</div>
              <div className="font-display mt-1 text-2xl font-bold text-[#0f172a]">1 เครดิต = ออกบิล 1 ห้อง</div>
              <ul className="font-display mt-5 space-y-3 text-sm">
                {[
                  ['฿100', '100 เครดิต', ''],
                  ['฿300', '309 เครดิต', '+3%'],
                  ['฿500', '525 เครดิต', '+5%'],
                  ['฿1,000', '1,100 เครดิต', '+10%'],
                ].map(([price, credits, bonus]) => (
                  <li key={price} className="flex items-center gap-3">
                    <span className="tnum font-semibold text-[#0f172a]">{price}</span>
                    <span className="flex-1 border-b border-dotted border-[#d8cdb5]" aria-hidden />
                    <span className="tnum text-[#0f172a]/70">{credits}</span>
                    {bonus && <span className="tnum rounded bg-[#0f766e]/10 px-1.5 py-0.5 text-xs font-medium text-[#0f766e]">{bonus}</span>}
                  </li>
                ))}
              </ul>
              <p className="mt-5 text-xs text-[#0f172a]/45">เติมผ่านพร้อมเพย์ แนบสลิป ระบบเติมเครดิตให้อัตโนมัติ</p>
              <div className="mt-4">
                <a href="/pricing" className="text-sm font-semibold !text-[#0f766e] hover:!text-[#0a2540]">ดูรายละเอียดราคา →</a>
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* ── Why us (Porcelain) ─────────────────────────────────────── */}
      <section className="bg-[#f6f4ee]">
        <div className="mx-auto max-w-5xl px-4 py-16 sm:px-6">
          <h2 className="lp-reveal font-display text-center text-2xl font-bold text-[#0f172a] sm:text-3xl">ทำไมเจ้าของหอเลือกสบายหอ</h2>
          <div className="mt-10 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {[
              ['💸', 'จ่ายเท่าที่ใช้', 'ไม่มีค่ารายเดือน ต่างจากระบบทั่วไป'],
              ['💬', 'อยู่บน LINE', 'ผู้เช่าไม่ต้องโหลดแอปใหม่'],
              ['🤖', 'มีผู้ช่วย AI', 'ตอบผู้เช่าแทนคุณ 24 ชม.'],
              ['🚀', 'เริ่มเองได้เลย', 'ตั้งค่าง่าย ไม่ต้องรอติดตั้ง'],
            ].map(([icon, t, d]) => (
              <div key={t} className="lp-reveal rounded-2xl border border-[#e7ddc9] bg-white p-5 text-center shadow-sm">
                <div className="text-2xl">{icon}</div>
                <div className="font-display mt-2 font-semibold text-[#0f172a]">{t}</div>
                <div className="mt-1 text-xs text-[#0f172a]/60">{d}</div>
              </div>
            ))}
          </div>
        </div>
      </section>

      {/* ── FAQ ────────────────────────────────────────────────────── */}
      <section id="faq" className="mx-auto max-w-3xl scroll-mt-24 px-4 py-20 sm:px-6">
        <h2 className="lp-reveal font-display text-center text-3xl font-bold text-[#0f172a] sm:text-4xl">คำถามที่พบบ่อย</h2>
        <div className="mt-10 space-y-3">
          {faqs.map((f) => (
            <details key={f.q} className="lp-reveal group rounded-2xl border border-[#e7ddc9] bg-white p-5 open:border-l-[3px] open:border-l-[#e9b949] open:shadow-sm">
              <summary className="flex cursor-pointer list-none items-center justify-between gap-3 font-medium text-[#0f172a]">
                {f.q}
                <span className="text-xl text-[#c2901f] transition group-open:rotate-45">+</span>
              </summary>
              <p className="mt-3 text-sm leading-relaxed text-[#0f172a]/70">{f.a}</p>
            </details>
          ))}
        </div>
      </section>

      {/* ── Final CTA (Blueprint Navy, spine node) ─────────────────── */}
      <section className="relative overflow-hidden bg-[#0a2540] text-white">
        <div className="lp-grid pointer-events-none absolute inset-0 opacity-70" aria-hidden />
        <div className="lp-reveal relative mx-auto max-w-3xl px-4 py-24 text-center sm:px-6">
          <span
            className="absolute left-1/2 top-1/2 -z-0 h-4 w-4 -translate-x-1/2 -translate-y-1/2 rounded-full bg-[#e9b949]"
            style={{ boxShadow: '0 0 40px 12px rgba(233,185,73,0.45)' }}
            aria-hidden
          />
          <h2 className="font-display relative text-3xl font-bold sm:text-4xl">พร้อมให้หอพักของคุณสบายขึ้นหรือยัง?</h2>
          <p className="relative mx-auto mt-3 max-w-xl text-[#cdd9e6]">สมัครฟรีวันนี้ รับ 500 เครดิต ออกบิลแรกได้ภายใน 5 นาที</p>
          <div className="relative mt-8">
            <GoldButton to="/register" className="px-8 py-3.5 text-base">เริ่มใช้ฟรี — รับ 500 เครดิต</GoldButton>
          </div>
        </div>
      </section>
    </MarketingShell>
  )
}
