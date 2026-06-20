import { JsonLd } from '../components/marketing/JsonLd'
import { MarketingHeader } from '../components/marketing/MarketingHeader'
import { MarketingShell } from '../components/marketing/MarketingShell'
import { RelatedArticles } from '../components/marketing/RelatedArticles'
import { SITE_URL } from '../content/articles'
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
          itemListElement: ARTICLES.map((a, i) => ({
            '@type': 'ListItem',
            position: i + 1,
            url: `${SITE_URL}/blog/${a.slug}`,
            name: a.content.h1,
          })),
        }}
      />

      <MarketingHeader
        crumbs={[
          { to: '/', label: 'หน้าแรก' },
          { label: 'บทความ' },
        ]}
        eyebrow="บทความ & คู่มือ"
        h1="บทความและคู่มือจัดการหอพัก"
        intro="รวมเคล็ดลับและวิธีจัดการหอพักให้เป็นระบบ ตั้งแต่ออกบิล เก็บค่าเช่า ส่งบิลผ่าน LINE ไปจนถึงตรวจสลิปอัตโนมัติ — เขียนสำหรับเจ้าของหอและผู้จัดการโดยเฉพาะ"
      />

      <section className="bg-[#f6f4ee]">
        <div className="mx-auto max-w-5xl px-4 py-16 sm:px-6">
          <RelatedArticles articles={ARTICLES} />
        </div>
      </section>
    </MarketingShell>
  )
}
