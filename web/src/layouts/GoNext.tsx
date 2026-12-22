import { useEffect } from 'react'
import { Navigate, useSearchParams } from 'react-router'
import { usePasskeySupport } from '@/components/usePasskeySupport'
import { FullPageSpinner, Leave } from '@/layouts/Leave'
import { appWaiting, safeNext, useSession, withNext } from '@/lib/auth'
import { rememberOffered, wasOffered } from '@/lib/passkeys'

// Moves on to the page in ?next=, which may be an app waiting for the sign-in.
export function GoNext() {
  const { data } = useSession()
  const [params] = useSearchParams()

  if (!data) return <FullPageSpinner />
  const next = safeNext(params.get('next'))
  // They were adding a passkey and had to sign in again first.
  if (/^\/passkey(\?|$)/.test(next)) return <Navigate to={next} replace />

  const leave = <Leave to={appWaiting(params) ?? data.idUrl + next} />
  const { user } = data
  const verified = user && (user.emailVerified || !data.emailVerificationRequired)
  // Signing in again is on the way to something they're in the middle of.
  if (!verified || params.has('again') || wasOffered()) return leave
  if (user.hasPasskey) return <Offered>{leave}</Offered>
  return <OfferPasskey to={withNext('/passkey', params)}>{leave}</OfferPasskey>
}

const RECHECK_DAYS = 30

function Offered({ days, children }: { days?: number; children: React.ReactNode }) {
  useEffect(() => rememberOffered(days), [days])
  return children
}

function OfferPasskey({ to, children }: { to: string; children: React.ReactNode }) {
  const support = usePasskeySupport()
  if (!support) return <FullPageSpinner />
  if (support.manager || support.unlock) return <Navigate to={to} replace />
  return <Offered days={RECHECK_DAYS}>{children}</Offered>
}
