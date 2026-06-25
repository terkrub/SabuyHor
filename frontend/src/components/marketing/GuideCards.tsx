import { Link } from 'react-router-dom'
import type { Guide } from '../../content/guides'

/** Guide cards — used on the blog index ("คู่มือการใช้งาน") and as related
 *  guides at the bottom of a guide. Mirrors the article card styling but leads
 *  with the feature icon and a "ดูคู่มือ →" affordance. */
export function GuideCards({ guides, title }: { guides: Guide[]; title?: string }) {
  if (guides.length === 0) return null
  return (
    <div className="lp-reveal">
      {title && (
        <h2 className="font-display text-2xl font-bold text-[#0f172a]">{title}</h2>
      )}
      <div className={`grid gap-5 sm:grid-cols-2 lg:grid-cols-3 ${title ? 'mt-6' : ''}`}>
        {guides.map((g) => (
          <Link
            key={g.slug}
            to={`/blog/guide/${g.slug}`}
            className="group flex flex-col rounded-2xl border border-[#e7ddc9] bg-white p-6 shadow-sm transition duration-200 hover:-translate-y-1 hover:shadow-lg"
          >
            <span className="grid h-11 w-11 place-items-center rounded-xl bg-[#f6f4ee] text-2xl ring-1 ring-[#e7ddc9]">
              {g.icon}
            </span>
            <h3 className="font-display mt-4 text-lg font-semibold leading-snug !text-[#0f172a]">
              {g.navTitle}
            </h3>
            <p className="mt-2 line-clamp-3 flex-1 text-sm leading-relaxed text-[#0f172a]/65">
              {g.content.intro}
            </p>
            <span className="mt-4 text-sm font-semibold text-[#0f766e]">
              ดูคู่มือ →
            </span>
          </Link>
        ))}
      </div>
    </div>
  )
}
