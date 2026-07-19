import { LogoutOutlined, PlusOutlined, ThunderboltOutlined } from '@ant-design/icons'
import { Dropdown, Tooltip } from 'antd'
import { Link, NavLink, Outlet, useNavigate } from 'react-router-dom'
import sabaiHorLogo from '../img/SabaiHorLogo.png'
import { logout } from '../lib/auth'
import { useAuthCtx, type AuthOutletCtx } from '../lib/layoutCtx'
import { BrandText } from './BrandText'
import { ErrorBoundary } from './ErrorBoundary'

/** Account-level shell — a light top bar over the cross-apartment Dashboard and
 *  the apartment picker. Apartment-scoped pages use ApartmentLayout instead. */
export function AccountLayout() {
  const { user, reloadUser } = useAuthCtx()
  const navigate = useNavigate()

  const navItems = [
    { to: '/apartments', label: 'หอพักของฉัน', end: false },
    { to: '/dashboard', label: 'แดชบอร์ดรวม', end: true },
    ...(user.isAdmin ? [{ to: '/admin', label: 'ผู้ดูแลระบบ', end: false }] : []),
  ]

  function handleLogout() {
    logout()
    navigate('/login', { replace: true })
  }

  const userMenu = {
    items: [
      { key: 'name', label: user.fullName, disabled: true },
      { type: 'divider' as const },
      {
        key: 'logout',
        danger: true,
        icon: <LogoutOutlined />,
        label: 'ออกจากระบบ',
        onClick: handleLogout,
      },
    ],
  }

  const ctx: AuthOutletCtx = { user, reloadUser }

  return (
    <div className="flex min-h-screen flex-col bg-[var(--sbh-surface)]">
      <header className="sticky top-0 z-20 border-b border-slate-900/5 bg-white/85 backdrop-blur">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6">
          <Link to="/" className="flex items-center gap-3">
            <img src={sabaiHorLogo} alt="สบายหอ" className="h-9 w-auto object-contain" />
            <span className="hidden sm:inline">
              <BrandText size="lg" />
            </span>
          </Link>

          <nav className="order-3 w-full sm:order-none sm:w-auto">
            <div className="flex flex-wrap items-center gap-1.5">
              {navItems.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  className={({ isActive }) =>
                    [
                      'rounded-full px-4 py-1.5 text-sm font-medium transition-colors',
                      isActive
                        ? 'bg-[#1e5a8a] text-white'
                        : 'text-slate-600 hover:bg-slate-100',
                    ].join(' ')
                  }
                >
                  {item.label}
                </NavLink>
              ))}
            </div>
          </nav>

          <div className="flex items-center gap-2 sm:gap-3">
            <Tooltip
              title={
                (user.freeCredits ?? 0) > 0
                  ? `เติมเงิน ${(user.paidCredits ?? 0).toLocaleString('th-TH')} · ฟรี ${(
                      user.freeCredits ?? 0
                    ).toLocaleString('th-TH')}${
                      user.freeCreditsExpireAt
                        ? ` (หมดอายุ ${new Date(
                            user.freeCreditsExpireAt,
                          ).toLocaleDateString('th-TH', {
                            day: 'numeric',
                            month: 'short',
                            year: 'numeric',
                          })})`
                        : ''
                    }`
                  : 'เติมเครดิต'
              }
            >
              <Link
                to="/credits"
                className="inline-flex items-center gap-1.5 rounded-full bg-emerald-50 px-3 py-1 text-sm font-medium text-emerald-700 transition-colors hover:bg-emerald-100"
              >
                <ThunderboltOutlined />
                <span className="tnum">{user.credits.toLocaleString('th-TH')}</span>
                <PlusOutlined className="text-[10px] opacity-70" />
              </Link>
            </Tooltip>
            <Dropdown menu={userMenu} trigger={['click']} placement="bottomRight">
              <button className="sbh-focus flex items-center gap-2 rounded-full py-1 pl-1 pr-2 hover:bg-slate-100">
                <span className="flex h-8 w-8 items-center justify-center rounded-full bg-[#1e5a8a] text-sm font-semibold text-white">
                  {user.fullName.trim().charAt(0) || 'U'}
                </span>
                <span className="hidden text-sm text-slate-600 md:inline">
                  {user.fullName}
                </span>
              </button>
            </Dropdown>
          </div>
        </div>
      </header>

      <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-8 sm:px-6 sm:py-10">
        {/* Scoped so a page crash keeps the shell (sidebar, switcher,
            nav) alive — only the content area shows the error. */}
        <ErrorBoundary area="account-page">
          <Outlet context={ctx} />
        </ErrorBoundary>
      </main>

      <footer className="border-t border-slate-900/5 bg-white/60 py-6 text-center text-sm text-slate-500">
        © {new Date().getFullYear()} <BrandText size="sm" /> · SabaiHor
      </footer>
    </div>
  )
}
