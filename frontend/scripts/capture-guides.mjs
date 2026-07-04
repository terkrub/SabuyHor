/**
 * Capture real app screenshots for the how-to guides (/blog/guide/*).
 *
 * Loads the running dev app in a headless browser, injects a logged-in session
 * (token + user from SBH_TOKEN / SBH_USER), visits each feature screen, and
 * writes JPEGs to public/screenshots/guides/<file>.jpg. Capabilities:
 *   - full-page shots, element-clipped cards, and opened modals/dropdowns/tabs
 *   - `crops`: multiple focused element-clips from one page load, so single-
 *     screen guides get a distinct image per step instead of one repeated shot
 *   - empty endpoints (slip-reviews, maintenance) are MOCKED via a fetch shim so
 *     those screens show realistic content instead of an empty state
 *   - tenant PII is masked before every shot (these pages are public + indexed)
 *
 * Run while `npm run dev` is up (dev server is IPv6-only here):
 *   SBH_BASE=http://localhost:5174 SBH_TOKEN=… SBH_USER='…' node scripts/capture-guides.mjs
 *   (optional SBH_ONLY=file1,file2 to re-shoot a subset)
 */
import { mkdir } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const OUT = path.resolve(__dirname, '../public/screenshots/guides')
const BASE = process.env.SBH_BASE || 'http://localhost:5174'
const TOKEN = process.env.SBH_TOKEN
const USER = process.env.SBH_USER
const A = process.env.SBH_APT || '69ee3bcef14603384aba94a0'

if (!TOKEN || !USER) {
  console.error('Missing SBH_TOKEN / SBH_USER env')
  process.exit(1)
}

const ls = (rest) => `/apartments/${A}/${rest}`

// ─── mock data for endpoints that are empty in this account ───────────────────
const NOW = '2026-06-22T09:13:00.000Z'
const MOCK_SLIPS = {
  items: [
    { id: 's1', apartmentId: A, roomId: 'r1', lineUserId: 'Umock1', status: 'verified_unmatched', amount: 3980, transRef: '015420062512', receiverName: 'น.ส. สบายใจ ใจดี (บัญชีหอ)', createdAt: NOW, hasImage: false, roomNumber: '101', tenantName: 'คุณสมชาย', pendingBills: [{ id: 'b1', billNumber: '202506-101', month: 6, year: 2026, grandTotal: 4080, status: 'unpaid', penaltyAmount: 100, expectedTotal: 4080 }] },
    { id: 's2', apartmentId: A, roomId: 'r2', lineUserId: 'Umock2', status: 'verified_wrong_receiver', amount: 4200, transRef: '015420062599', receiverName: 'นาย บัญชี ไม่ตรง', createdAt: '2026-06-22T08:40:00.000Z', hasImage: false, roomNumber: '203', tenantName: 'คุณสมหญิง', pendingBills: [{ id: 'b2', billNumber: '202506-203', month: 6, year: 2026, grandTotal: 4200, status: 'unpaid' }] },
  ],
}
const mq = (s) => ({ id: s.id, ownerId: 'o', apartmentId: A, roomId: s.roomId, roomNumber: s.roomNumber, tenantName: s.tenantName, lineUserId: 'Umock', source: 'line_ai', category: s.category, description: s.description, imageCount: s.imageCount, status: s.status, createdAt: s.createdAt, updatedAt: s.createdAt })
const MOCK_MAINT = {
  items: [
    mq({ id: 'm1', roomId: 'r1', roomNumber: '101', tenantName: 'คุณสมชาย', category: 'ประปา', description: 'ก๊อกน้ำในห้องน้ำรั่ว น้ำหยดตลอดเวลา', imageCount: 2, status: 'pending', createdAt: NOW }),
    mq({ id: 'm2', roomId: 'r3', roomNumber: '105', tenantName: 'คุณมานี', category: 'ไฟฟ้า', description: 'หลอดไฟหน้าห้องเสีย เปิดไม่ติด', imageCount: 1, status: 'in_progress', createdAt: '2026-06-21T15:10:00.000Z' }),
    mq({ id: 'm3', roomId: 'r4', roomNumber: '208', tenantName: 'คุณวิชัย', category: 'แอร์', description: 'แอร์ไม่เย็น มีน้ำหยดจากตัวเครื่อง', imageCount: 0, status: 'done', createdAt: '2026-06-20T11:00:00.000Z' }),
  ],
}
const mo = (s) => ({ id: s.id, ownerId: 'o', apartmentId: A, roomId: s.roomId, roomNumber: s.roomNumber, tenantName: s.tenantName, lineUserId: 'Umock', source: 'line_ai', requestedDate: s.requestedDate, reason: s.reason, status: s.status, createdAt: s.createdAt, updatedAt: s.createdAt })
const MOCK_MOVEOUT = {
  items: [
    mo({ id: 'mo1', roomId: 'r1', roomNumber: '104', tenantName: 'คุณสมชาย', requestedDate: '2026-06-30', reason: 'ย้ายกลับต่างจังหวัด', status: 'pending', createdAt: NOW }),
    mo({ id: 'mo2', roomId: 'r2', roomNumber: '210', tenantName: 'คุณสมหญิง', requestedDate: '2026-07-15', reason: 'หางานใหม่ได้', status: 'pending', createdAt: '2026-06-21T10:00:00.000Z' }),
  ],
}

// ─── shots ────────────────────────────────────────────────────────────────────
// `crops` produce extra files from the same page load (focused element-clips).
const SHOTS = [
  { file: 'apartments', url: '/apartments' },
  { file: 'overview', url: `/apartments/${A}` },
  { file: 'dashboard', url: '/dashboard' },
  { file: 'register', url: '/register' },
  {
    file: 'rooms', url: ls('rooms'),
    crops: [
      { file: 'rooms-summary', sel: '.ant-row' },
      { file: 'rooms-table', sel: '.ant-table-wrapper' },
    ],
  },
  {
    file: 'bill-template', url: ls('bill-template'),
    crops: [
      { file: 'bill-head', card: 'ข้อมูลหัวบิล' },
      { file: 'bill-items', card: 'รายการเรียกเก็บ' },
      { file: 'bill-bank', card: 'บัญชีรับเงิน' },
      { file: 'bill-due', card: 'กำหนดชำระ' },
    ],
  },
  {
    file: 'move-in', url: ls('move-in-template'),
    crops: [
      { file: 'movein-head', card: 'ข้อมูลหัวบิล' },
      { file: 'movein-items', card: 'รายการเรียกเก็บ' },
      { file: 'movein-deduct', card: 'หักออก' },
      { file: 'movein-pay', card: 'ข้อมูลการชำระเงิน' },
      { file: 'movein-note', card: 'หมายเหตุ' },
      { file: 'movein-preview', card: 'ตัวอย่างบิล' },
    ],
  },
  {
    file: 'reservation', url: ls('reservation-template'),
    crops: [
      { file: 'resv-head', card: 'ข้อมูลหัวเอกสาร' },
      { file: 'resv-items', card: 'รายการเรียกเก็บ' },
      { file: 'resv-pay', card: 'ข้อมูลการชำระเงิน' },
      { file: 'resv-note', card: 'หมายเหตุสำคัญ' },
      { file: 'resv-preview', card: 'ตัวอย่างใบจอง' },
    ],
  },
  {
    file: 'finance', url: ls('finance'),
    crops: [
      { file: 'finance-summary', cardIdx: 0 },
      { file: 'finance-period', sel: '.ant-segmented' },
      { file: 'finance-table', card: 'รายการ' },
    ],
  },
  {
    file: 'bills', url: ls('bills'),
    crops: [
      { file: 'bills-filter', sel: '.ant-segmented' },
      { file: 'bills-row', cardIdx: 1 },
    ],
  },
  {
    file: 'topup', url: '/credits',
    crops: [{ file: 'topup-history', card: 'ประวัติการเติมเครดิต' }],
  },
  // Package selected → PromptPay QR + slip-upload section appears inline.
  { file: 'topup-pay', url: '/credits', clickText: 'คุ้มสุด', waitAfter: 1300 },
  { file: 'line-settings', url: ls('line-settings') },
  { file: 'line-credentials', url: ls('line-settings'), card: 'Channel credentials' },
  { file: 'line-webhook', url: ls('line-settings'), card: 'Webhook URL' },
  { file: 'line-ai', url: ls('line-settings'), card: 'ผู้ช่วย AI ตอบข้อความผู้เช่า' },
  { file: 'line-enable', url: ls('line-settings'), card: 'เปิดใช้งานสำหรับหอพักนี้' },
  { file: 'line-test', url: ls('line-settings'), clickText: 'ทดสอบเชื่อมต่อ', waitAfter: 3000, card: 'ผลการทดสอบ' },
  {
    file: 'line-users', url: ls('line-users'),
    crops: [{ file: 'line-users-row', cardIdx: 0 }],
  },
  {
    file: 'slip-review', url: ls('slip-review'),
    crops: [
      { file: 'slip-filter', sel: '.ant-segmented' },
      { file: 'slip-card', cardH: { min: 90, max: 420, i: 0 } },
    ],
  },
  { file: 'slip-test', url: ls('slip-test') },
  { file: 'requests-moveout', url: ls('move-out-requests'), clickText: 'ย้ายออก', waitAfter: 1100 },
  { file: 'requests-maint', url: ls('move-out-requests'), clickText: 'แจ้งซ่อม', waitAfter: 1100 },
  { file: 'members', url: ls('members') },
  // Modals / dialogs + the "issue bill" tab.
  { file: 'apartment-modal', url: '/apartments', clicks: ['เพิ่มหอพัก'], modal: true },
  { file: 'room-modal', url: ls('rooms'), clicks: ['เพิ่มห้อง', 'เพิ่มห้องเดี่ยว'], modal: true },
  { file: 'room-bulk-modal', url: ls('rooms'), clicks: ['เพิ่มห้อง', 'เพิ่มหลายห้องพร้อมกัน'], modal: true },
  { file: 'member-modal', url: ls('members'), clicks: ['เพิ่มสมาชิก'], modal: true },
  { file: 'finance-add', url: ls('finance'), clicks: ['เพิ่มรายการ'], modal: true },
  { file: 'slip-approve', url: ls('slip-review'), clicks: ['อนุมัติ'], modal: true },
  { file: 'slip-reject', url: ls('slip-review'), clicks: ['ปฏิเสธ'], modal: true },
  // Per-room kebab (⋮) → "เชื่อม LINE" opens the 6-digit link-code modal (covers
  // line-users steps 2-4: add friend, generate code, tenant types code).
  { file: 'line-link-code', url: ls('rooms'), clicks: [{ sel: 'button[aria-label="ตัวเลือกเพิ่มเติม"]' }, 'เชื่อม LINE'], modal: true },
  { file: 'bill-create', url: ls('bill-template'), clickText: 'สร้างบิล', waitAfter: 1400 },
  // Post-create / send-LINE view (BillPrintView) — reached safely via the bills
  // page's "ส่ง LINE ค้างชำระ" button (renders the send preview; does NOT send).
  { file: 'bill-send-line', url: ls('bills'), clickText: 'ส่ง LINE ค้างชำระ', waitAfter: 1800 },

  // ── Lease contracts (สัญญาเช่า). Requires the scratch demo apartment seeded
  //    by lease-seed.sh (SBH_APT + a signed contract + a draft + SBH_SIGN_TOKEN).
  {
    file: 'lease-template', url: ls('lease-template'), waitAfter: 1200,
    crops: [
      { file: 'lease-head', card: 'ข้อมูลหัวสัญญา' },
      { file: 'lease-terms', card: 'เงื่อนไขสัญญา' },
      { file: 'lease-clauses', card: 'ข้อสัญญา' },
      { file: 'lease-reminder', card: 'แจ้งเตือนก่อนสัญญาหมดอายุ' },
      { file: 'lease-signature', card: 'ลายเซ็นผู้ให้เช่า' },
      { file: 'lease-preview', card: 'ตัวอย่างสัญญา' },
    ],
  },
  { file: 'lease-contracts', url: ls('lease-contracts'), waitAfter: 1200 },
  { file: 'lease-issue-modal', url: ls('lease-contracts'), clicks: ['ออกสัญญาใหม่'], modal: true },
  // Send-link modal (recipient picker) — the seeded draft/sent row's send button.
  { file: 'lease-send-modal', url: ls('lease-contracts'), clicks: ['ส่งซ้ำ'], waitAfter: 900, modal: true },
  // Detail drawer — the signed contract is seeded LAST so it's the first
  // (newest) row, making "ดู" land on it (shows the เซ็นแล้ว status).
  { file: 'lease-detail', url: ls('lease-contracts'), clicks: ['ดู'], waitAfter: 1200, modal: true },
  // Tenant-facing public signing page of the SENT contract (no auth): full doc
  // + a crop of the sign action card (signature pad + consent + confirm button).
  {
    file: 'lease-sign', url: '/sign/' + (process.env.SBH_SIGN_TOKEN || ''), waitAfter: 1500,
    crops: [{ file: 'lease-sign-card', sel: '.border-emerald-200' }],
  },
  // Public page of the SIGNED contract (green "signed" banner) → crop the
  // two-party signature block (clean, not inside a scroll container).
  {
    file: 'lease-signed', url: '/sign/' + (process.env.SBH_SIGNED_TOKEN || ''), waitAfter: 1500,
    crops: [{ file: 'lease-signed-block', sel: '.lease-signatures' }],
  },
]

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

async function sanitize(page) {
  await page.evaluate(() => {
    const style = document.createElement('style')
    style.textContent =
      'main .ant-avatar, main .ant-avatar img, main table img, main .ant-image img, main figure img,' +
      ' main img[alt*="QR"], main img[alt*="พร้อมเพย์"], main img[alt*="สลิป"] { filter: blur(10px) !important; }'
    document.head.appendChild(style)
    const NAMES = {
      Peter: 'คุณสมชาย', tes: 'คุณสมหญิง', ปีเตอร์: 'คุณสมชาย',
      'Mangkaled Pongpumpiched': 'เจ้าของหอ', Mangkaled: 'เจ้าของหอ',
      'มังคเลศ พงศ์ภูมิพิเชฐ': 'เจ้าของหอ', มังคเลศ: 'เจ้าของหอ',
    }
    const phone = /(?<!\d)0\d[-\s]?\d{3,4}[-\s]?\d{3,4}(?!\d)/g
    const email = /[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}/gi
    const lineId = /U[0-9a-f]{32}/g
    const acct = /\d{12,}/g // PromptPay / bank account ids
    const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
    const nodes = []
    while (walk.nextNode()) nodes.push(walk.currentNode)
    for (const n of nodes) {
      const t = n.nodeValue
      if (!t || !t.trim()) continue
      let nt = t.replace(phone, '08X-XXX-XXXX').replace(email, 'tenant@example.com').replace(lineId, 'U•••••••••••• (ซ่อน)').replace(acct, '•••• บัญชี (ซ่อน)')
      // Substring replace so names embedded in a sentence (e.g. the link-code
      // share text "สวัสดีคุณ Peter") are masked, not just whole-cell matches.
      for (const k of Object.keys(NAMES)) if (nt.includes(k)) nt = nt.split(k).join(NAMES[k])
      if (nt !== t) n.nodeValue = nt
    }
    // Pre-filled form inputs (e.g. the edit-room modal) carry PII in their
    // .value, which is NOT a text node — mask those too.
    const mask = (v) => {
      let s = v.replace(phone, '08X-XXX-XXXX').replace(email, 'tenant@example.com').replace(acct, '•••• บัญชี (ซ่อน)')
      for (const k of Object.keys(NAMES)) if (s.includes(k)) s = s.split(k).join(NAMES[k])
      return s
    }
    document.querySelectorAll('main input, main textarea, .ant-modal input, .ant-modal textarea, [role=dialog] input, [role=dialog] textarea').forEach((el) => {
      if (el.value) { const m = mask(el.value); if (m !== el.value) { el.value = m; el.setAttribute('value', m) } }
    })
  })
}

async function clickByText(page, text) {
  const handle = await page.evaluateHandle((t) => {
    const sel = 'button, a, [role=tab], [role=menuitem], .ant-tabs-tab, .ant-dropdown-menu-item, .ant-select-item-option'
    const visible = [...document.querySelectorAll(sel)].filter((e) => {
      const r = e.getBoundingClientRect()
      return r.width > 0 && r.height > 0 && e.offsetParent !== null
    })
    const matches = visible.filter((e) => e.textContent && e.textContent.includes(t))
    matches.sort((a, b) => a.textContent.length - b.textContent.length)
    return matches[0] || null
  }, text)
  const el = handle.asElement()
  if (el) await el.click().catch(() => {})
  await handle.dispose()
}

async function dialogHandle(page) {
  const handle = await page.evaluateHandle(() => {
    const els = [...document.querySelectorAll('.ant-modal, .ant-drawer-content, [role=dialog]')]
    return els.find((e) => { const r = e.getBoundingClientRect(); return r.width > 60 && r.height > 60 }) || null
  })
  return handle.asElement()
}

async function cardHandle(page, text) {
  const handle = await page.evaluateHandle((t) => {
    const cards = [...document.querySelectorAll('.ant-card')].filter((c) => c.textContent && c.textContent.includes(t))
    cards.sort((a, b) => a.textContent.length - b.textContent.length)
    return cards[0] || null
  }, text)
  return handle.asElement()
}

// Resolve a `crop` spec to an element handle.
async function cropHandle(page, by) {
  const handle = await page.evaluateHandle((by) => {
    const vis = (e) => { if (!e) return false; const r = e.getBoundingClientRect(); return r.width > 30 && r.height > 30 }
    if (by.sel) { const e = [...document.querySelectorAll(by.sel)].find(vis); return e || null }
    const cards = [...document.querySelectorAll('.ant-card')].filter(vis)
    if (by.card) { const c = cards.filter((e) => e.textContent.includes(by.card)).sort((a, b) => a.textContent.length - b.textContent.length); return c[0] || null }
    if (by.cardH) { const f = cards.filter((e) => { const h = e.getBoundingClientRect().height; return h >= by.cardH.min && h <= by.cardH.max }); return f[by.cardH.i || 0] || null }
    if (typeof by.cardIdx === 'number') return cards[by.cardIdx] || null
    return null
  }, by)
  return handle.asElement()
}

async function shotEl(el, dest) {
  await el.scrollIntoViewIfNeeded?.().catch(() => {})
  await sleep(200)
  await el.screenshot({ path: dest, type: 'jpeg', quality: 86 })
}

async function main() {
  await mkdir(OUT, { recursive: true })
  const puppeteer = (await import('puppeteer')).default
  const browser = await puppeteer.launch({
    headless: true,
    args: ['--no-sandbox', '--disable-setuid-sandbox'],
    defaultViewport: { width: 1240, height: 1000, deviceScaleFactor: 2 },
  })
  const page = await browser.newPage()

  // Seed session + mock empty endpoints (applies on every navigation).
  await page.evaluateOnNewDocument((tok, usr, slips, maint, moveout) => {
    try {
      localStorage.setItem('sabaihor.token', tok)
      localStorage.setItem('sabaihor.user', usr)
    } catch {}
    const json = (o) => new Response(JSON.stringify(o), { status: 200, headers: { 'Content-Type': 'application/json' } })
    const orig = window.fetch
    window.fetch = async (input, init) => {
      const url = typeof input === 'string' ? input : input.url
      if (url.includes('/slip-reviews') && !url.includes('/image') && !/\/(approve|reject)/.test(url)) return json(slips)
      if (url.includes('/maintenance-requests') && !/\/(images|status)/.test(url)) return json(maint)
      if (url.includes('/move-out-requests') && !/\/status/.test(url)) return json(moveout)
      return orig(input, init)
    }
  }, TOKEN, USER, MOCK_SLIPS, MOCK_MAINT, MOCK_MOVEOUT)

  const only = process.env.SBH_ONLY ? new Set(process.env.SBH_ONLY.split(',')) : null
  let ok = 0
  for (const s of SHOTS) {
    const wantMain = !only || only.has(s.file)
    const wantCrops = (s.crops || []).filter((c) => !only || only.has(c.file))
    if (!wantMain && wantCrops.length === 0) continue
    try {
      await page.goto(`${BASE}${s.url}`, { waitUntil: 'networkidle0', timeout: 45000 })
      await page.waitForSelector('main, .ant-card, form', { timeout: 15000 }).catch(() => {})
      await sleep(1300)
      const clicks = s.clicks || (s.clickText ? [s.clickText] : [])
      for (const c of clicks) {
        if (typeof c === 'string') await clickByText(page, c)
        else if (c.sel) await page.click(c.sel).catch(() => {})
        await sleep(s.modal ? 650 : s.waitAfter || 800)
      }
      if (s.modal) { await page.waitForSelector('.ant-modal, [role=dialog]', { timeout: 6000 }).catch(() => {}); await sleep(1200) }
      await sanitize(page)
      await sleep(150)

      if (wantMain) {
        const dest = path.join(OUT, `${s.file}.jpg`)
        if (s.modal) {
          const el = await dialogHandle(page)
          if (el) await el.screenshot({ path: dest, type: 'jpeg', quality: 86 })
          else { console.warn(`  ! dialog not found ${s.file}`); await page.screenshot({ path: dest, type: 'jpeg', quality: 82 }) }
        } else if (s.card) {
          const el = await cardHandle(page, s.card)
          if (el) await el.screenshot({ path: dest, type: 'jpeg', quality: 86 })
          else { console.warn(`  ! card not found ${s.file}`); await page.screenshot({ path: dest, type: 'jpeg', quality: 82 }) }
        } else {
          await page.evaluate(() => window.scrollTo(0, 0)); await sleep(150)
          await page.screenshot({ path: dest, type: 'jpeg', quality: 82 })
        }
        ok++
        console.log(`  ✓ ${s.file}.jpg`)
      }
      for (const c of wantCrops) {
        const el = await cropHandle(page, c)
        if (el) { await shotEl(el, path.join(OUT, `${c.file}.jpg`)); ok++; console.log(`    ✓ ${c.file}.jpg (crop)`) }
        else console.warn(`    ! crop not found ${c.file}`)
      }
    } catch (err) {
      console.warn(`  ✗ ${s.file}: ${err.message}`)
    }
  }

  await browser.close()
  console.log(`\nCaptured ${ok} images -> public/screenshots/guides/`)
}

main().catch((e) => { console.error(e); process.exit(1) })
