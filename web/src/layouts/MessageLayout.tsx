import { Credit } from '@/components/auth/Credit'
import { SwapOutlet } from '@/components/auth/Swap'
import { AuthLayout as Frame } from '@/components/ui/AuthLayout'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import { useSession } from '@/lib/auth'

// For pages the API sends people to, whether or not they're signed in.
export function MessageLayout() {
  const { data, isPending } = useSession()
  return (
    <Frame footer={data && <Credit team={data.teamName} />}>
      {isPending ? <LoadingSpinner /> : <SwapOutlet />}
    </Frame>
  )
}
