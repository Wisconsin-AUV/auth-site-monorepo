import { timestampMs } from '@bufbuild/protobuf/wkt'
import { AuthLayout as Frame } from '@wisconsin-auv/ui/AuthLayout'
import { useState } from 'react'
import { Navigate, useLocation, useSearchParams } from 'react-router'
import { Credit } from '@/components/auth/Credit'
import { SwapOutlet } from '@/components/auth/Swap'
import { useSession, withNext } from '@/lib/auth'

// The API only lets someone add a passkey for 10 minutes after signing in. This leaves them time to
// finish.
const RECENT_MS = 8 * 60 * 1000

// For adding a passkey, which takes a recent sign-in on this site.
export function PasskeyLayout() {
  const { data } = useSession()
  const [params] = useSearchParams()
  const { pathname, search } = useLocation()
  const [now] = useState(Date.now)

  const comeBack = new URLSearchParams({ next: pathname + search })
  if (!data?.user) return <Navigate to={`/login?${comeBack}`} replace />
  if (data.emailVerificationRequired && !data.user.emailVerified) {
    return <Navigate to={withNext('/verify', params)} replace />
  }
  if (!data.signedInAt || now - timestampMs(data.signedInAt) > RECENT_MS) {
    comeBack.set('again', '1')
    return <Navigate to={`/login?${comeBack}`} replace />
  }

  return (
    <Frame footer={<Credit team={data.teamName} />}>
      <SwapOutlet />
    </Frame>
  )
}
