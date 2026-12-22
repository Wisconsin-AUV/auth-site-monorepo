import { timestampMs } from '@bufbuild/protobuf/wkt'
import { useState } from 'react'
import { Outlet, useSearchParams } from 'react-router'
import { Credit } from '@/components/auth/Credit'
import { AuthLayout as Frame } from '@/components/ui/AuthLayout'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import { GoNext } from '@/layouts/GoNext'
import { useSession } from '@/lib/auth'

export function AuthLayout() {
  const { data, isPending } = useSession()
  const [params] = useSearchParams()
  const signedInAt = data?.signedInAt ? timestampMs(data.signedInAt) : 0

  // Some apps ask people who are already signed in to do it again. Those stay
  // here until the session is newer than the one they arrived with.
  const [arrivedWith, setArrivedWith] = useState<number>()
  if (data && arrivedWith === undefined) setArrivedWith(signedInAt)
  const again = params.has('again') && (arrivedWith === undefined || signedInAt === arrivedWith)

  if (data?.user && !again) return <GoNext />

  return (
    <Frame footer={data && <Credit team={data.teamName} />}>
      {isPending ? <LoadingSpinner /> : <Outlet />}
    </Frame>
  )
}
