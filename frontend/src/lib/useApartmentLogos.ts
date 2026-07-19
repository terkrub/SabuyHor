import { useEffect, useState } from 'react'

import { apartmentProfileApi } from './apartmentProfile'

/**
 * Fetches the logo for EVERY apartment passed in, keyed by apartment id.
 *
 * Logos live on the shared apartment profile (not on the apartment record), so
 * showing one costs a profile fetch. Anything that renders a LIST of apartments
 * therefore needs a map, not a single logo — the apartment switcher used to
 * receive only the *current* apartment's logo, which is why every other row in
 * the dropdown fell back to an initials tile even when that apartment had one.
 *
 * Deliberately non-blocking: each profile resolves independently and fills in,
 * so the list renders immediately and a slow or failed fetch just leaves that
 * apartment on its initials tile. Apartment counts are small (a handful), so
 * one request each is fine; if that ever changes, batch it behind a single
 * endpoint and keep this signature.
 */
export function useApartmentLogos(
  apartments: Array<{ id: string }> | null | undefined,
): Record<string, string> {
  const [logoByApt, setLogoByApt] = useState<Record<string, string>>({})

  // Join the ids so the effect re-runs when the SET of apartments changes,
  // not on every re-render that hands us a new array instance.
  const key = (apartments ?? []).map((a) => a.id).join(',')

  useEffect(() => {
    let alive = true
    const ids = key ? key.split(',') : []
    for (const id of ids) {
      apartmentProfileApi
        .fetch(id)
        .then((p) => {
          if (!alive || !p?.logoDataUrl) return
          setLogoByApt((prev) =>
            prev[id] === p.logoDataUrl ? prev : { ...prev, [id]: p.logoDataUrl },
          )
        })
        .catch(() => {
          /* no logo / unreachable → caller shows the initials tile */
        })
    }
    return () => {
      alive = false
    }
  }, [key])

  return logoByApt
}
