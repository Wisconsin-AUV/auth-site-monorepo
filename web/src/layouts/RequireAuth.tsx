import { Navigate, Outlet, useLocation } from 'react-router'
import { Button } from '@/components/ui/Button'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import { Text } from '@/components/ui/Text'
import { refreshSession, useSession } from '@/lib/auth'
import { errorMessage } from '@/lib/errors'

export function RequireAuth() {
  const { data, isPending, error } = useSession()
  const { pathname, search } = useLocation()

  if (isPending) {
    return (
      <div className="flex h-svh items-center justify-center">
        <LoadingSpinner />
      </div>
    )
  }
  if (error) {
    return (
      <div className="flex h-svh flex-col items-center justify-center gap-4 p-6 text-center">
        <Text>Could not load Wisconsin AUV Auth: {errorMessage(error)}</Text>
        <Button outline onClick={() => refreshSession()}>
          Try again
        </Button>
      </div>
    )
  }
  const next = pathname === '/' ? '' : `?next=${encodeURIComponent(pathname + search)}`
  if (!data.user) return <Navigate to={`/login${next}`} replace />
  if (data.emailVerificationRequired && !data.user.emailVerified) {
    return <Navigate to={`/verify${next}`} replace />
  }
  return <Outlet />
}
