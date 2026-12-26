import { Outlet, useLocation } from 'react-router'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Leave } from '@/layouts/Leave'
import { useSession } from '@/lib/auth'

export function RequireAuth() {
  const { data } = useSession()
  const { pathname, search } = useLocation()

  if (!data?.user || (data.emailVerificationRequired && !data.user.emailVerified)) {
    // The API signs them in through the auth site, which also verifies emails.
    const next = pathname === '/' ? '' : `?next=${encodeURIComponent(pathname + search)}`
    return <Leave to={`/sign-in${next}`} />
  }
  return (
    <>
      <ConfirmDialog />
      <Outlet />
    </>
  )
}
