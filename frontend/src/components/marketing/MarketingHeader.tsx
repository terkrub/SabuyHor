import { Fragment, type ReactNode } from 'react'
import { Link } from 'react-router-dom'

export type Crumb = { to?: string; label: string }

/**
 * Navy page header for content pages — keeps the white floating nav legible,
 * shows a breadcrumb trail, the page H1, and a lead paragraph.
 */
export function MarketingHeader({
  crumbs,
  eyebrow,
  h1,
  intro,
  children,
}: {
  crumbs: Crumb[]
  eyebrow?: string
  h1: string
  intro?: string
  children?: ReactNode
}) {
  return (
    <section className="relative overflow-hidden bg-[#0a2540] pt-28 pb-16 text-white sm:pt-32">
      <div className="lp-grid pointer-events-none absolute inset-0 opacity-90" aria-hidden />
      <div
        className="pointer-events-none absolute inset-0"
        style={{
          background:
            'radial-gradient(46% 60% at 82% 30%, rgba(233,185,73,0.18), transparent 70%)',
        }}
        aria-hidden
      />
      <div className="relative mx-auto max-w-3xl px-4 sm:px-6">
        <nav
          aria-label="breadcrumb"
          className="flex flex-wrap items-center gap-1.5 text-sm text-[#aebfd2]"
        >
          {crumbs.map((c, i) => (
            <Fragment key={c.label}>
              {i > 0 && <span className="text-white/30">/</span>}
              {c.to ? (
                <Link to={c.to} className="!text-[#aebfd2] transition hover:!text-white">
                  {c.label}
                </Link>
              ) : (
                <span className="text-white/90">{c.label}</span>
              )}
            </Fragment>
          ))}
        </nav>
        {eyebrow && (
          <span className="lp-eyebrow mt-6 text-[#e9b949]">{eyebrow}</span>
        )}
        <h1 className="font-display mt-4 text-3xl font-bold leading-tight tracking-tight sm:text-[2.6rem]">
          {h1}
        </h1>
        {intro && (
          <p className="mt-5 max-w-2xl text-lg leading-relaxed text-[#cdd9e6]">
            {intro}
          </p>
        )}
        {children}
      </div>
    </section>
  )
}
