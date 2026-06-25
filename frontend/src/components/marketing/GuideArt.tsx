/**
 * Annotated illustration kit for the how-to guides (/blog/guide/*).
 *
 * Everything here is hand-drawn SVG — no screenshots — so the diagrams stay
 * crisp at any size, theme to the brand palette, never leak test data, and are
 * maintained as data instead of binary images. One shared block renderer (the
 * little fields / buttons / toggles / cards you see inside a screen) is wrapped
 * in three "chromes": the SabaiHor app shell, the LINE Developers Console, and
 * the LINE Official Account Manager. Numbered gold badges (the same numbers as
 * the guide's steps) point at the element each step is about.
 */
import { useId, type ReactNode } from 'react'

// ─── palette ────────────────────────────────────────────────────────────────
const C = {
  navy: '#0a2540',
  navy2: '#11324f',
  blue: '#1e5a8a',
  gold: '#e9b949',
  gold2: '#c2901f',
  teal: '#0f766e',
  surface: '#f6f4ee',
  ink: '#0f172a',
  slate700: '#334155',
  slate500: '#64748b',
  slate400: '#94a3b8',
  slate300: '#cbd5e1',
  slate200: '#e2e8f0',
  slate100: '#f1f5f9',
  white: '#ffffff',
  green: '#06c755',
  green2: '#04a648',
  amber: '#d97706',
  amber50: '#fffbeb',
  blue50: '#eff6ff',
  emerald50: '#ecfdf5',
  rose: '#e11d48',
}

const GAP = 14
const RADIUS = 8

// ─── block model ──────────────────────────────────────────────────────────────
export type Block =
  | { k: 'field'; label: string; value?: string; masked?: boolean; mono?: boolean; badge?: number }
  | { k: 'btn'; label: string; variant?: 'primary' | 'ghost' | 'green' | 'gold'; align?: 'left' | 'right'; badge?: number }
  | { k: 'toggle'; label: string; sub?: string; on?: boolean; badge?: number }
  | { k: 'card'; title: string; lines?: number; accent?: boolean; badge?: number }
  | { k: 'tabs'; items: string[]; active: number; tone?: 'gold' | 'green'; badge?: number }
  | { k: 'note'; text: string; tone?: 'info' | 'warn' | 'ok' }
  | { k: 'kv'; title?: string; rows: [string, string][]; badge?: number }
  | { k: 'pills'; label?: string; items: string[]; badge?: number }
  | { k: 'grid'; cols: number; cells: { title: string; tag?: string; tagTone?: 'ok' | 'warn' | 'muted' }[]; badge?: number }
  | { k: 'gap'; h?: number }

// ─── small helpers ────────────────────────────────────────────────────────────
function badgeNode(n: number, x: number, cy: number) {
  return (
    <g key={`b${n}-${x}-${cy}`}>
      <circle cx={x} cy={cy} r={13} fill={C.gold} stroke={C.white} strokeWidth={2.5} />
      <circle cx={x} cy={cy} r={13} fill="none" stroke={C.gold2} strokeWidth={1} opacity={0.5} />
      <text x={x} y={cy + 4.5} textAnchor="middle" fontSize={13} fontWeight={800} fill={C.navy}>
        {n}
      </text>
    </g>
  )
}

function toneFill(tone?: string) {
  if (tone === 'warn') return { bg: C.amber50, bar: C.amber, dot: C.amber }
  if (tone === 'ok') return { bg: C.emerald50, bar: C.teal, dot: C.teal }
  return { bg: C.blue50, bar: C.blue, dot: C.blue }
}

// estimate a button width from its (Thai/latin) label length
function btnWidth(label: string) {
  return Math.max(78, Math.round(label.length * 8.4) + 34)
}

// ─── block renderer — returns the svg + the height it consumed ─────────────────
function renderBlock(b: Block, x: number, y: number, w: number, key: number): { node: ReactNode; h: number } {
  switch (b.k) {
    case 'gap':
      return { node: null, h: b.h ?? GAP }

    case 'field': {
      const h = 56
      const boxY = y + 18
      return {
        node: (
          <g key={key}>
            <text x={x} y={y + 11} fontSize={11} fontWeight={600} fill={C.slate500}>
              {b.label}
            </text>
            <rect x={x} y={boxY} width={w} height={34} rx={7} fill={C.white} stroke={C.slate300} />
            {b.value && (
              <text
                x={x + 12}
                y={boxY + 22}
                fontSize={13}
                fontFamily={b.mono ? 'ui-monospace, Menlo, monospace' : undefined}
                fill={b.value ? C.slate700 : C.slate400}
              >
                {b.masked ? '••••••••••••' + b.value.slice(-4) : b.value}
              </text>
            )}
            {b.badge && badgeNode(b.badge, x, boxY + 17)}
          </g>
        ),
        h,
      }
    }

    case 'btn': {
      const h = 44
      const bw = btnWidth(b.label)
      const bx = b.align === 'right' ? x + w - bw : x
      const fill =
        b.variant === 'ghost' ? C.white : b.variant === 'green' ? C.green : b.variant === 'gold' ? C.gold : C.blue
      const stroke = b.variant === 'ghost' ? C.slate300 : 'none'
      const txt = b.variant === 'ghost' ? C.slate700 : b.variant === 'gold' ? C.navy : C.white
      return {
        node: (
          <g key={key}>
            <rect x={bx} y={y + 4} width={bw} height={34} rx={8} fill={fill} stroke={stroke} />
            <text x={bx + bw / 2} y={y + 26} textAnchor="middle" fontSize={13} fontWeight={700} fill={txt}>
              {b.label}
            </text>
            {b.badge && badgeNode(b.badge, bx, y + 21)}
          </g>
        ),
        h,
      }
    }

    case 'toggle': {
      const h = b.sub ? 54 : 44
      const cy = y + (b.sub ? 18 : 20)
      const on = b.on
      const tw = 42
      const tx = x + w - tw
      return {
        node: (
          <g key={key}>
            <text x={x} y={y + 16} fontSize={13} fontWeight={600} fill={C.slate700}>
              {b.label}
            </text>
            {b.sub && (
              <text x={x} y={y + 34} fontSize={10.5} fill={C.slate400}>
                {b.sub}
              </text>
            )}
            <rect x={tx} y={cy - 11} width={tw} height={22} rx={11} fill={on ? C.teal : C.slate300} />
            <circle cx={on ? tx + tw - 11 : tx + 11} cy={cy} r={8} fill={C.white} />
            {b.badge && badgeNode(b.badge, x - 0, cy)}
          </g>
        ),
        h,
      }
    }

    case 'card': {
      const lines = b.lines ?? 2
      const h = 30 + lines * 13 + 14
      return {
        node: (
          <g key={key}>
            <rect x={x} y={y} width={w} height={h - 6} rx={RADIUS} fill={C.white} stroke={C.slate200} />
            {b.accent && <rect x={x} y={y} width={3.5} height={h - 6} rx={2} fill={C.gold} />}
            <text x={x + 16} y={y + 22} fontSize={12.5} fontWeight={700} fill={C.ink}>
              {b.title}
            </text>
            {Array.from({ length: lines }).map((_, i) => (
              <rect
                key={i}
                x={x + 16}
                y={y + 34 + i * 13}
                width={i === lines - 1 ? (w - 32) * 0.55 : w - 32}
                height={6}
                rx={3}
                fill={C.slate100}
              />
            ))}
            {b.badge && badgeNode(b.badge, x, y + (h - 6) / 2)}
          </g>
        ),
        h,
      }
    }

    case 'tabs': {
      const h = 40
      const tone = b.tone === 'green' ? C.green : C.gold2
      let tx = x
      const nodes = b.items.map((t, i) => {
        const tw = Math.round(t.length * 7.4) + 22
        const active = i === b.active
        const el = (
          <g key={i}>
            <text x={tx + tw / 2} y={y + 18} textAnchor="middle" fontSize={12} fontWeight={active ? 700 : 500} fill={active ? tone : C.slate400}>
              {t}
            </text>
            {active && <rect x={tx + 6} y={y + 28} width={tw - 12} height={3} rx={2} fill={tone} />}
          </g>
        )
        tx += tw
        return el
      })
      return {
        node: (
          <g key={key}>
            <line x1={x} y1={y + 31} x2={x + w} y2={y + 31} stroke={C.slate200} />
            {nodes}
            {b.badge && badgeNode(b.badge, x + (() => { let p = x; for (let i = 0; i < b.active; i++) p += Math.round(b.items[i].length * 7.4) + 22; return p - x })(), y + 15)}
          </g>
        ),
        h,
      }
    }

    case 'note': {
      const t = toneFill(b.tone)
      const h = 42
      return {
        node: (
          <g key={key}>
            <rect x={x} y={y} width={w} height={h - 6} rx={RADIUS} fill={t.bg} />
            <rect x={x} y={y} width={3.5} height={h - 6} rx={2} fill={t.bar} />
            <circle cx={x + 18} cy={y + (h - 6) / 2} r={5} fill={t.dot} />
            <text x={x + 32} y={y + (h - 6) / 2 + 4} fontSize={11.5} fill={C.slate700}>
              {b.text}
            </text>
          </g>
        ),
        h,
      }
    }

    case 'kv': {
      const h = (b.title ? 36 : 12) + b.rows.length * 22 + 8
      let yy = y + (b.title ? 42 : 18)
      return {
        node: (
          <g key={key}>
            <rect x={x} y={y} width={w} height={h - 6} rx={RADIUS} fill={C.white} stroke={C.slate200} />
            {b.title && (
              <text x={x + 16} y={y + 20} fontSize={12.5} fontWeight={700} fill={C.ink}>
                {b.title}
              </text>
            )}
            {b.rows.map(([k, v], i) => {
              const row = (
                <g key={i}>
                  <text x={x + 16} y={yy} fontSize={11.5} fill={C.slate500}>
                    {k}
                  </text>
                  <text x={x + w - 16} y={yy} textAnchor="end" fontSize={11.5} fontWeight={600} fill={C.slate700}>
                    {v}
                  </text>
                </g>
              )
              yy += 22
              return row
            })}
            {b.badge && badgeNode(b.badge, x, y + (h - 6) / 2)}
          </g>
        ),
        h,
      }
    }

    case 'pills': {
      const h = b.label ? 50 : 36
      let px = x
      const py = y + (b.label ? 26 : 8)
      return {
        node: (
          <g key={key}>
            {b.label && (
              <text x={x} y={y + 12} fontSize={11} fontWeight={600} fill={C.slate500}>
                {b.label}
              </text>
            )}
            {b.items.map((p, i) => {
              const pw = Math.round(p.length * 7) + 20
              const el = (
                <g key={i}>
                  <rect x={px} y={py} width={pw} height={22} rx={11} fill={C.blue50} stroke="#bfdbfe" />
                  <text x={px + pw / 2} y={py + 15} textAnchor="middle" fontSize={11} fill={C.blue}>
                    {p}
                  </text>
                </g>
              )
              px += pw + 8
              return el
            })}
            {b.badge && badgeNode(b.badge, x, py + 11)}
          </g>
        ),
        h,
      }
    }

    case 'grid': {
      const cols = b.cols
      const rows = Math.ceil(b.cells.length / cols)
      const cgap = 10
      const cw = (w - cgap * (cols - 1)) / cols
      const ch = 50
      const h = rows * (ch + cgap)
      const toneColor = (t?: string) => (t === 'ok' ? C.teal : t === 'warn' ? C.amber : C.slate400)
      return {
        node: (
          <g key={key}>
            {b.cells.map((cell, i) => {
              const cx = x + (i % cols) * (cw + cgap)
              const cyy = y + Math.floor(i / cols) * (ch + cgap)
              return (
                <g key={i}>
                  <rect x={cx} y={cyy} width={cw} height={ch} rx={7} fill={C.white} stroke={C.slate200} />
                  <text x={cx + 12} y={cyy + 22} fontSize={12.5} fontWeight={700} fill={C.ink}>
                    {cell.title}
                  </text>
                  {cell.tag && (
                    <>
                      <circle cx={cx + 14} cy={cyy + 36} r={3} fill={toneColor(cell.tagTone)} />
                      <text x={cx + 22} y={cyy + 39} fontSize={10} fill={C.slate500}>
                        {cell.tag}
                      </text>
                    </>
                  )}
                </g>
              )
            })}
            {b.badge && badgeNode(b.badge, x, y + ch / 2)}
          </g>
        ),
        h,
      }
    }
  }
}

function renderBlocks(blocks: Block[], x: number, top: number, w: number) {
  let y = top
  const nodes: ReactNode[] = []
  blocks.forEach((b, i) => {
    const { node, h } = renderBlock(b, x, y, w, i)
    if (node) nodes.push(node)
    y += h
    if (b.k !== 'gap') y += GAP
  })
  return { nodes, bottom: y }
}

// ─── the SabaiHor app menu (matches the real sidebar) ─────────────────────────
const MENU: { label: string; group?: string }[] = [
  { label: 'ภาพรวม' },
  { label: 'ห้องพัก', group: 'ดำเนินงาน' },
  { label: 'การเงิน' },
  { label: 'ประวัติบิล' },
  { label: 'บิลรายเดือน', group: 'เอกสาร' },
  { label: 'ใบจอง' },
  { label: 'บิลแรกเข้า' },
  { label: 'ตั้งค่า LINE', group: 'LINE และผู้เช่า' },
  { label: 'ผู้ใช้ LINE' },
  { label: 'ตรวจสอบสลิป' },
  { label: 'ทดสอบสลิป' },
  { label: 'คำขอผู้เช่า' },
  { label: 'สมาชิก' },
]

function sidebar(activeLabel?: string, navBadge?: number) {
  const SBW = 178
  const nodes: ReactNode[] = []
  let y = 56
  let badgeY = 0
  // brand / switcher box
  nodes.push(
    <g key="brand">
      <rect x={14} y={14} width={SBW - 28} height={30} rx={8} fill="rgba(255,255,255,0.08)" />
      <circle cx={30} cy={29} r={8} fill={C.gold} />
      <rect x={44} y={24} width={64} height={6} rx={3} fill="rgba(255,255,255,0.55)" />
      <rect x={44} y={34} width={40} height={4} rx={2} fill="rgba(255,255,255,0.25)" />
    </g>,
  )
  MENU.forEach((m, i) => {
    if (m.group) {
      nodes.push(
        <text key={`g${i}`} x={20} y={y + 11} fontSize={8.5} fontWeight={700} letterSpacing={0.5} fill="rgba(255,255,255,0.38)">
          {m.group.toUpperCase()}
        </text>,
      )
      y += 18
    }
    const active = m.label === activeLabel
    if (active) badgeY = y + 13
    nodes.push(
      <g key={`m${i}`}>
        {active && <rect x={10} y={y} width={SBW - 20} height={26} rx={7} fill="rgba(255,255,255,0.12)" />}
        {active && <rect x={10} y={y + 4} width={3} height={18} rx={2} fill={C.gold} />}
        <circle cx={24} cy={y + 13} r={3} fill={active ? C.gold : 'rgba(255,255,255,0.4)'} />
        <text x={36} y={y + 17} fontSize={11.5} fontWeight={active ? 700 : 500} fill={active ? C.white : 'rgba(255,255,255,0.62)'}>
          {m.label}
        </text>
      </g>,
    )
    y += 28
  })
  const bottom = y + 12
  return { SBW, nodes, bottom, badge: navBadge && badgeY ? badgeNode(navBadge, SBW - 12, badgeY) : null }
}

// ─── chrome wrappers ──────────────────────────────────────────────────────────
type AppScreenProps = { title: string; activeLabel?: string; navBadge?: number; blocks: Block[]; credit?: string }

function AppScreen({ title, activeLabel, navBadge, blocks, credit = '500' }: AppScreenProps) {
  const gid = useId()
  const W = 824
  const sb = sidebar(activeLabel, navBadge)
  const topH = 46
  const contentX = sb.SBW + 28
  const contentW = W - contentX - 28
  const { nodes, bottom } = renderBlocks(blocks, contentX, topH + 44, contentW)
  const H = Math.max(sb.bottom, bottom) + 8
  return (
    <svg viewBox={`0 0 ${W} ${H}`} xmlns="http://www.w3.org/2000/svg" role="img" width="100%">
      <defs>
        <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor={C.navy} />
          <stop offset="1" stopColor={C.navy2} />
        </linearGradient>
      </defs>
      <rect x={0.5} y={0.5} width={W - 1} height={H - 1} rx={14} fill={C.surface} stroke={C.slate200} />
      {/* sidebar (corner rounding handled by the Figure wrapper's overflow-hidden) */}
      <rect x={0} y={0} width={sb.SBW} height={H} fill={C.navy} />
      <rect x={0} y={0} width={sb.SBW} height={H} fill={`url(#${gid})`} />
      {sb.nodes}
      {/* top bar */}
      <rect x={sb.SBW} y={0.5} width={W - sb.SBW - 1} height={topH} fill={C.white} />
      <line x1={sb.SBW} y1={topH} x2={W} y2={topH} stroke={C.slate200} />
      <text x={contentX} y={topH / 2 + 4} fontSize={12} fill={C.slate400}>
        หอพักของฉัน <tspan fill={C.slate300}>/</tspan> <tspan fill={C.slate500}>หอพักสบายใจ</tspan>
      </text>
      <g>
        <rect x={W - 120} y={topH / 2 - 13} width={66} height={24} rx={12} fill={C.emerald50} />
        <text x={W - 87} y={topH / 2 + 4} textAnchor="middle" fontSize={11} fontWeight={600} fill={C.teal}>
          ⚡ {credit}
        </text>
        <circle cx={W - 40} cy={topH / 2} r={11} fill={C.blue} />
        <text x={W - 40} y={topH / 2 + 4} textAnchor="middle" fontSize={11} fontWeight={700} fill={C.white}>
          ก
        </text>
      </g>
      {/* content title */}
      <text x={contentX} y={topH + 26} fontSize={17} fontWeight={800} fill={C.ink}>
        {title}
      </text>
      {nodes}
      {sb.badge}
    </svg>
  )
}

type ConsoleProps = {
  channel: string
  tabs?: string[]
  activeTab?: number
  blocks: Block[]
  variant?: 'dev' | 'oa'
}

function ConsoleScreen({ channel, tabs, activeTab = 0, blocks, variant = 'dev' }: ConsoleProps) {
  const W = 760
  const headH = 44
  const tabH = tabs ? 38 : 0
  const contentX = 28
  const contentW = W - 56
  const { bottom, nodes } = renderBlocks(blocks, contentX, headH + tabH + 28, contentW)
  const H = bottom + 10
  const headerLabel = variant === 'oa' ? 'LINE Official Account Manager' : 'LINE Developers'
  return (
    <svg viewBox={`0 0 ${W} ${H}`} xmlns="http://www.w3.org/2000/svg" role="img" width="100%">
      <rect x={0.5} y={0.5} width={W - 1} height={H - 1} rx={14} fill={C.white} stroke={C.slate200} />
      {/* header (corner rounding handled by the Figure wrapper's overflow-hidden) */}
      <rect x={0} y={0} width={W} height={headH} fill={variant === 'oa' ? C.green : '#1b2733'} />
      <circle cx={26} cy={headH / 2} r={9} fill={variant === 'oa' ? C.white : C.green} />
      <text x={26} y={headH / 2 + 4} textAnchor="middle" fontSize={11} fontWeight={800} fill={variant === 'oa' ? C.green : C.white}>
        L
      </text>
      <text x={44} y={headH / 2 + 4.5} fontSize={13} fontWeight={700} fill={C.white}>
        {headerLabel}
      </text>
      <rect x={W - 150} y={headH / 2 - 11} width={126} height={22} rx={11} fill="rgba(255,255,255,0.16)" />
      <text x={W - 87} y={headH / 2 + 4} textAnchor="middle" fontSize={11} fill={C.white}>
        {channel}
      </text>
      {/* tabs */}
      {tabs && (
        <>
          <line x1={0} y1={headH + tabH} x2={W} y2={headH + tabH} stroke={C.slate200} />
          {(() => {
            let tx = contentX
            return tabs.map((t, i) => {
              const tw = Math.round(t.length * 7.2) + 26
              const active = i === activeTab
              const el = (
                <g key={i}>
                  <text x={tx + tw / 2} y={headH + 25} textAnchor="middle" fontSize={12} fontWeight={active ? 700 : 500} fill={active ? '#1b2733' : C.slate400}>
                    {t}
                  </text>
                  {active && <rect x={tx + 8} y={headH + tabH - 3} width={tw - 16} height={3} rx={2} fill={C.green} />}
                </g>
              )
              tx += tw
              return el
            })
          })()}
        </>
      )}
      {nodes}
    </svg>
  )
}

// ─── figure wrapper ───────────────────────────────────────────────────────────
function Figure({ children, caption }: { children: ReactNode; caption?: string }) {
  return (
    <figure className="lp-reveal my-7 overflow-hidden rounded-2xl border border-[#e7ddc9] bg-gradient-to-b from-white to-[#fbfaf6] p-3 shadow-sm sm:p-4">
      <div className="overflow-hidden rounded-xl">{children}</div>
      {caption && (
        <figcaption className="mt-2.5 px-1 text-center text-[13px] leading-snug text-[#0f172a]/55">
          {caption}
        </figcaption>
      )}
    </figure>
  )
}

// ─── the registry: id -> illustration ─────────────────────────────────────────
// Guides reference these by id from their step `art` fields.
const ART: Record<string, { el: ReactNode; caption: string }> = {
  // ── flagship: LINE setup walkthrough ──
  'line-create-channel': {
    caption: 'LINE Developers Console — สร้าง Provider แล้วเพิ่ม Channel แบบ "Messaging API"',
    el: (
      <ConsoleScreen
        channel="สร้างใหม่"
        tabs={['Providers', 'Create channel']}
        activeTab={1}
        blocks={[
          { k: 'field', label: 'Channel type', value: 'Messaging API', badge: 1 },
          { k: 'field', label: 'Channel name', value: 'หอพักสบายใจ' },
          { k: 'field', label: 'Channel description', value: 'ระบบส่งบิล/แจ้งเตือนผู้เช่า' },
          { k: 'note', text: 'เลือกประเภท "Messaging API" เท่านั้น แล้วกด Create', tone: 'info' },
          { k: 'btn', label: 'Create', variant: 'green', align: 'right', badge: 2 },
        ]}
      />
    ),
  },
  'line-channel-secret': {
    caption: 'แท็บ "Basic settings" — คัดลอก Channel secret',
    el: (
      <ConsoleScreen
        channel="หอพักสบายใจ"
        tabs={['Basic settings', 'Messaging API', 'LIFF', 'Security']}
        activeTab={0}
        blocks={[
          { k: 'kv', title: 'Channel information', rows: [['Channel ID', '20012xxxxx'], ['Channel name', 'หอพักสบายใจ']] },
          { k: 'field', label: 'Channel secret', value: '••••••••••••••••', mono: true, badge: 1 },
          { k: 'note', text: 'กดไอคอนคัดลอก แล้วนำไปวางในช่อง "Channel Secret" ของสบายหอ', tone: 'ok' },
        ]}
      />
    ),
  },
  'line-access-token': {
    caption: 'แท็บ "Messaging API" — กด Issue เพื่อสร้าง Channel access token',
    el: (
      <ConsoleScreen
        channel="หอพักสบายใจ"
        tabs={['Basic settings', 'Messaging API', 'LIFF', 'Security']}
        activeTab={1}
        blocks={[
          { k: 'field', label: 'Bot basic ID', value: '@m-house', mono: true },
          { k: 'field', label: 'Channel access token (long-lived)', value: '••••••••••••••••••••••••', mono: true, badge: 1 },
          { k: 'btn', label: 'Issue', variant: 'green', align: 'right', badge: 2 },
          { k: 'note', text: 'คัดลอก token ทั้งสตริง นำไปวางในช่อง "Channel Access Token" ของสบายหอ', tone: 'ok' },
        ]}
      />
    ),
  },
  'line-paste-credentials': {
    caption: 'หน้า "ตั้งค่า LINE" ของสบายหอ — วาง Token และ Secret ที่คัดลอกมา',
    el: (
      <AppScreen
        title="ตั้งค่า LINE Official Account"
        activeLabel="ตั้งค่า LINE"
        blocks={[
          { k: 'card', title: '🔑 Channel credentials', lines: 0 },
          { k: 'field', label: 'Channel Access Token', value: '••••••••••••••••••••••••', masked: true, mono: true, badge: 1 },
          { k: 'field', label: 'Channel Secret', value: '••••••••••••••••', masked: true, mono: true, badge: 2 },
          { k: 'btn', label: 'บันทึก', variant: 'primary', align: 'right', badge: 3 },
        ]}
      />
    ),
  },
  'line-webhook': {
    caption: 'คัดลอก "Webhook URL" จากสบายหอ ไปวางใน LINE Console แล้วเปิด "Use webhook"',
    el: (
      <AppScreen
        title="ตั้งค่า LINE Official Account"
        activeLabel="ตั้งค่า LINE"
        blocks={[
          { k: 'card', title: '🌐 Webhook URL', lines: 0 },
          { k: 'field', label: 'วาง URL นี้ใน LINE Developers Console', value: 'https://sabaihor.com/api/line/webhook/…', mono: true, badge: 1 },
          { k: 'btn', label: 'คัดลอก', variant: 'ghost', align: 'right', badge: 2 },
          { k: 'toggle', label: 'Use webhook (ในหน้า LINE Console)', sub: 'เปิดสวิตช์นี้หลังวาง URL', on: true, badge: 3 },
        ]}
      />
    ),
  },
  'line-autoreply': {
    caption: 'LINE Official Account Manager — ปิด "การตอบกลับอัตโนมัติ" ไม่ให้รบกวนระบบ',
    el: (
      <ConsoleScreen
        variant="oa"
        channel="หอพักสบายใจ"
        tabs={['การตอบกลับ', 'ผู้ติดตาม', 'สถิติ']}
        activeTab={0}
        blocks={[
          { k: 'toggle', label: 'การตอบกลับอัตโนมัติ (Auto-reply)', sub: 'ต้องปิด — ไม่งั้นจะตอบชนกับระบบสบายหอ', on: false, badge: 1 },
          { k: 'toggle', label: 'ข้อความทักทายเพื่อนใหม่ (Greeting)', sub: 'เปิดหรือปิดก็ได้', on: true },
          { k: 'note', text: 'เปิด "แชท" (Chat) เพื่อให้ระบบรับ-ส่งข้อความกับผู้เช่าได้', tone: 'warn' },
        ]}
      />
    ),
  },
  'line-test': {
    caption: 'กด "ทดสอบเชื่อมต่อ" — ถ้าขึ้นชื่อบอท แปลว่าเชื่อมต่อสำเร็จ',
    el: (
      <AppScreen
        title="ตั้งค่า LINE Official Account"
        activeLabel="ตั้งค่า LINE"
        blocks={[
          { k: 'toggle', label: 'เปิดใช้งานสำหรับหอพักนี้', sub: 'เมื่อปิด ระบบจะไม่ส่งบิลทาง LINE', on: true, badge: 1 },
          { k: 'btn', label: 'ทดสอบเชื่อมต่อ', variant: 'ghost', align: 'right', badge: 2 },
          { k: 'kv', title: '✅ ผลการทดสอบ', rows: [['Display Name', 'หอพักสบายใจ'], ['Basic ID', '@m-house'], ['Chat Mode', 'bot'] ] },
        ]}
      />
    ),
  },

  // ── per-feature screen heroes ──
  'getting-started': {
    caption: 'หน้า "หอพักทั้งหมด" — กด "+ เพิ่มหอพัก" เพื่อสร้างหอแรกของคุณ',
    el: (
      <AppScreen
        title="หอพักของฉัน"
        activeLabel="ภาพรวม"
        credit="500"
        blocks={[
          { k: 'btn', label: '+ เพิ่มหอพัก', variant: 'primary', align: 'right', badge: 1 },
          { k: 'grid', cols: 2, badge: 2, cells: [
            { title: 'หอพักสบายใจ', tag: '12 ห้อง · 9 มีผู้เช่า', tagTone: 'ok' },
            { title: '+ สร้างหอใหม่', tag: 'เริ่มต้นที่นี่', tagTone: 'muted' },
          ] },
          { k: 'note', text: 'สมัครฟรีได้รับ 500 เครดิต ออกบิลแรกได้ทันที', tone: 'ok' },
        ]}
      />
    ),
  },
  'manage-rooms': {
    caption: 'หน้า "ห้องพัก" — เพิ่มห้อง ตั้งค่าเช่า/ค่าน้ำค่าไฟ และผูกข้อมูลผู้เช่า',
    el: (
      <AppScreen
        title="ห้องพัก"
        activeLabel="ห้องพัก"
        blocks={[
          { k: 'btn', label: '+ เพิ่มห้อง', variant: 'primary', align: 'right', badge: 1 },
          { k: 'grid', cols: 3, badge: 2, cells: [
            { title: 'M101', tag: 'มีผู้เช่า', tagTone: 'ok' },
            { title: 'M102', tag: 'มีผู้เช่า', tagTone: 'ok' },
            { title: 'M103', tag: 'ว่าง', tagTone: 'warn' },
            { title: 'M104', tag: 'มีผู้เช่า', tagTone: 'ok' },
            { title: 'M105', tag: 'ว่าง', tagTone: 'warn' },
            { title: 'M106', tag: 'มีผู้เช่า', tagTone: 'ok' },
          ] },
        ]}
      />
    ),
  },
  'monthly-bill': {
    caption: 'หน้า "บิลรายเดือน" — จดเลขมิเตอร์น้ำ-ไฟ ระบบคำนวณให้ แล้วออกบิลทั้งหอ',
    el: (
      <AppScreen
        title="ออกบิลรายเดือน"
        activeLabel="บิลรายเดือน"
        blocks={[
          { k: 'tabs', items: ['ตั้งค่าหน้าตาบิล', 'จดมิเตอร์ & ออกบิล'], active: 1, tone: 'gold' },
          { k: 'kv', title: 'ห้อง M105 · รอบเดือนนี้', badge: 1, rows: [['เลขมิเตอร์ไฟ (ครั้งก่อน → ล่าสุด)', '1,240 → 1,388'], ['เลขมิเตอร์น้ำ (ครั้งก่อน → ล่าสุด)', '305 → 312'], ['ค่าเช่า', '3,500 บาท']] },
          { k: 'note', text: 'ออกบิล 1 ห้อง = หัก 1 เครดิต · ออกซ้ำเดือนเดิมไม่เสียเครดิต', tone: 'info' },
          { k: 'btn', label: 'ออกบิลทั้งหมด', variant: 'primary', align: 'right', badge: 2 },
        ]}
      />
    ),
  },
  'move-in-bill': {
    caption: 'หน้า "บิลแรกเข้า" — รวมค่าแรกเข้า เงินประกัน และค่าเช่าเดือนแรก',
    el: (
      <AppScreen
        title="บิลแรกเข้า"
        activeLabel="บิลแรกเข้า"
        blocks={[
          { k: 'field', label: 'ห้อง', value: 'M108 — คุณสมหญิง (ผู้เช่าใหม่)', badge: 1 },
          { k: 'kv', title: 'รายการเรียกเก็บ', badge: 2, rows: [['เงินประกัน', '7,000 บาท'], ['ค่าเช่าเดือนแรก', '3,500 บาท'], ['ค่าแรกเข้า/ทำสัญญา', '500 บาท']] },
          { k: 'btn', label: 'สร้างบิลแรกเข้า', variant: 'primary', align: 'right', badge: 3 },
        ]}
      />
    ),
  },
  reservation: {
    caption: 'หน้า "ใบจอง" — ออกใบจอง/ใบมัดจำให้ผู้ที่จองห้องไว้',
    el: (
      <AppScreen
        title="ใบจองห้องพัก"
        activeLabel="ใบจอง"
        blocks={[
          { k: 'field', label: 'ห้องที่จอง', value: 'M203', badge: 1 },
          { k: 'field', label: 'ชื่อผู้จอง', value: 'คุณวิชัย' },
          { k: 'field', label: 'เงินมัดจำการจอง', value: '2,000 บาท', badge: 2 },
          { k: 'btn', label: 'สร้างใบจอง', variant: 'primary', align: 'right', badge: 3 },
        ]}
      />
    ),
  },
  'finance-reports': {
    caption: 'หน้า "การเงิน" — สรุปรายรับ ยอดที่จ่ายแล้ว และยอดค้างชำระแต่ละเดือน',
    el: (
      <AppScreen
        title="การเงิน"
        activeLabel="การเงิน"
        blocks={[
          { k: 'kv', title: 'สรุปเดือนนี้', badge: 1, rows: [['ออกบิลแล้ว', '12 ใบ · 48,200 บาท'], ['ชำระแล้ว', '9 ใบ · 36,500 บาท'], ['ค้างชำระ', '3 ใบ · 11,700 บาท']] },
          { k: 'card', title: 'กราฟรายรับย้อนหลัง', lines: 3, badge: 2 },
        ]}
      />
    ),
  },
  'bill-history': {
    caption: 'หน้า "ประวัติบิล" — ดูบิลทุกใบ สถานะชำระ และส่งซ้ำได้',
    el: (
      <AppScreen
        title="ประวัติบิล"
        activeLabel="ประวัติบิล"
        blocks={[
          { k: 'pills', label: 'กรองตามสถานะ', items: ['ทั้งหมด', 'ชำระแล้ว', 'ค้างชำระ'], badge: 1 },
          { k: 'grid', cols: 1, badge: 2, cells: [
            { title: 'M101 · มิ.ย. · 3,980 บาท', tag: 'ชำระแล้ว', tagTone: 'ok' },
            { title: 'M103 · มิ.ย. · 4,120 บาท', tag: 'ค้างชำระ', tagTone: 'warn' },
          ] },
        ]}
      />
    ),
  },
  'add-credits': {
    caption: 'หน้า "เติมเครดิต" — เลือกแพ็กเกจ โอนเงิน แล้วอัปโหลดสลิป',
    el: (
      <AppScreen
        title="เติมเครดิต"
        activeLabel="ภาพรวม"
        credit="8"
        blocks={[
          { k: 'pills', label: 'เลือกแพ็กเกจเครดิต', items: ['100', '500', '1,000'], badge: 1 },
          { k: 'card', title: 'สแกน QR พร้อมเพย์เพื่อโอน', lines: 1, badge: 2 },
          { k: 'btn', label: 'อัปโหลดสลิปการโอน', variant: 'primary', align: 'right', badge: 3 },
          { k: 'note', text: 'ออกบิล 1 ห้อง = 1 เครดิต · ส่งบิลทาง LINE มีค่าเครดิตเพิ่ม', tone: 'info' },
        ]}
      />
    ),
  },
  'line-users': {
    caption: 'หน้า "ผู้ใช้ LINE" — จับคู่ผู้เช่าที่เพิ่มเพื่อนแล้วเข้ากับห้องของเขา',
    el: (
      <AppScreen
        title="ผู้ใช้ LINE ของหอพัก"
        activeLabel="ผู้ใช้ LINE"
        blocks={[
          { k: 'grid', cols: 1, badge: 1, cells: [
            { title: 'คุณสมชาย (LINE) → ห้อง M101', tag: 'เชื่อมแล้ว', tagTone: 'ok' },
            { title: 'คุณนภา (LINE) → ยังไม่ผูกห้อง', tag: 'รอจับคู่', tagTone: 'warn' },
          ] },
          { k: 'btn', label: 'ผูกกับห้อง', variant: 'primary', align: 'right', badge: 2 },
        ]}
      />
    ),
  },
  'ai-assistant': {
    caption: 'หน้า "ตั้งค่า LINE" — เปิดสวิตช์ "ผู้ช่วย AI ตอบข้อความผู้เช่า"',
    el: (
      <AppScreen
        title="ตั้งค่า LINE Official Account"
        activeLabel="ตั้งค่า LINE"
        blocks={[
          { k: 'toggle', label: '🤖 ผู้ช่วย AI ตอบข้อความผู้เช่า (เบต้า)', sub: 'ผู้เช่าพิมพ์ถามบิล/แจ้งย้ายออก/แจ้งซ่อม แล้ว AI ตอบให้', on: true, badge: 1 },
          { k: 'note', text: 'ผู้เช่าต้องเชื่อม LINE กับห้องแล้ว AI จึงตอบข้อมูลห้องของเขาได้', tone: 'info' },
          { k: 'btn', label: 'บันทึก', variant: 'primary', align: 'right', badge: 2 },
        ]}
      />
    ),
  },
  'slip-verification': {
    caption: 'หน้า "ตรวจสอบสลิป" — ระบบอ่านสลิปอัตโนมัติ คุณแค่กดยืนยัน',
    el: (
      <AppScreen
        title="ตรวจสอบสลิป"
        activeLabel="ตรวจสอบสลิป"
        blocks={[
          { k: 'kv', title: 'สลิปจากคุณสมชาย · ห้อง M101', badge: 1, rows: [['ยอดในสลิป', '3,980 บาท'], ['ตรงกับบิล', 'ตรง ✓'], ['บัญชีผู้รับ', 'ตรงกับของหอ ✓']] },
          { k: 'btn', label: 'ยืนยันการชำระ', variant: 'primary', align: 'right', badge: 2 },
          { k: 'note', text: 'หน้า "ทดสอบสลิป" ใช้ลองอ่านสลิปได้โดยไม่กระทบบิลจริง', tone: 'info' },
        ]}
      />
    ),
  },
  'tenant-requests': {
    caption: 'หน้า "คำขอผู้เช่า" — รวมคำขอย้ายออกและแจ้งซ่อมที่ส่งผ่าน LINE',
    el: (
      <AppScreen
        title="คำขอผู้เช่า"
        activeLabel="คำขอผู้เช่า"
        blocks={[
          { k: 'tabs', items: ['ขอย้ายออก', 'แจ้งซ่อม'], active: 0, tone: 'gold', badge: 1 },
          { k: 'grid', cols: 1, badge: 2, cells: [
            { title: 'M104 · ขอย้ายออก 30 มิ.ย.', tag: 'รอตรวจสอบ', tagTone: 'warn' },
            { title: 'M101 · แจ้งซ่อม: ก๊อกน้ำรั่ว (มีรูป)', tag: 'ใหม่', tagTone: 'warn' },
          ] },
        ]}
      />
    ),
  },
  'team-members': {
    caption: 'หน้า "สมาชิก" — เชิญเจ้าของร่วม/ผู้จัดการ และกำหนดสิทธิ์',
    el: (
      <AppScreen
        title="สมาชิกของหอพัก"
        activeLabel="สมาชิก"
        blocks={[
          { k: 'grid', cols: 1, badge: 1, cells: [
            { title: 'คุณปีเตอร์ (คุณ)', tag: 'เจ้าของ', tagTone: 'ok' },
            { title: 'คุณมานี', tag: 'ผู้จัดการ', tagTone: 'muted' },
          ] },
          { k: 'btn', label: '+ เชิญสมาชิก', variant: 'primary', align: 'right', badge: 2 },
        ]}
      />
    ),
  },
}

export function GuideArt({ id }: { id: string }) {
  const a = ART[id]
  if (!a) return null
  return <Figure caption={a.caption}>{a.el}</Figure>
}

/** True when an illustration exists for this id (so the page can skip blanks). */
export function hasGuideArt(id?: string): id is string {
  return !!id && id in ART
}
