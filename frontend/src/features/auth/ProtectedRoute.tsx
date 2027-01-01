import { Navigate, Outlet, useLocation } from 'react-router'
import { ErrorNotice } from '../ErrorNotice'
import { useMe } from './useAuth'

export function ProtectedRoute() {
  const me = useMe()
  const location = useLocation()

  if (me.isPending) return <p className="state">Đang tải…</p>
  if (me.data === null) return <Navigate to="/login" replace state={{ from: location.pathname }} />
  if (me.data === undefined) return <ErrorNotice error={me.error!} onRetry={() => me.refetch()} />
  return <Outlet />
}
