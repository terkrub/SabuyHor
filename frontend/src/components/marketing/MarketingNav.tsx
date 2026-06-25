import { useState } from 'react'
import { Link } from 'react-router-dom'
import sabaiHorMark from '../../img/SabaiHorMark.png'
import { authStorage } from '../../lib/authStorage'
import { BrandText } from '../BrandText'
import { GoldButton } from './GoldButton'

const NAV_LINKS = [
  { to: '/features', label: 'ฟีเจอร์' },
  { to: '/pricing', label: 'ราคา' },
  { to: '/blog', label: 'บทความ' },
]

/**
 * Floating glass nav shared across all marketing pages. It sits over a navy
 * header on every page (so the white text stays legible) and "docks" to a
 * solid navy once scrolled past it (the effect lives in MarketingShell).
 */
export function MarketingNav() {
  // Reflect the signed-in state so a logged-in owner who opens the help/blog
  // pages doesn't see "เข้าสู่ระบบ / เริ่มฟรี" and think they've been logged out.
  // (Read once on mount; the prerendered snapshot has no token → shows the
  // marketing CTAs, which is what new visitors should see.)
  const [loggedIn] = useState(() => !!authStorage.getToken())
  return (
    <header className="sticky top-3 z-40 px-3 sm:top-4 sm:px-4">
      <div
        id="lp-nav"
        className="lp-nav mx-auto flex max-w-6xl items-center justify-between rounded-full py-2.5 pl-4 pr-2.5 sm:pl-5"
      >
        <Link to="/" className="flex items-center gap-2.5">
          <span className="grid h-9 w-9 place-items-center rounded-xl bg-white p-1 shadow-[0_4px_14px_rgba(2,12,26,0.35)] ring-1 ring-white/50">
            <img src={sabaiHorMark} alt="" className="h-full w-full object-contain" />
          </span>
          <BrandText size="lg" light />
        </Link>
        <nav className="hidden items-center gap-8 text-sm font-semibold md:flex">
          {NAV_LINKS.map((l) => (
            <Link
              key={l.to}
              to={l.to}
              className="lp-navlink !text-white/90 hover:!text-white"
            >
              {l.label}
            </Link>
          ))}
        </nav>
        <div className="flex items-center gap-1.5">
          {loggedIn ? (
            <GoldButton to="/dashboard" className="px-5 py-2 text-sm">
              ไปที่แดชบอร์ด
            </GoldButton>
          ) : (
            <>
              <Link
                to="/login"
                className="hidden rounded-full px-4 py-2 text-sm font-semibold !text-white/90 transition hover:!bg-white/10 hover:!text-white sm:inline-block"
              >
                เข้าสู่ระบบ
              </Link>
              <GoldButton to="/register" className="px-5 py-2 text-sm">
                เริ่มฟรี
                <span className="ml-2 rounded-full bg-[#06c755] px-1.5 py-0.5 text-[10px] font-semibold text-white">
                  500 เครดิต
                </span>
              </GoldButton>
            </>
          )}
        </div>
      </div>
    </header>
  )
}
