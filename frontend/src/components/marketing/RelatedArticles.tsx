import { Link } from 'react-router-dom'
import type { ArticleEntry } from '../../content/seo'

/** Article cards used on the blog index and as "read next" on articles. */
export function RelatedArticles({
  articles,
  title,
}: {
  articles: ArticleEntry[]
  title?: string
}) {
  if (articles.length === 0) return null
  return (
    <div className="lp-reveal mt-14">
      {title && (
        <h2 className="font-display text-2xl font-bold text-[#0f172a]">{title}</h2>
      )}
      <div className="mt-6 grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
        {articles.map((a) => (
          <Link
            key={a.slug}
            to={`/blog/${a.slug}`}
            className="group flex flex-col rounded-2xl border border-[#e7ddc9] bg-white p-6 shadow-sm transition duration-200 hover:-translate-y-1 hover:shadow-lg"
          >
            <span
              className="h-[3px] w-10 rounded bg-gradient-to-r from-[#e9b949] to-transparent"
              aria-hidden
            />
            <h3 className="font-display mt-4 text-lg font-semibold leading-snug !text-[#0f172a]">
              {a.content.h1}
            </h3>
            <p className="mt-2 line-clamp-3 text-sm leading-relaxed text-[#0f172a]/65">
              {a.content.metaDescription}
            </p>
            <span className="mt-4 text-sm font-semibold text-[#0f766e]">
              อ่านบทความ →
            </span>
          </Link>
        ))}
      </div>
    </div>
  )
}
