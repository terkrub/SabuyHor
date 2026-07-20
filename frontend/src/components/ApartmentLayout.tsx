import { LogoutOutlined, MenuOutlined, PlusOutlined, ReadOutlined, ThunderboltOutlined } from '@ant-design/icons'
import { Drawer, Dropdown, Grid, Tooltip } from 'antd'
import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Link,
  NavLink,
  Outlet,
  useLocation,
  useNavigate,
  useParams,
} from 'react-router-dom'
import { apartments as apartmentsApi, apartmentRole, type Apartment } from '../lib/apartments'
import { apartmentProfileApi } from '../lib/apartmentProfile'
import { useApartmentLogos } from '../lib/useApartmentLogos'
import { usePendingCounts, type PendingCounts } from '../lib/pendingCounts'
import {
  APARTMENT_NAV,
  NAV_GROUPS,
  navTitle,
  type NavGroup,
} from '../lib/apartmentNav'
import { useAuthCtx, type ApartmentOutletCtx } from '../lib/layoutCtx'
import { logout } from '../lib/auth'
import { useServiceRates } from '../lib/serviceRates'
import { PageLoader } from './PageLoader'
import { ErrorBoundary } from './ErrorBoundary'
import { ApartmentSwitcher } from './ApartmentSwitcher'

const RAIL_W = 248

/** The navy rail body — shared by the fixed desktop sidebar and the mobile
 *  drawer. `onNavigate` lets the drawer close itself when a link is tapped. */
function RailContent({
  apartment,
  apartments,
  logoUrl,
  logoByApt,
  pending,
  onNavigate,
}: {
  apartment: Apartment | null
  apartments: Apartment[]
  logoUrl?: string | null
  logoByApt?: Record<string, string>
  pending?: PendingCounts
  onNavigate?: () => void
}) {
  const { id = '' } = useParams<{ id: string }>()

  const itemsByGroup = useMemo(() => {
    const map = new Map<NavGroup, typeof APARTMENT_NAV>()
    for (const item of APARTMENT_NAV) {
      if (item.gate && !item.gate(apartment)) continue
      const arr = map.get(item.group) ?? []
      arr.push(item)
      map.set(item.group, arr)
    }
    return map
  }, [apartment])

  return (
    <div className="sbh-rail sbh-rail-scroll flex h-full flex-col overflow-y-auto pb-3 pt-4">
      <ApartmentSwitcher
        current={apartment}
        apartments={apartments}
        variant="rail"
        logoUrl={logoUrl}
        logoByApt={logoByApt}
        onNavigate={onNavigate}
      />

      <nav className="mt-3 flex-1 px-1">
        {NAV_GROUPS.map((group) => {
          const items = itemsByGroup.get(group.key)
          if (!items || items.length === 0) return null
          return (
            <div key={group.key} className="mb-1">
              {group.label && <div className="sbh-eyebrow">{group.label}</div>}
              {items.map((item) => (
                <NavLink
                  key={item.key}
                  to={item.to ? `/apartments/${id}/${item.to}` : `/apartments/${id}`}
                  end={item.to === ''}
                  onClick={onNavigate}
                  className={({ isActive }) =>
                    ['sbh-nav', isActive ? 'active' : ''].join(' ')
                  }
                >
                  {item.icon}
                  <span>{item.label}</span>
                  {(() => {
                    // Queues that fill up from OUTSIDE the app (a tenant sends a
                    // slip or a request over LINE) get a count, so the owner can
                    // see work is waiting without opening the page to check.
                    const n =
                      item.key === 'slip-review'
                        ? (pending?.slipReviews ?? 0)
                        : item.key === 'move-out-requests'
                          ? (pending?.tenantRequests ?? 0)
                          : 0
                    if (n <= 0) return null
                    return (
                      <span className="sbh-nav-badge" aria-label={`${n} รายการรอดำเนินการ`}>
                        {n > 99 ? '99+' : n}
                      </span>
                    )
                  })()}
                </NavLink>
              ))}
            </div>
          )
        })}
      </nav>

      {/* Help center — opens the step-by-step guides in a new tab so owners can
          follow along without leaving the workspace. */}
      <div className="mt-2 border-t border-white/10 px-1 pt-2">
        <a
          href="/blog"
          target="_blank"
          rel="noreferrer"
          onClick={onNavigate}
          className="sbh-nav"
        >
          <ReadOutlined />
          <span>คู่มือการใช้งาน</span>
        </a>
      </div>
    </div>
  )
}

export function ApartmentLayout() {
  const { id = '' } = useParams<{ id: string }>()
  const { user, reloadUser } = useAuthCtx()
  const rates = useServiceRates()
  const navigate = useNavigate()
  const location = useLocation()
  const screens = Grid.useBreakpoint()
  const isDesktop = screens.md !== false

  const [aptState, setAptState] = useState<{
    forId: string
    apartment: Apartment | null
    notFound: boolean
  }>({ forId: '', apartment: null, notFound: false })
  const [list, setList] = useState<Apartment[]>([])
  const [drawerOpen, setDrawerOpen] = useState(false)
  // The apartment's uploaded logo lives on its shared profile (logoDataUrl),
  // not on the apartment record — fetch it so the sidebar can show it.
  const [logoState, setLogoState] = useState<{ forId: string; url: string | null }>({
    forId: '',
    url: null,
  })

  const reloadApartment = useCallback(() => {
    if (!id) return
    apartmentsApi
      .get(id)
      .then((a) => setAptState({ forId: id, apartment: a, notFound: false }))
      .catch(() => setAptState({ forId: id, apartment: null, notFound: true }))
  }, [id])

  useEffect(() => {
    reloadApartment()
  }, [reloadApartment])

  // Treat "state belongs to a different :id" as still-loading, so switching
  // apartments shows the loader instead of the previous building's data.
  const ready = aptState.forId === id
  const apartment = ready ? aptState.apartment : null
  const notFound = ready ? aptState.notFound : false
  const logoUrl = logoState.forId === id ? logoState.url : null
  // Logos for EVERY apartment, so the switcher dropdown can show each one's own
  // mark instead of falling back to initials for all the inactive rows.
  // Keyed off `list` (not ctx.apartments) because hooks must run before this
  // component's early returns, and ctx is only built after them.
  const logoByApt = useApartmentLogos(list)
  // Sidebar badges. Polled, because this work arrives from OUTSIDE the browser
  // (a tenant sends a slip over LINE) — nothing the owner does in this tab
  // would otherwise trigger a refetch.
  const pending = usePendingCounts(id)

  useEffect(() => {
    let alive = true
    apartmentsApi
      .list()
      .then((l) => {
        if (alive) setList(l)
      })
      .catch(() => {
        /* switcher just shows the current apartment */
      })
    return () => {
      alive = false
    }
  }, [])

  useEffect(() => {
    if (!id) return
    let alive = true
    apartmentProfileApi
      .fetch(id)
      .then((p) => {
        if (alive) setLogoState({ forId: id, url: p?.logoDataUrl || null })
      })
      .catch(() => {
        if (alive) setLogoState({ forId: id, url: null })
      })
    return () => {
      alive = false
    }
  }, [id])

  // A deleted / inaccessible apartment sends the owner back to the picker.
  useEffect(() => {
    if (notFound) navigate('/apartments', { replace: true })
  }, [notFound, navigate])

  if (!apartment && !notFound) return <PageLoader />
  if (!apartment) return null

  // Inside an apartment the relevant wallet is the OWNER's — that's what
  // bill creation + LINE sends are charged to, whoever acts. Co-owners and
  // managers therefore see the owner's balance (read-only), not their own.
  const isOwner = apartment.myRole === 'owner'
  const credits = apartment.ownerCredits ?? user.credits

  const ctx: ApartmentOutletCtx = {
    user,
    apartment,
    apartments: list.length ? list : [apartment],
    ownerCredits: credits,
    reloadApartment,
    reloadUser,
  }

  const section = navTitle(location.pathname, id)
  const roleLabel = apartmentRole.label(apartment.myRole)

  // Credit pill tone: red when empty (can't create bills), amber when low.
  const creditPill =
    credits <= 0
      ? 'bg-rose-50 text-rose-600'
      : credits < 10
        ? 'bg-amber-50 text-amber-700'
        : 'bg-emerald-50 text-emerald-700'
  const creditHint = isOwner
    ? credits <= 0
      ? `เครดิตหมด — เติมเครดิตก่อนออกบิล (ออกบิล 1 ห้องใช้ ${rates.billCharge} เครดิต)`
      : credits < 10
        ? `เครดิตใกล้หมด (เหลือ ${credits}) — ออกบิล 1 ห้องใช้ ${rates.billCharge} เครดิต`
        : `เครดิตคงเหลือ — ออกบิล 1 ห้องใช้ ${rates.billCharge} เครดิต (ออกบิลซ้ำเดือนเดิมไม่เสียเครดิต)`
    : credits <= 0
      ? 'เครดิตของเจ้าของหอหมด — บิลหักจากเครดิตของเจ้าของหอ กรุณาแจ้งเจ้าของหอให้เติมเครดิต'
      : `เครดิตของเจ้าของหอ (เหลือ ${credits.toLocaleString('th-TH')}) — บิลทุกใบหักจากเครดิตของเจ้าของหอ`

  function handleLogout() {
    logout()
    navigate('/login', { replace: true })
  }

  const userMenu = {
    items: [
      { key: 'name', label: user.fullName, disabled: true },
      { type: 'divider' as const },
      {
        key: 'apartments',
        label: 'หอพักทั้งหมด',
        onClick: () => navigate('/apartments'),
      },
      {
        key: 'dashboard',
        label: 'แดชบอร์ดรวม',
        onClick: () => navigate('/dashboard'),
      },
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

  return (
    <div className="min-h-screen bg-[var(--sbh-surface)]">
      {isDesktop && (
        <aside
          className="fixed inset-y-0 left-0 z-30"
          style={{ width: RAIL_W }}
        >
          <RailContent
            apartment={apartment}
            apartments={ctx.apartments}
            logoUrl={logoUrl}
            logoByApt={logoByApt}
            pending={pending}
          />
        </aside>
      )}

      {!isDesktop && (
        <Drawer
          open={drawerOpen}
          onClose={() => setDrawerOpen(false)}
          placement="left"
          width={272}
          closable={false}
          styles={{ body: { padding: 0 }, header: { display: 'none' } }}
        >
          <RailContent
            apartment={apartment}
            apartments={ctx.apartments}
            logoUrl={logoUrl}
            logoByApt={logoByApt}
            pending={pending}
            onNavigate={() => setDrawerOpen(false)}
          />
        </Drawer>
      )}

      <div style={{ marginLeft: isDesktop ? RAIL_W : 0 }}>
        <header className="sticky top-0 z-20 border-b border-slate-900/5 bg-white/85 backdrop-blur">
          <div className="flex items-center justify-between gap-3 px-4 py-3 sm:px-6">
            <div className="flex min-w-0 items-center gap-3">
              {!isDesktop && (
                <button
                  aria-label="เปิดเมนู"
                  onClick={() => setDrawerOpen(true)}
                  className="sbh-focus flex h-9 w-9 items-center justify-center rounded-lg border border-slate-200 text-slate-600"
                >
                  <MenuOutlined />
                </button>
              )}
              {isDesktop ? (
                <nav className="flex min-w-0 items-center gap-2 text-sm" aria-label="breadcrumb">
                  <Link to="/apartments" className="text-slate-400 hover:text-slate-600">
                    หอพักของฉัน
                  </Link>
                  <span className="text-slate-300">/</span>
                  <Link
                    to={`/apartments/${id}`}
                    className="max-w-[220px] truncate text-slate-500 hover:text-slate-700"
                  >
                    {apartment.name}
                  </Link>
                  <span className="text-slate-300">/</span>
                  <span className="font-display truncate font-medium text-slate-800">
                    {section}
                  </span>
                </nav>
              ) : (
                <ApartmentSwitcher
                  current={apartment}
                  apartments={ctx.apartments}
                  variant="bar"
                  logoUrl={logoUrl}
                  logoByApt={logoByApt}
                />
              )}
            </div>

            <div className="flex flex-shrink-0 items-center gap-2 sm:gap-3">
              {isOwner ? (
                <Tooltip title={`${creditHint} · แตะเพื่อเติมเครดิต`}>
                  <Link
                    to="/credits"
                    className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-sm font-medium transition-opacity hover:opacity-80 ${creditPill}`}
                  >
                    <ThunderboltOutlined />
                    <span className="tnum">{credits.toLocaleString('th-TH')}</span>
                    <PlusOutlined className="text-[10px] opacity-70" />
                  </Link>
                </Tooltip>
              ) : (
                <Tooltip title={creditHint}>
                  <span
                    className={`inline-flex cursor-default items-center gap-1.5 rounded-full px-3 py-1 text-sm font-medium ${creditPill}`}
                  >
                    <ThunderboltOutlined />
                    <span className="tnum">{credits.toLocaleString('th-TH')}</span>
                    <span className="text-[10px] opacity-70">เจ้าของหอ</span>
                  </span>
                </Tooltip>
              )}
              <Dropdown menu={userMenu} trigger={['click']} placement="bottomRight">
                <button className="sbh-focus flex items-center gap-2 rounded-full py-1 pl-1 pr-2 hover:bg-slate-100">
                  <span className="flex h-8 w-8 items-center justify-center rounded-full bg-[#1e5a8a] text-sm font-semibold text-white">
                    {user.fullName.trim().charAt(0) || 'U'}
                  </span>
                  <span className="hidden text-sm text-slate-600 md:inline">
                    {roleLabel || user.fullName}
                  </span>
                </button>
              </Dropdown>
            </div>
          </div>
        </header>

        <main className="sbh-content mx-auto w-full max-w-6xl px-4 py-6 sm:px-6 sm:py-8">
          {/* Scoped so a page crash keeps the shell (sidebar, switcher,
              nav) alive — only the content area shows the error. */}
          <ErrorBoundary area="apartment-page">
            <Outlet context={ctx} />
          </ErrorBoundary>
        </main>
      </div>
    </div>
  )
}
