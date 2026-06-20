type Props = {
  name: string
  /** Uploaded logo data URL (from the apartment's bill template). */
  logoUrl?: string | null
  /** Tile size in px. */
  size?: number
  className?: string
}

/** The apartment's logo on a light surface: the uploaded image when present,
 *  otherwise an initials tile on the brand gold. Matches the sidebar switcher
 *  mark so an apartment looks the same everywhere. */
export function ApartmentLogo({ name, logoUrl, size = 32, className = '' }: Props) {
  const box = { width: size, height: size }
  if (logoUrl) {
    return (
      <span
        style={box}
        className={`flex flex-shrink-0 items-center justify-center overflow-hidden rounded-lg border border-slate-200 bg-white ${className}`}
      >
        <img src={logoUrl} alt="" className="h-full w-full object-contain" />
      </span>
    )
  }
  return (
    <span
      style={box}
      className={`font-display flex flex-shrink-0 items-center justify-center rounded-lg bg-[#e9b949] font-semibold text-[#0e3052] ${className}`}
    >
      {name.trim().charAt(0) || '?'}
    </span>
  )
}
