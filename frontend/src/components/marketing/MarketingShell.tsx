import { useEffect, type ReactNode } from 'react'
import { useLocation } from 'react-router-dom'
import { MarketingNav } from './MarketingNav'
import { MarketingFooter } from './MarketingFooter'

/**
 * Page chrome for every public marketing page (landing, features, pricing,
 * blog, articles): the gold ledger-line spine, the floating glass nav, the
 * footer, and the shared scroll-reveal + nav-dock behaviour. Each page's first
 * section must be navy so the white nav stays legible over it.
 */
export function MarketingShell({ children }: { children: ReactNode }) {
  const { pathname } = useLocation()
  // Re-run on every route change: navigating between marketing pages (e.g.
  // guide → related guide) reuses this component without remounting, so we must
  // re-scroll to the top and re-arm the scroll-reveal observer for the new
  // page's `.lp-reveal` elements ourselves.
  useEffect(() => {
    window.scrollTo(0, 0)
    const spine = document.querySelector('.lp-spine')
    requestAnimationFrame(() => spine?.classList.add('in'))

    const io = new IntersectionObserver(
      (entries) => {
        entries.forEach((e) => {
          if (e.isIntersecting) {
            e.target.classList.add('in')
            io.unobserve(e.target)
          }
        })
      },
      { threshold: 0.1, rootMargin: '0px 0px -6% 0px' },
    )
    document.querySelectorAll('.lp-reveal').forEach((el) => io.observe(el))

    const nav = document.getElementById('lp-nav')
    const onScroll = () =>
      nav?.classList.toggle('is-docked', window.scrollY > 10)
    onScroll()
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => {
      io.disconnect()
      window.removeEventListener('scroll', onScroll)
    }
  }, [pathname])

  return (
    <div className="relative min-h-screen bg-[#f6f4ee] text-[#0f172a]">
      <div
        className="lp-spine z-[1] hidden lg:block"
        style={{ left: 'max(1.25rem, calc(50% - 36rem))' }}
        aria-hidden
      />
      <MarketingNav />
      <main className="-mt-[68px]">{children}</main>
      <MarketingFooter />
    </div>
  )
}
