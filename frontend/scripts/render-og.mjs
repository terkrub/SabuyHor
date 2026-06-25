// Regenerates public/og-cover.png by overlaying a clean WHITE logo tile over
// the gray one in the existing cover. Everything else in the image stays
// pixel-identical — we only repaint the brand mark so it matches the live nav
// (solid white tile, not a translucent gray one) on the dark social card.
//
// Run:  node scripts/render-og.mjs
// Tweak the tile box without editing code:  OG_X=44 OG_Y=32 OG_S=72 node scripts/render-og.mjs
import puppeteer from 'puppeteer'
import { readFileSync, writeFileSync, existsSync, copyFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import path from 'node:path'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const pub = path.join(__dirname, '..', 'public')
const dest = path.join(pub, 'og-cover.png')
// Always render from the ORIGINAL gray cover so re-runs are idempotent.
const orig = '/tmp/sbh-og-cover.orig.png'
if (!existsSync(orig)) copyFileSync(dest, orig)

const bg = `data:image/png;base64,${readFileSync(orig).toString('base64')}`
// The real brand mark (blue building + green check) — the SAME asset the live
// nav/footer use. NOT favicon.svg (that's a different, purple-lightning mark).
const markPath = path.join(__dirname, '..', 'src', 'img', 'SabaiHorMark.png')
const logo = `data:image/png;base64,${readFileSync(markPath).toString('base64')}`

// Logo-tile box in the 1200x630 cover (CSS px), measured against the original
// gray squircle (~x90 y42 ~92px r26). Sized a hair larger so the white tile
// fully covers the old gray one with no fringe. Override via env while aligning.
const X = +(process.env.OG_X ?? 89)
const Y = +(process.env.OG_Y ?? 41)
const S = +(process.env.OG_S ?? 95)
const R = +(process.env.OG_R ?? 26) // corner radius (squircle, matches original)
const PAD = +(process.env.OG_PAD ?? 16) // mark padding inside the tile

const html = `<!doctype html><html><head><meta charset="utf-8"><style>
  *{margin:0;padding:0;box-sizing:border-box}
  #c{position:relative;width:1200px;height:630px;overflow:hidden}
  #c img.bg{position:absolute;inset:0;width:1200px;height:630px;display:block}
  #tile{position:absolute;left:${X}px;top:${Y}px;width:${S}px;height:${S}px;
    background:#ffffff;border-radius:${R}px;
    box-shadow:0 4px 14px rgba(2,12,26,.35);
    display:flex;align-items:center;justify-content:center}
  #tile img{width:${S - PAD * 2}px;height:${S - PAD * 2}px;display:block}
</style></head><body>
  <div id="c">
    <img class="bg" src="${bg}"/>
    <div id="tile"><img src="${logo}"/></div>
  </div>
</body></html>`

const browser = await puppeteer.launch({ headless: 'new', args: ['--no-sandbox'] })
const page = await browser.newPage()
// deviceScaleFactor 1 keeps the 1200x630 background image at native resolution.
await page.setViewport({ width: 1200, height: 630, deviceScaleFactor: 1 })
await page.setContent(html, { waitUntil: 'networkidle0' })
const el = await page.$('#c')
await el.screenshot({ path: dest, type: 'png' })
await browser.close()
console.log(`✓ wrote ${dest}  (tile box x=${X} y=${Y} s=${S} r=${R} pad=${PAD})`)
