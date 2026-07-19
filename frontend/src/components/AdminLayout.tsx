import {
  DashboardOutlined,
  LogoutOutlined,
  SettingOutlined,
  TeamOutlined,
} from '@ant-design/icons'
import { Dropdown } from 'antd'
import { Link, NavLink, Navigate, Outlet, useNavigate } from 'react-router-dom'
import { logout } from '../lib/auth'
import { useAuthCtx, type AuthOutletCtx } from '../lib/layoutCtx'
import { ErrorBoundary } from './ErrorBoundary'

const adminNav = [
  { to: '/admin', label: 'แดชบอร์ด', icon: <DashboardOutlined />, end: true },
  { to: '/admin/users', label: 'ผู้ใช้งาน', icon: <TeamOutlined />, end: false },
  { to: '/admin/config', label: 'ตั้งค่าระบบ', icon: <SettingOutlined />, end: false },
]

/** Platform back-office shell. Only reachable by allowlisted admins — guards on
 *  the user's isAdmin flag (the backend independently enforces the same gate, so
 *  this is just to hide the UI). */
export function AdminLayout() {
  const { user, reloadUser } = useAuthCtx()
  const navigate = useNavigate()

  if (!user.isAdmin) return <Navigate to="/dashboard" replace />

  function handleLogout() {
    logout()
    navigate('/login', { replace: true })
  }

  const userMenu = {
    items: [
      { key: 'name', label: user.fullName, disabled: true },
      { key: 'app', label: 'กลับหน้าผู้ใช้', onClick: () => navigate('/dashboard') },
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
    <div className="flex min-h-screen bg-[var(--sbh-surface)]">
      <aside className="hidden w-56 flex-shrink-0 flex-col border-r border-slate-900/10 bg-white px-3 py-4 sm:flex">
        <div className="flex items-center gap-2 px-2 pb-4">
          <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-[#1e5a8a] text-white">
            <DashboardOutlined />
          </span>
          <div className="leading-tight">
            <div className="text-sm font-semibold text-slate-800">SabaiHor</div>
            <div className="text-[11px] text-slate-400">ผู้ดูแลระบบ</div>
          </div>
        </div>
        <nav className="flex flex-col gap-1">
          {adminNav.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.end}
              className={({ isActive }) =>
                [
                  'flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm transition-colors',
                  isActive
                    ? 'bg-[#1e5a8a]/10 font-medium text-[#1e5a8a]'
                    : 'text-slate-600 hover:bg-slate-100',
                ].join(' ')
              }
            >
              <span className="text-base">{item.icon}</span>
              {item.label}
            </NavLink>
          ))}
        </nav>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-20 flex items-center justify-between border-b border-slate-900/5 bg-white/85 px-4 py-3 backdrop-blur sm:px-6">
          <div className="flex items-center gap-2">
            <span className="text-base font-semibold text-slate-800">
              แผงผู้ดูแลระบบ
            </span>
            <nav className="ml-3 flex gap-1 sm:hidden">
              {adminNav.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  className={({ isActive }) =>
                    [
                      'rounded-full px-3 py-1 text-xs',
                      isActive
                        ? 'bg-[#1e5a8a] text-white'
                        : 'text-slate-600 hover:bg-slate-100',
                    ].join(' ')
                  }
                >
                  {item.label}
                </NavLink>
              ))}
            </nav>
          </div>
          <div className="flex items-center gap-3">
            <Link to="/dashboard" className="text-sm text-slate-500 hover:text-slate-700">
              ออกจากแผงผู้ดูแล
            </Link>
            <Dropdown menu={userMenu} trigger={['click']} placement="bottomRight">
              <button className="sbh-focus flex items-center gap-2 rounded-full py-1 pl-1 pr-2 hover:bg-slate-100">
                <span className="flex h-8 w-8 items-center justify-center rounded-full bg-[#1e5a8a] text-sm font-semibold text-white">
                  {user.fullName.trim().charAt(0) || 'A'}
                </span>
              </button>
            </Dropdown>
          </div>
        </header>

        <main className="mx-auto w-full max-w-5xl flex-1 px-4 py-6 sm:px-6">
          {/* Scoped so a page crash keeps the shell (sidebar, switcher,
              nav) alive — only the content area shows the error. */}
          <ErrorBoundary area="admin-page">
            <Outlet context={ctx} />
          </ErrorBoundary>
        </main>
      </div>
    </div>
  )
}
