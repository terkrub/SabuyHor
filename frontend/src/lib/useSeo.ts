import { useEffect } from 'react'
import { SITE_URL } from '../content/articles'

function setMetaContent(selector: string, value: string) {
  const el = document.head.querySelector(selector)
  if (el) el.setAttribute('content', value)
}

/**
 * Per-page SEO: updates the single <title>, description, canonical, and OG/
 * Twitter tags that already live in index.html (so there are never duplicate
 * tags). The prerender snapshot runs after effects, so the static HTML for each
 * route carries its own title/description/canonical.
 */
export function useSeo(opts: {
  title: string
  description: string
  /** Path with leading slash, e.g. "/pricing" or "/blog/manage-dormitory". */
  path: string
  ogTitle?: string
}) {
  const { title, description, path, ogTitle } = opts
  useEffect(() => {
    const url = SITE_URL + path
    document.title = title
    setMetaContent('meta[name="description"]', description)
    const canonical = document.head.querySelector('link[rel="canonical"]')
    if (canonical) canonical.setAttribute('href', url)
    setMetaContent('meta[property="og:title"]', ogTitle ?? title)
    setMetaContent('meta[property="og:description"]', description)
    setMetaContent('meta[property="og:url"]', url)
    setMetaContent('meta[name="twitter:title"]', ogTitle ?? title)
    setMetaContent('meta[name="twitter:description"]', description)
  }, [title, description, path, ogTitle])
}
