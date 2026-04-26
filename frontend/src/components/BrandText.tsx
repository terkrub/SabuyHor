/**
 * BrandText renders "สบายหอ" with the same two-tone colour scheme
 * used in the logo: "สบาย" in navy and "หอ" in teal.
 *
 * Usage:
 *   <BrandText />                    — default size
 *   <BrandText size="lg" />          — larger heading
 *   <BrandText size="sm" />          — smaller / footer
 *   <BrandText light />              — white version for dark backgrounds
 */

type Props = {
  size?: 'sm' | 'md' | 'lg'
  /** Use light (white) variant for dark backgrounds. */
  light?: boolean
  className?: string
}

const sizes = {
  sm: 'text-sm',
  md: 'text-lg',
  lg: 'text-xl',
} as const

export function BrandText({ size = 'md', light = false, className = '' }: Props) {
  const navy = light ? 'text-white' : 'text-[#1B4B82]'
  const teal = light ? 'text-emerald-300' : 'text-[#2AB5A0]'

  return (
    <span className={`inline-flex font-bold tracking-tight ${sizes[size]} ${className}`}>
      <span className={navy}>สบาย</span>
      <span className={teal}>หอ</span>
    </span>
  )
}
