import { useOutletContext } from 'react-router-dom'
import type { Apartment } from './apartments'
import type { StoredUser } from './authStorage'

/** Provided by ProtectedRoute to the account + apartment layouts. */
export type AuthOutletCtx = {
  user: StoredUser
  /** Re-fetch the signed-in profile from /auth/me (e.g. after a credit
   *  charge) so the header balance stays in sync. */
  reloadUser: () => void
}

export function useAuthCtx() {
  return useOutletContext<AuthOutletCtx>()
}

/** Provided by ApartmentLayout to every apartment-scoped page, so pages stop
 *  re-fetching the apartment + role themselves. */
export type ApartmentOutletCtx = {
  user: StoredUser
  apartment: Apartment | null
  apartments: Apartment[]
  /** The apartment owner's credit balance — the wallet bills are charged
   *  to (whoever acts). Pages should show + gate billing on this, not the
   *  signed-in user's own credits. Falls back to the user's own balance
   *  on legacy responses that don't carry it. */
  ownerCredits: number
  /** Re-fetch the current apartment (e.g. after editing its details). */
  reloadApartment: () => void
  /** Re-fetch the signed-in profile (e.g. after a bill-creation credit
   *  charge) so the header credit balance updates without a full reload. */
  reloadUser: () => void
}

export function useApartmentCtx() {
  return useOutletContext<ApartmentOutletCtx>()
}
