import { Navigate, useParams } from 'react-router-dom'
import { FaqList } from '../components/marketing/ContentSections'
import { GoldButton } from '../components/marketing/GoldButton'
import { GuideArt, hasGuideArt } from '../components/marketing/GuideArt'
import { GuideCards } from '../components/marketing/GuideCards'
import { GuideShot } from '../components/marketing/GuideShot'
import { JsonLd } from '../components/marketing/JsonLd'
import { MarketingHeader } from '../components/marketing/MarketingHeader'
import { MarketingShell } from '../components/marketing/MarketingShell'
import { brandTitle, CONTENT_DATE, SITE_URL } from '../content/articles'
import { getGuide, GUIDES, type GuideNote } from '../content/guides'
import { useSeo } from '../lib/useSeo'

const NOTE_STYLE: Record<GuideNote['kind'], { label: string; box: string; chip: string }> = {
  tip: { label: 'เคล็ดลับ', box: 'border-[#0f766e]/30 bg-emerald-50/60', chip: 'bg-[#0f766e]' },
  warn: { label: 'ข้อควรระวัง', box: 'border-amber-300 bg-amber-50/70', chip: 'bg-amber-500' },
  info: { label: 'หมายเหตุ', box: 'border-[#1e5a8a]/25 bg-blue-50/60', chip: 'bg-[#1e5a8a]' },
}

function StepNote({ note }: { note: GuideNote }) {
  const s = NOTE_STYLE[note.kind]
  return (
    <div className={`mt-3 rounded-xl border border-l-[3px] ${s.box} px-4 py-3`}>
      <span className={`mr-2 inline-block rounded-full px-2 py-0.5 text-[11px] font-semibold text-white ${s.chip}`}>
        {s.label}
      </span>
      <span className="text-[15px] leading-relaxed text-[#0f172a]/80">{note.text}</span>
    </div>
  )
}

export function GuidePage() {
  const { slug = '' } = useParams()
  const guide = getGuide(slug)
  useSeo({
    title: guide ? brandTitle(guide.content.title) : 'คู่มือการใช้งาน | สบายหอ',
    description: guide?.content.metaDescription ?? '',
    path: `/blog/guide/${slug}`,
    ogTitle: guide?.content.h1,
  })

  if (!guide) return <Navigate to="/blog" replace />
  const c = guide.content
  const url = `${SITE_URL}/blog/guide/${slug}`
  const related = GUIDES.filter((g) => g.slug !== slug && g.category === guide.category)

  return (
    <MarketingShell>
      <JsonLd
        data={{
          '@context': 'https://schema.org',
          '@type': 'HowTo',
          name: c.h1,
          description: c.metaDescription,
          inLanguage: 'th',
          datePublished: CONTENT_DATE,
          dateModified: CONTENT_DATE,
          image: `${SITE_URL}/og-cover.png`,
          step: c.steps.map((s, i) => ({
            '@type': 'HowToStep',
            position: i + 1,
            name: s.title,
            text: s.body.join(' '),
            url: `${url}#step-${i + 1}`,
          })),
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
          { label: 'คู่มือ' },
        ]}
        eyebrow="คู่มือการใช้งาน"
        h1={c.h1}
        intro={c.intro}
      >
        {/* "Where in the app" trail + who-for, rendered in the navy header. */}
        <div className="mt-7 flex flex-wrap items-center gap-x-2 gap-y-2 text-sm">
          <span className="font-medium text-[#e9b949]">เมนู:</span>
          {c.location.map((loc, i) => (
            <span key={i} className="flex items-center gap-2">
              {i > 0 && <span className="text-white/30">›</span>}
              <span className="rounded-md bg-white/10 px-2.5 py-1 text-[#cdd9e6]">{loc}</span>
            </span>
          ))}
        </div>
        {c.whoFor && (
          <p className="mt-4 max-w-2xl text-sm leading-relaxed text-[#aebfd2]">
            <span className="font-semibold text-white">ใครทำได้:</span> {c.whoFor}
          </p>
        )}
      </MarketingHeader>

      <section className="bg-[#f6f4ee]">
        <div className="mx-auto max-w-3xl px-4 py-16 sm:px-6">
          {c.heroImg ? (
            <GuideShot
              src={`/screenshots/guides/${c.heroImg}`}
              alt={c.heroImgAlt ?? c.h1}
              caption="ตัวอย่างหน้าจอจริงจากระบบสบายหอ"
            />
          ) : c.heroArt && hasGuideArt(c.heroArt) ? (
            <GuideArt id={c.heroArt} />
          ) : null}

          {/* Steps */}
          <ol className="mt-4 space-y-10">
            {c.steps.map((s, i) => (
              <li key={i} id={`step-${i + 1}`} className="lp-reveal flex gap-4 sm:gap-5">
                <div className="flex flex-col items-center">
                  <span className="flex h-9 w-9 flex-none items-center justify-center rounded-full bg-[#e9b949] text-base font-extrabold text-[#0a2540] ring-4 ring-[#e9b949]/20">
                    {i + 1}
                  </span>
                  {i < c.steps.length - 1 && (
                    <span className="mt-2 w-px flex-1 bg-[#e7ddc9]" aria-hidden />
                  )}
                </div>
                <div className="flex-1 pb-2">
                  <h2 className="font-display text-xl font-bold leading-snug text-[#0f172a]">
                    {s.title}
                  </h2>
                  <div className="mt-2.5 space-y-2.5 text-[15px] leading-relaxed text-[#0f172a]/80">
                    {s.body.map((p, j) => (
                      <p key={j}>{p}</p>
                    ))}
                  </div>
                  {s.bullets && s.bullets.length > 0 && (
                    <ul className="mt-3 space-y-1.5">
                      {s.bullets.map((b, j) => (
                        <li key={j} className="flex gap-2.5 text-[15px] text-[#0f172a]/80">
                          <span className="mt-1 text-[#0f766e]">✓</span>
                          <span>{b}</span>
                        </li>
                      ))}
                    </ul>
                  )}
                  {s.note && <StepNote note={s.note} />}
                  {s.img ? (
                    <GuideShot src={`/screenshots/guides/${s.img}`} alt={s.imgAlt ?? s.title} />
                  ) : hasGuideArt(s.art) ? (
                    <GuideArt id={s.art} />
                  ) : null}
                </div>
              </li>
            ))}
          </ol>

          {/* Key takeaway */}
          <div className="lp-reveal mt-12 rounded-2xl border border-[#e7ddc9] border-l-[3px] border-l-[#e9b949] bg-white p-6">
            <div className="font-display text-sm font-semibold text-[#c2901f]">สรุป</div>
            <p className="mt-2 leading-relaxed text-[#0f172a]/80">{c.keyTakeaway}</p>
          </div>

          {/* FAQ */}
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

          {/* CTA */}
          <div className="lp-reveal mt-14 overflow-hidden rounded-3xl bg-gradient-to-br from-[#0a2540] to-[#1e5a8a] p-8 text-center text-white shadow-xl">
            <h2 className="font-display text-2xl font-bold">พร้อมลองใช้เองแล้วใช่ไหม</h2>
            <p className="mx-auto mt-2 max-w-md text-[#cdd9e6]">
              สมัครฟรี รับ 500 เครดิต ออกบิลแรกได้ใน 5 นาที ไม่ต้องใช้บัตรเครดิต
            </p>
            <GoldButton to="/register" className="mt-6 px-7 py-3 text-base">
              เริ่มใช้ฟรี — รับ 500 เครดิต
            </GoldButton>
          </div>

          {related.length > 0 && (
            <div className="mt-14">
              <GuideCards guides={related} title="คู่มือที่เกี่ยวข้อง" />
            </div>
          )}
        </div>
      </section>
    </MarketingShell>
  )
}
