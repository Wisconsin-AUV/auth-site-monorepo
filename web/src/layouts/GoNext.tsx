import { useSearchParams } from 'react-router'
import { FullPageSpinner, Leave } from '@/layouts/Leave'
import { appWaiting, safeNext, useSession } from '@/lib/auth'

// Moves on to the page in ?next=, which may be an app waiting for the sign-in.
export function GoNext() {
  const { data } = useSession()
  const [params] = useSearchParams()

  if (!data) return <FullPageSpinner />
  return <Leave to={appWaiting(params) ?? data.idUrl + safeNext(params.get('next'))} />
}
