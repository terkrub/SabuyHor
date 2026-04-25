import { App as AntApp } from 'antd'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { PageLoader } from './PageLoader'
import { AppShell } from './AppShell'
import { refreshProfile } from '../lib/auth'
import { authStorage, type StoredUser } from '../lib/authStorage'

type Props = { children: ReactNode }

// ProtectedRoute redirects unauthenticated users to /login and keeps the
// cached profile fresh (credits can change from server-side events).
export function ProtectedRoute({ children }: Props) {
  const { message } = AntApp.useApp()
  const location = useLocation()
  const hasToken = Boolean(authStorage.getToken())
  const [user, setUser] = useState<StoredUser | null>(() =>
    authStorage.getUser(),
  )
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

  if (!checked) return <PageLoader />
  if (!user) {
    return <Navigate to="/login" replace state={{ from: location.pathname }} />
  }
  return <AppShell user={user}>{children}</AppShell>
}
