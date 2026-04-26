import { LogoutOutlined } from '@ant-design/icons'
import { Badge, Button, Space, Tag, Tooltip } from 'antd'
import type { ReactNode } from 'react'
import { Link, NavLink, useNavigate } from 'react-router-dom'
import sabaiHorLogo from '../img/SabaiHorLogo.png'
import type { StoredUser } from '../lib/authStorage'
import { logout } from '../lib/auth'
import { BrandText } from './BrandText'

type Props = {
  user: StoredUser
  children: ReactNode
}

const navItems = [
  { to: '/', label: 'หน้าหลัก', end: true },
  { to: '/apartments', label: 'หอพักของฉัน' },
]

export function AppShell({ user, children }: Props) {
  const navigate = useNavigate()

  function handleLogout() {
    logout()
    navigate('/login', { replace: true })
  }

  return (
    <div className="flex min-h-screen flex-col bg-gradient-to-b from-sky-50/90 via-white to-emerald-50/40">
      <header className="sticky top-0 z-10 border-b border-sky-900/5 bg-white/80 backdrop-blur">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6">
          <Link to="/" className="flex items-center gap-3">
            <img
              src={sabaiHorLogo}
              alt="สบายหอ"
              className="h-10 w-auto object-contain"
            />
            <span className="hidden sm:inline">
              <BrandText />
            </span>
          </Link>

          <nav className="order-3 w-full sm:order-none sm:w-auto">
            <Space size="small" wrap>
              {navItems.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  className={({ isActive }) =>
                    [
                      'rounded-full px-3 py-1.5 text-sm transition-colors',
                      isActive
                        ? 'bg-[#1e5a8a] text-white'
                        : 'text-slate-600 hover:bg-slate-100',
                    ].join(' ')
                  }
                >
                  {item.label}
                </NavLink>
              ))}
            </Space>
          </nav>

          <Space wrap size="small">
            <Tooltip title="เครดิตคงเหลือในระบบ">
              <Badge
                count={user.credits}
                overflowCount={99999}
                showZero
                style={{ backgroundColor: '#0f766e' }}
              >
                <Tag color="geekblue" className="!mr-0 !px-3 !py-1">
                  เครดิต
                </Tag>
              </Badge>
            </Tooltip>
            <span className="hidden text-sm text-slate-600 md:inline">
              {user.fullName}
            </span>
            <Button icon={<LogoutOutlined />} onClick={handleLogout}>
              ออกจากระบบ
            </Button>
          </Space>
        </div>
      </header>

      <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-8 sm:px-6 sm:py-10">
        {children}
      </main>

      <footer className="border-t border-sky-900/5 bg-white/60 py-6 text-center text-sm text-slate-500">
        © {new Date().getFullYear()} <BrandText size="sm" /> · SabaiHor
      </footer>
    </div>
  )
}
