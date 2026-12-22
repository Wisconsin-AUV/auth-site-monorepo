import { useQuery } from '@connectrpc/connect-query'
import { Navigate, useSearchParams } from 'react-router'
import { AppIcon } from '@/components/AppIcon'
import { Button } from '@/components/ui/Button'
import { Heading } from '@/components/ui/Heading'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import PageContentBlock from '@/components/ui/PageContentBlock'
import { Strong, Text } from '@/components/ui/Text'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { appWaiting, useSession, withNext } from '@/lib/auth'
import { leaveTo } from '@/lib/leave'

// Where the API sends someone signed in who can't use the app they came from.
export function NoAccessPage() {
  const { data: session } = useSession()
  const [params] = useSearchParams()
  const next = appWaiting(params)
  const requestId = next ? (new URLSearchParams(next.split('?')[1]).get('request') ?? '') : ''
  const { data, isLoading } = useQuery(
    AuthService.method.getWaitingApp,
    { requestId },
    { enabled: requestId !== '', retry: false },
  )

  if (!session?.user) return <Navigate to={withNext('/login', params)} replace />
  if (isLoading) return <LoadingSpinner />

  const name = data?.app?.name ?? 'this app'
  const again = new URLSearchParams({ ...(next && { next }), again: '1' })
  return (
    <PageContentBlock title="No access · Wisconsin AUV Auth" width="w-full max-w-sm">
      <div className="grid grid-cols-1 gap-8">
        <div className="space-y-4 text-center">
          {data?.app && (
            <div className="flex justify-center">
              <AppIcon app={data.app} className="size-12 text-xl" />
            </div>
          )}
          <Heading>You don’t have access to {name}</Heading>
          <Text>
            You’re signed in as <Strong>{session.user.email}</Strong>.
          </Text>
          <Text>
            If you need it, ask an admin of {session.teamName || 'your team'} to give you access.
          </Text>
        </div>
        <div className="grid gap-4">
          {next && (
            <Button color="sky" onClick={() => leaveTo(next)}>
              Try again
            </Button>
          )}
          <Button outline to={`/login?${again}`}>
            Use another account
          </Button>
          <Button plain to={`${session.idUrl}/`}>
            See your apps
          </Button>
        </div>
      </div>
    </PageContentBlock>
  )
}
