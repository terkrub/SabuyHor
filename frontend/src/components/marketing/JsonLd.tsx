/**
 * Renders a JSON-LD structured-data block. Safe: the payload is our own data,
 * serialized with JSON.stringify. Lives in the DOM so the prerender snapshot
 * (and crawlers) pick it up.
 */
export function JsonLd({ data }: { data: object }) {
  return (
    <script
      type="application/ld+json"
      dangerouslySetInnerHTML={{ __html: JSON.stringify(data) }}
    />
  )
}
