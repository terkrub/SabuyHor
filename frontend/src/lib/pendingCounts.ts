import { useEffect, useState } from 'react'

import { api } from './api'

/** "Needs your attention" counts, rendered as sidebar badges. */
export type PendingCounts = {
  /** Slips the automated pipeline couldn't settle — the ตรวจสอบสลิป queue. */
  slipReviews: number
  /** move-out + due-date-change + maintenance, summed (one nav entry). */
  tenantRequests: number
}

export const EMPTY_PENDING_COUNTS: PendingCounts = {
  slipReviews: 0,
  tenantRequests: 0,
}

export const pendingCountsApi = {
  async fetch(apartmentId: string): Promise<PendingCounts> {
    const res = await api<Partial<PendingCounts>>(
      `/apartments/${apartmentId}/pending-counts`,
    )
    // Normalise at the boundary: the API is free to omit a zero, and a missing
    // number rendered into a badge would show "undefined" or crash a compare.
    return {
      slipReviews: Number(res?.slipReviews ?? 0),
      tenantRequests: Number(res?.tenantRequests ?? 0),
    }
  },
}

/**
 * Polls the pending counts for an apartment.
 *
 * Exists because those queues were effectively invisible: a tenant's slip could
 * sit in ตรวจสอบสลิป for days with nothing in the UI hinting at it, so the owner
 * only noticed by opening the page on a hunch.
 *
 * Polls on an interval because the work arrives from OUTSIDE the browser — a
 * tenant sends a slip over LINE, and no user action in this tab would otherwise
 * trigger a refetch. Also refreshes when the tab regains focus, which is the
 * common case (owner switches back after reading a LINE notification).
 *
 * Failures are swallowed and keep the last known counts: a badge is a hint, and
 * losing it must never break the sidebar.
 */
export function usePendingCounts(
  apartmentId: string | null | undefined,
  intervalMs = 60_000,
): PendingCounts {
  const [counts, setCounts] = useState<PendingCounts>(EMPTY_PENDING_COUNTS)

  useEffect(() => {
    if (!apartmentId) {
      setCounts(EMPTY_PENDING_COUNTS)
      return
    }
    let alive = true

    const load = () => {
      pendingCountsApi
        .fetch(apartmentId)
        .then((c) => {
          if (alive) setCounts(c)
        })
        .catch(() => {
          /* keep the previous counts — a stale badge beats a broken sidebar */
        })
    }

    load()
    const timer = window.setInterval(load, intervalMs)
    const onFocus = () => load()
    window.addEventListener('focus', onFocus)

    return () => {
      alive = false
      window.clearInterval(timer)
      window.removeEventListener('focus', onFocus)
    }
  }, [apartmentId, intervalMs])

  return counts
}
