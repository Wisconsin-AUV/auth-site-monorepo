import { Navigate, Outlet, useSearchParams } from 'react-router'
import { Credit } from '@/components/auth/Credit'
import { AuthLayout as Frame } from '@/components/ui/AuthLayout'
import { GoNext } from '@/layouts/GoNext'
import { useSession, withNext } from '@/lib/auth'

// For a signed-in account that still has to verify its email.
export function VerifyLayout() {
  const { data } = useSession()
  const [params] = useSearchParams()

  if (!data?.user) return <Navigate to={withNext('/login', params)} replace />
  if (!data.emailVerificationRequired || data.user.emailVerified) return <GoNext />

  return (
    <Frame footer={<Credit team={data.teamName} />}>
      <Outlet />
    </Frame>
  )
}
