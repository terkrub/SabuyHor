/**
 * Post-build prerender (SEO).
 *
 * After `vite build`, this loads the *real* built app in a headless browser,
 * waits for it to fully render, and writes that rendered HTML back over
 * dist/index.html. Crawlers and "view source" then get the complete static
 * landing page (hero, headings, FAQ, structured data) instead of an empty
 * <div id="root">. The SPA bundle is untouched and still boots on top.
 *
 * Why a browser snapshot (not SSR/SSG):
 *   - No app refactor: renders the actual client app, so no StaticRouter and
 *     no "window is not defined" SSR-safety requirements.
 *   - No FOUC: the captured <head> already contains AntD's runtime-injected
 *     styles plus the Tailwind CSS <link>, so the static page is fully styled.
 *
 * Safe by design: if a browser can't launch (e.g. CI without Chromium), it
 * logs a warning and exits 0 — the normal SPA build is kept, deploy never breaks.
 */
import http from 'node:http'
import { readFile, writeFile, mkdir } from 'node:fs/promises'
import { existsSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const DIST = path.resolve(__dirname, '../dist')

// Public routes to prerender (the SEO surface). Each is written to
// dist/<route>/index.html so static hosts serve the prerendered HTML directly.
// How-to guide slugs (must mirror content/guides.ts). Keep in sync with the
// sitemap. Prerendered to dist/blog/guide/<slug>/index.html.
const GUIDE_SLUGS = [
  'line-setup',
  'getting-started',
  'add-credits',
  'manage-rooms',
  'finance-reports',
  'bill-history',
  'monthly-bill',
  'move-in-bill',
  'reservation',
  'line-users',
  'ai-assistant',
  'slip-verification',
  'tenant-requests',
  'team-members',
  'lease-contracts',
]

const ROUTES = [
  '/',
  '/features',
  '/pricing',
  '/blog',
  '/blog/manage-dormitory',
  '/blog/choose-dormitory-software',
  '/blog/send-rent-bill-line',
  ...GUIDE_SLUGS.map((s) => `/blog/guide/${s}`),
]

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript',
  '.mjs': 'text/javascript',
  '.css': 'text/css',
  '.json': 'application/json',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.svg': 'image/svg+xml',
  '.webmanifest': 'application/manifest+json',
  '.xml': 'application/xml',
  '.txt': 'text/plain',
  '.woff': 'font/woff',
  '.woff2': 'font/woff2',
  '.ico': 'image/x-icon',
}

function startStaticServer() {
  const server = http.createServer(async (req, res) => {
    try {
      const urlPath = decodeURIComponent((req.url || '/').split('?')[0])
      let filePath = path.join(DIST, urlPath)
      // SPA fallback: anything without a real file extension serves index.html
      if (urlPath === '/' || !path.extname(filePath) || !existsSync(filePath)) {
        filePath = path.join(DIST, 'index.html')
      }
      const data = await readFile(filePath)
      res.setHeader(
        'Content-Type',
        MIME[path.extname(filePath)] || 'application/octet-stream',
      )
      res.end(data)
    } catch {
      res.statusCode = 404
      res.end('not found')
    }
  })
  return new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => resolve(server))
  })
}

async function main() {
  if (!existsSync(path.join(DIST, 'index.html'))) {
    console.warn('[prerender] dist/index.html missing — run the build first. Skipping.')
    return
  }

  const server = await startStaticServer()
  const { port } = server.address()
  const base = `http://127.0.0.1:${port}`

  let puppeteer
  try {
    puppeteer = (await import('puppeteer')).default
  } catch {
    console.warn('[prerender] puppeteer not installed — keeping SPA build (no prerender).')
    server.close()
    return
  }

  let browser
  try {
    browser = await puppeteer.launch({
      headless: true,
      args: ['--no-sandbox', '--disable-setuid-sandbox'],
    })
  } catch (err) {
    console.warn(
      '[prerender] could not launch a browser — keeping SPA build (no prerender):',
      err.message,
    )
    server.close()
    return
  }

  try {
    for (const route of ROUTES) {
      const page = await browser.newPage()
      await page.goto(`${base}${route}`, {
        waitUntil: 'networkidle0',
        timeout: 45000,
      })
      // Wait for the landing shell, then let fonts/styles settle.
      await page.waitForSelector('#lp-nav', { timeout: 20000 }).catch(() => {})
      await new Promise((r) => setTimeout(r, 700))

      let html = await page.content()
      if (!/^\s*<!doctype/i.test(html)) html = '<!doctype html>\n' + html

      const outPath =
        route === '/'
          ? path.join(DIST, 'index.html')
          : path.join(DIST, route.replace(/^\//, ''), 'index.html')
      await mkdir(path.dirname(outPath), { recursive: true })
      await writeFile(outPath, html, 'utf8')
      console.log(
        `[prerender] ${route} -> ${path.relative(DIST, outPath)} (${html.length.toLocaleString()} bytes)`,
      )
      await page.close()
    }
  } finally {
    await browser.close()
    server.close()
  }
}

main().catch((err) => {
  // Never fail the build because of prerender — keep the SPA output.
  console.warn('[prerender] skipped due to error (SPA build kept):', err?.message || err)
  process.exit(0)
})
