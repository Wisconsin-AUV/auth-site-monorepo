import { timestampMs } from '@bufbuild/protobuf/wkt'
import { AuthLayout as Frame } from '@wisconsin-auv/ui/AuthLayout'
import { useState } from 'react'
import { useLocation, useSearchParams } from 'react-router'
import { Credit } from '@/components/auth/Credit'
import { SwapOutlet } from '@/components/auth/Swap'
import { TestAccounts } from '@/components/auth/TestAccounts'
import { GoNext } from '@/layouts/GoNext'
import { useSession } from '@/lib/auth'

export function AuthLayout() {
  const { data } = useSession()
  const [params] = useSearchParams()
  const { pathname } = useLocation()
  const signedInAt = data?.signedInAt ? timestampMs(data.signedInAt) : 0

  // Some apps ask people who are already signed in to do it again. Those stay
  // here until the session is newer than the one they arrived with.
  const [arrivedWith, setArrivedWith] = useState<number>()
  if (data && arrivedWith === undefined) setArrivedWith(signedInAt)
  const again = params.has('again') && (arrivedWith === undefined || signedInAt === arrivedWith)

  if (data?.user && !again) return <GoNext />

  return (
    <Frame
      aside={data?.testAccountsEnabled && pathname === '/login' && <TestAccounts />}
      footer={data && <Credit team={data.teamName} />}
    >
      <SwapOutlet />
    </Frame>
  )
}
