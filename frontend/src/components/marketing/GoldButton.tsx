import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'

/**
 * Brand gold pill CTA. The `!important` colors beat AntD's global unlayered
 * anchor styles (colorInfo derives a teal link color that otherwise wins).
 */
export function GoldButton({
  to,
  children,
  className = '',
}: {
  to: string
  children: ReactNode
  className?: string
}) {
  return (
    <Link
      to={to}
      className={`lp-glow-gold inline-flex items-center justify-center rounded-full !bg-[#e9b949] font-semibold !text-[#0a2540] transition hover:!bg-[#f4c95e] ${className}`}
    >
      {children}
    </Link>
  )
}
