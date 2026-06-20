/**
 * Typed access to the generated SEO content (see seo.data.ts).
 * Articles, the Features/Pricing pages, and homepage enrichment blocks were
 * drafted + fact-checked against the real product by the content workflow.
 */
import { SEO_ENTRIES } from './seo.data'

export type FaqItem = { q: string; a: string }
export type ContentSection = { heading: string; body: string[]; bullets?: string[] }

export type ArticleContent = {
  title: string
  metaDescription: string
  h1: string
  intro: string
  sections: ContentSection[]
  faq: FaqItem[]
  keyTakeaway: string
}

export type HomeContent = {
  useCases: { audience: string; title: string; description: string }[]
  whyUs: { title: string; description: string }[]
  faq: FaqItem[]
}

type Entry =
  | { type: 'article'; slug: string; keyword: string; content: ArticleContent }
  | { type: 'page'; key: string; keyword: string; content: ArticleContent }
  | { type: 'home'; key: string; keyword: string; content: HomeContent }

const entries = SEO_ENTRIES as Entry[]

export type ArticleEntry = Extract<Entry, { type: 'article' }>

export const ARTICLES: ArticleEntry[] = entries.filter(
  (e): e is ArticleEntry => e.type === 'article',
)

export function getArticle(slug: string): ArticleEntry | undefined {
  return ARTICLES.find((a) => a.slug === slug)
}

function pageContent(key: string): ArticleContent {
  const e = entries.find((x) => x.type === 'page' && x.key === key)
  return (e as Extract<Entry, { type: 'page' }>).content
}

export const FEATURES_PAGE: ArticleContent = pageContent('features')
export const PRICING_PAGE: ArticleContent = pageContent('pricing')

export const HOME_ENRICH: HomeContent = (
  entries.find((x) => x.type === 'home') as Extract<Entry, { type: 'home' }>
).content
