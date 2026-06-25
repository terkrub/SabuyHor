import { Link } from 'react-router-dom'
import sabaiHorMark from '../../img/SabaiHorMark.png'
import { ARTICLE_META } from '../../content/articles'
import { BrandText } from '../BrandText'

function FooterCol({
  title,
  links,
}: {
  title: string
  links: { to: string; label: string }[]
}) {
  return (
    <div>
      <div className="font-display text-sm font-semibold text-white">{title}</div>
      <ul className="mt-3 space-y-2 text-sm">
        {links.map((l) => (
          <li key={l.to + l.label}>
            <Link
              to={l.to}
              className="!text-[#aebfd2] transition hover:!text-white"
            >
              {l.label}
            </Link>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** Shared navy footer with an internal-link ledger (crawlability + equity). */
export function MarketingFooter() {
  const year = new Date().getFullYear()
  return (
    <footer className="relative bg-[#0a2540] text-white">
      <div
        className="absolute inset-x-0 top-0 h-px bg-gradient-to-r from-transparent via-[#e9b949] to-transparent"
        aria-hidden
      />
      <div className="mx-auto max-w-6xl px-4 py-14 sm:px-6">
        <div className="grid gap-10 sm:grid-cols-2 lg:grid-cols-[1.4fr_1fr_1fr_1fr]">
          <div>
            <Link to="/" className="flex items-center gap-2.5">
              <span className="grid h-9 w-9 place-items-center rounded-xl bg-white p-1 ring-1 ring-white/50">
                <img src={sabaiHorMark} alt="" className="h-full w-full object-contain" />
              </span>
              <BrandText size="lg" light />
            </Link>
            <p className="mt-4 max-w-xs text-sm leading-relaxed text-[#aebfd2]">
              ระบบจัดการหอพักและอพาร์ทเม้นท์ออนไลน์ ออกบิลค่าเช่า ส่งบิลผ่าน LINE
              และตรวจสลิปอัตโนมัติ จ่ายเท่าที่ใช้ ไม่มีค่ารายเดือน
            </p>
          </div>
          <FooterCol
            title="ผลิตภัณฑ์"
            links={[
              { to: '/features', label: 'ฟีเจอร์ทั้งหมด' },
              { to: '/pricing', label: 'ราคา' },
              { to: '/register', label: 'สมัครใช้ฟรี' },
              { to: '/login', label: 'เข้าสู่ระบบ' },
            ]}
          />
          <FooterCol
            title="บทความ"
            links={[
              { to: '/blog', label: 'บทความทั้งหมด' },
              ...ARTICLE_META.map((a) => ({
                to: `/blog/${a.slug}`,
                label: a.navTitle,
              })),
            ]}
          />
          <FooterCol
            title="คู่มือการใช้งาน"
            links={[
              { to: '/blog/guide/getting-started', label: 'เริ่มต้นใช้งาน' },
              { to: '/blog/guide/monthly-bill', label: 'ออกบิลรายเดือน' },
              { to: '/blog/guide/line-setup', label: 'เชื่อมต่อ LINE' },
              { to: '/blog/guide/slip-verification', label: 'ตรวจสลิปอัตโนมัติ' },
            ]}
          />
        </div>
        <div className="mt-10 border-t border-white/10 pt-6 text-center text-xs text-[#7e93ab]">
          © {year} สบายหอ (SabaiHor) — โปรแกรมจัดการหอพักและอพาร์ทเม้นท์ออนไลน์ ·
          sabaihor.com
        </div>
      </div>
    </footer>
  )
}
