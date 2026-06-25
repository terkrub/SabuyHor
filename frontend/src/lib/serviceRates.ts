import { useEffect, useState } from 'react'
import { credits as creditsApi, type ServiceRates } from './credits'

/** Fallback that mirrors the backend's DefaultServiceConfig (1 / 1 / 2) so the
 *  UI never shows a blank rate while loading or if the request fails. */
export const DEFAULT_RATES: ServiceRates = {
  billCharge: 1,
  lineSendCharge: 1,
  lineSendVerifiedCharge: 2,
}

let cache: ServiceRates | null = null
let inflight: Promise<ServiceRates> | null = null

/**
 * The admin-configurable per-action credit charges (GET /credits/rates),
 * fetched once and cached module-wide so every place that shows a credit rate
 * reflects the real config instead of a hardcoded number.
 */
export function useServiceRates(): ServiceRates {
  const [rates, setRates] = useState<ServiceRates>(cache ?? DEFAULT_RATES)
  useEffect(() => {
    if (cache) {
      setRates(cache)
      return
    }
    inflight ??= creditsApi
      .rates()
      .then((r) => {
        cache = r
        return r
      })
      .catch(() => DEFAULT_RATES)
    let alive = true
    void inflight.then((r) => {
      if (alive) setRates(r)
    })
    return () => {
      alive = false
    }
  }, [])
  return rates
}
