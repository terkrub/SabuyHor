import { App as AntApp } from 'antd'
import { useCallback, useEffect, useState } from 'react'
import { Navigate, Outlet, useLocation } from 'react-router-dom'
import { PageLoader } from './PageLoader'
import { refreshProfile } from '../lib/auth'
import { authStorage, type StoredUser } from '../lib/authStorage'
import type { AuthOutletCtx } from '../lib/layoutCtx'

// ProtectedRoute is the auth gate for the whole signed-in area. It redirects
// unauthenticated users to /login, keeps the cached profile fresh (credits can
// change from server-side events), and hands the resolved user down to the
// account + apartment layouts via Outlet context — no per-route wrapping.
export function ProtectedRoute() {
  const { message } = AntApp.useApp()
  const location = useLocation()
  const hasToken = Boolean(authStorage.getToken())
  const [user, setUser] = useState<StoredUser | null>(() => authStorage.getUser())
  const [checked, setChecked] = useState(!hasToken)

  useEffect(() => {
    if (!hasToken) return
    let alive = true
    refreshProfile()
      .then((u) => {
        if (alive) setUser(u)
      })
      .catch((err: { status?: number }) => {
        if (!alive) return
        if (err?.status === 401) {
          authStorage.clear()
          setUser(null)
        } else {
          void message.error('ไม่สามารถโหลดข้อมูลผู้ใช้ได้')
        }
      })
      .finally(() => {
        if (alive) setChecked(true)
      })
    return () => {
      alive = false
    }
  }, [hasToken, message])

  // Lets descendants (e.g. the bill generator after a credit charge) pull a
  // fresh profile so the header balance updates without a full navigation.
  const reloadUser = useCallback(() => {
    refreshProfile()
      .then(setUser)
      .catch(() => {
        /* keep the stale cached balance — non-fatal */
      })
  }, [])

  if (!checked) return <PageLoader />
  if (!user) {
    return <Navigate to="/login" replace state={{ from: location.pathname }} />
  }

  const ctx: AuthOutletCtx = { user, reloadUser }
  return <Outlet context={ctx} />
}
