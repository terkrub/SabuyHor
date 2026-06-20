/**
 * Article routing/nav metadata — hand-authored and stable, so the nav, footer,
 * blog index, routing, sitemap, and prerender list can all reference the article
 * set without depending on the (generated) article bodies in `seo.ts`.
 */
/** Canonical site origin (no trailing slash) — used for canonical + OG URLs. */
export const SITE_URL = 'https://sabaihor.com'

/** Publish/modified date stamped into Article structured data. */
export const CONTENT_DATE = '2026-06-21'

/** Append the brand to a page title, unless it already ends with it. */
export function brandTitle(title: string): string {
  const t = title.trim()
  return t.endsWith('สบายหอ') ? t : `${t} | สบายหอ`
}

export type ArticleMeta = {
  slug: string
  /** Short label for nav/footer/related links. */
  navTitle: string
}

export const ARTICLE_META: ArticleMeta[] = [
  { slug: 'manage-dormitory', navTitle: 'วิธีจัดการหอพักให้เป็นระบบ' },
  { slug: 'choose-dormitory-software', navTitle: 'เลือกโปรแกรมจัดการหอพัก' },
  { slug: 'send-rent-bill-line', navTitle: 'ส่งบิลผ่าน LINE + ตรวจสลิป' },
]
