import { Spin } from 'antd'

export function PageLoader() {
  return (
    <div className="flex min-h-screen items-center justify-center bg-gradient-to-br from-sky-50 via-white to-emerald-50/60">
      <Spin size="large" />
    </div>
  )
}
