import {
  CheckOutlined,
  DownOutlined,
  PlusOutlined,
  SwapOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons'
import { useState } from 'react'
import { Dropdown } from 'antd'
import { useNavigate } from 'react-router-dom'
import type { Apartment } from '../lib/apartments'

type Props = {
  current: Apartment | null | undefined
  apartments: Apartment[]
  /** 'rail' = navy card in the sidebar · 'bar' = compact pill for the mobile top bar. */
  variant?: 'rail' | 'bar'
  /** Uploaded logo for the CURRENT apartment. Falls back to an initials tile. */
  logoUrl?: string | null
  /** Logos for every apartment in the dropdown, keyed by id. Without this the
   *  list can only show the current apartment's logo, so every other row falls
   *  back to initials even when that apartment has one of its own. */
  logoByApt?: Record<string, string>
  /** Called after navigating — lets the mobile drawer close itself. */
  onNavigate?: () => void
}

function occupancyOf(a: Apartment) {
  const occupied = Math.max(0, a.totalRooms - a.availableRooms)
  const pct = a.totalRooms > 0 ? Math.round((occupied / a.totalRooms) * 100) : 0
  return { occupied, pct }
}

export function ApartmentSwitcher({
  current,
  apartments,
  variant = 'rail',
  logoUrl,
  logoByApt = {},
  onNavigate,
}: Props) {
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)

  const cur = current ?? null
  // Per-row logo: the map wins; logoUrl is the already-loaded current apartment,
  // kept as a fallback so its mark never flickers while the map fills in.
  const rowLogo = (id: string): string | null =>
    logoByApt[id] ?? (id === current?.id ? (logoUrl ?? null) : null)
  const curOcc = cur ? occupancyOf(cur) : null
  const initial = cur?.name?.trim().charAt(0) || '?'

  // The apartment's uploaded logo (from its bill template) when present,
  // otherwise an initials tile on the brand gold.
  function logoTile(big: boolean) {
    const sizeCls = big ? 'h-9 w-9' : 'h-6 w-6'
    const roundCls = big ? 'rounded-lg' : 'rounded-full'
    if (logoUrl) {
      return (
        <span
          className={`flex flex-shrink-0 items-center justify-center overflow-hidden bg-white ${sizeCls} ${roundCls}`}
        >
          <img src={logoUrl} alt="" className="h-full w-full object-contain" />
        </span>
      )
    }
    return (
      <span
        className={`font-display flex flex-shrink-0 items-center justify-center bg-[#e9b949] font-semibold text-[#0e3052] ${sizeCls} ${roundCls} ${big ? 'text-base' : 'text-xs'}`}
      >
        {initial}
      </span>
    )
  }

  function go(path: string) {
    setOpen(false)
    navigate(path)
    onNavigate?.()
  }

  const panel = (
    <div
      className="w-[264px] overflow-hidden rounded-xl border border-slate-200 bg-white shadow-lg"
      role="menu"
    >
      <div className="border-b border-slate-100 px-3 py-2 text-[11px] font-medium uppercase tracking-wide text-slate-400">
        สลับหอพัก
      </div>
      <div className="max-h-[280px] overflow-auto py-1">
        {apartments.length === 0 ? (
          <div className="px-3 py-3 text-sm text-slate-400">ยังไม่มีหอพัก</div>
        ) : (
          apartments.map((a) => {
            const { occupied, pct } = occupancyOf(a)
            const active = a.id === cur?.id
            return (
              <button
                key={a.id}
                onClick={() => go(`/apartments/${a.id}`)}
                className={[
                  'flex w-full items-center gap-2.5 px-3 py-2 text-left transition-colors',
                  active ? 'bg-sky-50' : 'hover:bg-slate-50',
                ].join(' ')}
                role="menuitem"
              >
                {rowLogo(a.id) ? (
                  <span className="flex h-8 w-8 flex-shrink-0 items-center justify-center overflow-hidden rounded-lg bg-white ring-1 ring-slate-200">
                    <img src={rowLogo(a.id)!} alt="" className="h-full w-full object-contain" />
                  </span>
                ) : (
                  <span
                    className={[
                      'flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-lg text-sm font-semibold',
                      active ? 'bg-[#1e5a8a] text-white' : 'bg-slate-100 text-slate-500',
                    ].join(' ')}
                  >
                    {a.name.trim().charAt(0) || '?'}
                  </span>
                )}
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium text-slate-800">
                    {a.name}
                  </span>
                  <span className="block text-[11px] text-slate-400">
                    เข้าพัก {occupied}/{a.totalRooms} ห้อง · {pct}%
                  </span>
                </span>
                {active && <CheckOutlined className="text-[#1e5a8a]" />}
              </button>
            )
          })
        )}
      </div>
      <div className="border-t border-slate-100 p-1">
        <button
          onClick={() => go('/apartments')}
          className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left text-sm text-slate-600 hover:bg-slate-50"
          role="menuitem"
        >
          <UnorderedListOutlined /> ดูหอพักทั้งหมด
        </button>
        <button
          onClick={() => go('/apartments?create=1')}
          className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left text-sm font-medium text-[#1e5a8a] hover:bg-sky-50"
          role="menuitem"
        >
          <PlusOutlined /> เพิ่มหอพัก
        </button>
      </div>
    </div>
  )

  if (variant === 'bar') {
    return (
      <Dropdown
        open={open}
        onOpenChange={setOpen}
        trigger={['click']}
        placement="bottomLeft"
        popupRender={() => panel}
      >
        <button className="sbh-focus flex max-w-[60vw] items-center gap-2 rounded-full border border-slate-200 bg-white py-1 pl-1 pr-3 text-left">
          {logoTile(false)}
          <span className="font-display truncate text-sm font-medium text-slate-800">
            {cur?.name ?? 'เลือกหอพัก'}
          </span>
          <DownOutlined className="text-[10px] text-slate-400" />
        </button>
      </Dropdown>
    )
  }

  return (
    <Dropdown
      open={open}
      onOpenChange={setOpen}
      trigger={['click']}
      placement="bottomLeft"
      popupRender={() => panel}
    >
      <button className="sbh-focus mx-2.5 block rounded-xl bg-white/[0.07] p-3 text-left transition-colors hover:bg-white/10">
        <div className="flex items-center gap-2.5">
          {logoTile(true)}
          <div className="min-w-0 flex-1">
            <div className="font-display truncate text-[15px] font-semibold leading-tight text-white">
              {cur?.name ?? 'เลือกหอพัก'}
            </div>
            <span className="mt-0.5 flex items-center gap-1 text-[11px] text-[#e9b949]">
              เปลี่ยนหอพัก <SwapOutlined className="text-[11px]" />
            </span>
          </div>
        </div>
        {curOcc && cur && (
          <>
            <div className="mt-2 h-[5px] overflow-hidden rounded-full bg-white/15">
              <div
                className="h-full rounded-full bg-[#e9b949]"
                style={{ width: `${curOcc.pct}%` }}
              />
            </div>
            <div className="mt-1.5 text-[11px] text-[#aebfd2]">
              เข้าพัก {curOcc.occupied}/{cur.totalRooms} ห้อง · {curOcc.pct}%
            </div>
          </>
        )}
      </button>
    </Dropdown>
  )
}
