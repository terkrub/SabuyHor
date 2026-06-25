import { GuideCards } from '../components/marketing/GuideCards'
import { JsonLd } from '../components/marketing/JsonLd'
import { MarketingHeader } from '../components/marketing/MarketingHeader'
import { MarketingShell } from '../components/marketing/MarketingShell'
import { RelatedArticles } from '../components/marketing/RelatedArticles'
import { SITE_URL } from '../content/articles'
import { GUIDE_CATEGORIES, guidesByCategory, GUIDES } from '../content/guides'
import { ARTICLES } from '../content/seo'
import { useSeo } from '../lib/useSeo'

export function BlogIndexPage() {
  useSeo({
    title: 'บทความและคู่มือจัดการหอพัก | สบายหอ',
    description:
      'รวมบทความและคู่มือจัดการหอพัก ออกบิลเก็บค่าเช่า ส่งบิลผ่าน LINE และตรวจสลิปอัตโนมัติ สำหรับเจ้าของหอพักและผู้จัดการอพาร์ทเม้นท์',
    path: '/blog',
  })

  return (
    <MarketingShell>
      <JsonLd
        data={{
          '@context': 'https://schema.org',
          '@type': 'BreadcrumbList',
          itemListElement: [
            { '@type': 'ListItem', position: 1, name: 'หน้าแรก', item: SITE_URL + '/' },
            { '@type': 'ListItem', position: 2, name: 'บทความ', item: SITE_URL + '/blog' },
          ],
        }}
      />
      <JsonLd
        data={{
          '@context': 'https://schema.org',
          '@type': 'ItemList',
          itemListElement: [
            ...GUIDES.map((g, i) => ({
              '@type': 'ListItem' as const,
              position: i + 1,
              url: `${SITE_URL}/blog/guide/${g.slug}`,
              name: g.content.h1,
            })),
            ...ARTICLES.map((a, i) => ({
              '@type': 'ListItem' as const,
              position: GUIDES.length + i + 1,
              url: `${SITE_URL}/blog/${a.slug}`,
              name: a.content.h1,
            })),
          ],
        }}
      />

      <MarketingHeader
        crumbs={[
          { to: '/', label: 'หน้าแรก' },
          { label: 'บทความ' },
        ]}
        eyebrow="คู่มือ & บทความ"
        h1="คู่มือการใช้งานและบทความจัดการหอพัก"
        intro="คู่มือใช้งานสบายหอแบบทีละขั้นตอนทุกฟีเจอร์ พร้อมภาพประกอบ ตั้งแต่ออกบิล เชื่อม LINE ตรวจสลิป ไปจนถึงบทความเคล็ดลับจัดการหอพัก — เขียนสำหรับเจ้าของหอและผู้จัดการโดยเฉพาะ"
      />

      <section className="bg-[#f6f4ee]">
        <div className="mx-auto max-w-5xl px-4 py-16 sm:px-6">
          {/* How-to guides, grouped by category */}
          <div className="lp-reveal">
            <h2 className="font-display text-2xl font-bold text-[#0f172a]">
              คู่มือการใช้งาน (ทีละขั้นตอน)
            </h2>
            <p className="mt-2 max-w-2xl text-[#0f172a]/65">
              เลือกฟีเจอร์ที่อยากเรียนรู้ แต่ละคู่มือมีขั้นตอนชัดเจนพร้อมภาพประกอบ
            </p>
          </div>
          <div className="mt-8 space-y-12">
            {GUIDE_CATEGORIES.map((cat) => {
              const items = guidesByCategory(cat.key)
              if (items.length === 0) return null
              return (
                <div key={cat.key}>
                  <div className="lp-reveal mb-5 flex flex-wrap items-baseline gap-x-3 gap-y-1">
                    <h3 className="font-display text-lg font-bold text-[#0a2540]">
                      {cat.label}
                    </h3>
                    <span className="text-sm text-[#0f172a]/50">{cat.desc}</span>
                  </div>
                  <GuideCards guides={items} />
                </div>
              )
            })}
          </div>

          {/* Marketing articles */}
          <div className="mt-16 border-t border-[#e7ddc9] pt-14">
            <RelatedArticles articles={ARTICLES} title="บทความและเคล็ดลับ" />
          </div>
        </div>
      </section>
    </MarketingShell>
  )
}
