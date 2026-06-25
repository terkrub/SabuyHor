/**
 * A real app screenshot framed in a browser chrome (matching the landing page),
 * with an optional caption. Used by the how-to guides for step screenshots.
 * Tenant PII in these captures is masked at capture time (scripts/capture-guides.mjs).
 */
export function GuideShot({
  src,
  alt,
  caption,
}: {
  src: string
  alt: string
  caption?: string
}) {
  return (
    <figure className="lp-reveal my-6 overflow-hidden rounded-2xl border border-[#e7ddc9] bg-white shadow-sm">
      <div className="flex items-center gap-2 bg-[#0a2540] px-3.5 py-2.5">
        <span className="h-2.5 w-2.5 rounded-full bg-[#e9b949]" />
        <span className="h-2.5 w-2.5 rounded-full bg-white/25" />
        <span className="h-2.5 w-2.5 rounded-full bg-white/25" />
        <span className="ml-2 rounded-md bg-white/10 px-2 py-0.5 text-[11px] text-white/55">
          sabaihor.com
        </span>
      </div>
      <img
        src={src}
        alt={alt}
        loading="lazy"
        className="block w-full border-t border-black/5 bg-[#f6f4ee]"
      />
      {caption && (
        <figcaption className="border-t border-[#e7ddc9] bg-[#fbfaf6] px-4 py-2.5 text-center text-[13px] leading-snug text-[#0f172a]/60">
          {caption}
        </figcaption>
      )}
    </figure>
  )
}
