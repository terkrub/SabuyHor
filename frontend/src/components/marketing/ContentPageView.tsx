import type { ReactNode } from 'react'
import { brandTitle, SITE_URL } from '../../content/articles'
import type { ArticleContent } from '../../content/seo'
import { useSeo } from '../../lib/useSeo'
import { ContentSections, FaqList } from './ContentSections'
import { GoldButton } from './GoldButton'
import { JsonLd } from './JsonLd'
import { MarketingHeader } from './MarketingHeader'
import { MarketingShell } from './MarketingShell'

/** Shared layout for standalone marketing content pages (Features, Pricing). */
export function ContentPageView({
  content,
  path,
  crumbLabel,
  eyebrow,
  afterSections,
  cta = { heading: 'พร้อมเริ่มใช้สบายหอแล้วหรือยัง?', sub: 'สมัครฟรี รับ 500 เครดิต ออกบิลแรกได้ใน 5 นาที' },
}: {
  content: ArticleContent
  path: string
  crumbLabel: string
  eyebrow?: string
  afterSections?: ReactNode
  cta?: { heading: string; sub: string }
}) {
  useSeo({
    title: brandTitle(content.title),
    description: content.metaDescription,
    path,
    ogTitle: content.h1,
  })

  return (
    <MarketingShell>
      <JsonLd
        data={{
          '@context': 'https://schema.org',
          '@type': 'BreadcrumbList',
          itemListElement: [
            { '@type': 'ListItem', position: 1, name: 'หน้าแรก', item: SITE_URL + '/' },
            { '@type': 'ListItem', position: 2, name: crumbLabel, item: SITE_URL + path },
          ],
        }}
      />
      {content.faq.length > 0 && (
        <JsonLd
          data={{
            '@context': 'https://schema.org',
            '@type': 'FAQPage',
            mainEntity: content.faq.map((f) => ({
              '@type': 'Question',
              name: f.q,
              acceptedAnswer: { '@type': 'Answer', text: f.a },
            })),
          }}
        />
      )}

      <MarketingHeader
        crumbs={[{ to: '/', label: 'หน้าแรก' }, { label: crumbLabel }]}
        eyebrow={eyebrow}
        h1={content.h1}
        intro={content.intro}
      />

      <section className="bg-[#f6f4ee]">
        <div className="mx-auto max-w-3xl px-4 py-16 sm:px-6">
          <ContentSections sections={content.sections} />

          {afterSections}

          {content.faq.length > 0 && (
            <div className="lp-reveal mt-14">
              <h2 className="font-display text-2xl font-bold text-[#0f172a]">
                คำถามที่พบบ่อย
              </h2>
              <div className="mt-6">
                <FaqList faq={content.faq} />
              </div>
            </div>
          )}

          <div className="lp-reveal mt-14 overflow-hidden rounded-3xl bg-gradient-to-br from-[#0a2540] to-[#1e5a8a] p-8 text-center text-white shadow-xl">
            <h2 className="font-display text-2xl font-bold">{cta.heading}</h2>
            <p className="mx-auto mt-2 max-w-md text-[#cdd9e6]">{cta.sub}</p>
            <GoldButton to="/register" className="mt-6 px-7 py-3 text-base">
              เริ่มใช้ฟรี — รับ 500 เครดิต
            </GoldButton>
          </div>
        </div>
      </section>
    </MarketingShell>
  )
}
