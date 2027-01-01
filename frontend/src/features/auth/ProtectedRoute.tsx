import { LoaderCircle } from 'lucide-react'
import { Navigate, Outlet, useLocation } from 'react-router'
import { ErrorNotice } from '@/components/ErrorNotice'
import { useMe } from './useAuth'

export function ProtectedRoute() {
  const me = useMe()
  const location = useLocation()

  if (me.isPending) {
    return (
      <div className="flex h-dvh items-center justify-center" role="status">
        <LoaderCircle className="size-5 animate-spin text-muted-foreground" aria-hidden="true" />
        <span className="sr-only">Đang tải…</span>
      </div>
    )
  }
  if (me.data === null) {
    // Keep the whole query (box, search text) so the user returns to the same place after signing in.
    return <Navigate to="/login" replace state={{ from: location.pathname + location.search }} />
  }
  if (me.data === undefined) {
    return <ErrorNotice className="m-auto max-w-md p-6" error={me.error!} onRetry={() => me.refetch()} />
  }
  return <Outlet />
}
