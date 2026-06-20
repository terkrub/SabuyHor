import type { ContentSection, FaqItem } from '../../content/seo'

/** Readable prose column for article/page bodies (H2 + paragraphs + bullets). */
export function ContentSections({ sections }: { sections: ContentSection[] }) {
  return (
    <div className="space-y-10">
      {sections.map((s) => (
        <section key={s.heading} className="lp-reveal">
          <h2 className="font-display text-2xl font-bold text-[#0f172a]">
            {s.heading}
          </h2>
          <div className="mt-3 space-y-3 leading-relaxed text-[#0f172a]/80">
            {s.body.map((p, i) => (
              <p key={i}>{p}</p>
            ))}
          </div>
          {s.bullets && s.bullets.length > 0 && (
            <ul className="mt-4 space-y-2">
              {s.bullets.map((b, i) => (
                <li key={i} className="flex gap-2.5 text-[#0f172a]/80">
                  <span className="mt-1 text-[#0f766e]">✓</span>
                  <span>{b}</span>
                </li>
              ))}
            </ul>
          )}
        </section>
      ))}
    </div>
  )
}

/** Accordion FAQ — matches the landing FAQ styling. */
export function FaqList({ faq }: { faq: FaqItem[] }) {
  return (
    <div className="space-y-3">
      {faq.map((f) => (
        <details
          key={f.q}
          className="lp-reveal group rounded-2xl border border-[#e7ddc9] bg-white p-5 open:border-l-[3px] open:border-l-[#e9b949] open:shadow-sm"
        >
          <summary className="flex cursor-pointer list-none items-center justify-between gap-3 font-medium text-[#0f172a]">
            {f.q}
            <span className="text-xl text-[#c2901f] transition group-open:rotate-45">
              +
            </span>
          </summary>
          <p className="mt-3 text-sm leading-relaxed text-[#0f172a]/70">{f.a}</p>
        </details>
      ))}
    </div>
  )
}
