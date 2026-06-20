import { Navigate, useParams } from 'react-router-dom'
import { ContentSections, FaqList } from '../components/marketing/ContentSections'
import { GoldButton } from '../components/marketing/GoldButton'
import { JsonLd } from '../components/marketing/JsonLd'
import { MarketingHeader } from '../components/marketing/MarketingHeader'
import { MarketingShell } from '../components/marketing/MarketingShell'
import { RelatedArticles } from '../components/marketing/RelatedArticles'
import { brandTitle, CONTENT_DATE, SITE_URL } from '../content/articles'
import { ARTICLES, getArticle } from '../content/seo'
import { useSeo } from '../lib/useSeo'

export function ArticlePage() {
  const { slug = '' } = useParams()
  const entry = getArticle(slug)
  useSeo({
    title: entry ? brandTitle(entry.content.title) : 'บทความ | สบายหอ',
    description: entry?.content.metaDescription ?? '',
    path: `/blog/${slug}`,
    ogTitle: entry?.content.h1,
  })

  if (!entry) return <Navigate to="/blog" replace />
  const c = entry.content
  const url = `${SITE_URL}/blog/${slug}`

  return (
    <MarketingShell>
      <JsonLd
        data={{
          '@context': 'https://schema.org',
          '@type': 'BlogPosting',
          headline: c.h1,
          description: c.metaDescription,
          image: `${SITE_URL}/og-cover.png`,
          inLanguage: 'th',
          datePublished: CONTENT_DATE,
          dateModified: CONTENT_DATE,
          author: { '@type': 'Organization', name: 'สบายหอ', url: SITE_URL + '/' },
          publisher: {
            '@type': 'Organization',
            name: 'สบายหอ',
            logo: { '@type': 'ImageObject', url: `${SITE_URL}/favicon-512.png` },
          },
          mainEntityOfPage: { '@type': 'WebPage', '@id': url },
        }}
      />
      <JsonLd
        data={{
          '@context': 'https://schema.org',
          '@type': 'BreadcrumbList',
          itemListElement: [
            { '@type': 'ListItem', position: 1, name: 'หน้าแรก', item: SITE_URL + '/' },
            { '@type': 'ListItem', position: 2, name: 'บทความ', item: SITE_URL + '/blog' },
            { '@type': 'ListItem', position: 3, name: c.h1, item: url },
          ],
        }}
      />
      {c.faq.length > 0 && (
        <JsonLd
          data={{
            '@context': 'https://schema.org',
            '@type': 'FAQPage',
            mainEntity: c.faq.map((f) => ({
              '@type': 'Question',
              name: f.q,
              acceptedAnswer: { '@type': 'Answer', text: f.a },
            })),
          }}
        />
      )}

      <MarketingHeader
        crumbs={[
          { to: '/', label: 'หน้าแรก' },
          { to: '/blog', label: 'บทความ' },
          { label: c.title },
        ]}
        eyebrow="บทความ"
        h1={c.h1}
        intro={c.intro}
      />

      <section className="bg-[#f6f4ee]">
        <div className="mx-auto max-w-3xl px-4 py-16 sm:px-6">
          <article>
            <ContentSections sections={c.sections} />

            <div className="lp-reveal mt-10 rounded-2xl border border-[#e7ddc9] border-l-[3px] border-l-[#e9b949] bg-white p-6">
              <div className="font-display text-sm font-semibold text-[#c2901f]">
                สรุป
              </div>
              <p className="mt-2 leading-relaxed text-[#0f172a]/80">
                {c.keyTakeaway}
              </p>
            </div>
          </article>

          {c.faq.length > 0 && (
            <div className="lp-reveal mt-14">
              <h2 className="font-display text-2xl font-bold text-[#0f172a]">
                คำถามที่พบบ่อย
              </h2>
              <div className="mt-6">
                <FaqList faq={c.faq} />
              </div>
            </div>
          )}

          <div className="lp-reveal mt-14 overflow-hidden rounded-3xl bg-gradient-to-br from-[#0a2540] to-[#1e5a8a] p-8 text-center text-white shadow-xl">
            <h2 className="font-display text-2xl font-bold">
              เริ่มจัดการหอพักให้สบายขึ้นวันนี้
            </h2>
            <p className="mx-auto mt-2 max-w-md text-[#cdd9e6]">
              สมัครฟรี รับ 500 เครดิต ออกบิลแรกได้ใน 5 นาที ไม่ต้องใช้บัตรเครดิต
            </p>
            <GoldButton to="/register" className="mt-6 px-7 py-3 text-base">
              เริ่มใช้ฟรี — รับ 500 เครดิต
            </GoldButton>
          </div>

          <RelatedArticles
            articles={ARTICLES.filter((a) => a.slug !== slug)}
            title="อ่านต่อ"
          />
        </div>
      </section>
    </MarketingShell>
  )
}
