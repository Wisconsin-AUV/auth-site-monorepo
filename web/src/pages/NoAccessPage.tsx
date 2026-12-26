import { Button } from '@wisconsin-auv/ui/Button'
import { Heading } from '@wisconsin-auv/ui/Heading'
import LoadingSpinner from '@wisconsin-auv/ui/LoadingSpinner'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { Strong, Text } from '@wisconsin-auv/ui/Text'
import { Navigate, useSearchParams } from 'react-router'
import { AppIcon } from '@/components/AppIcon'
import { Swap } from '@/components/auth/Swap'
import { appWaiting, useSession, useWaitingApp, withNext } from '@/lib/auth'
import { leaveTo } from '@/lib/leave'

// Where the API sends someone signed in who can't use the app they came from.
export function NoAccessPage() {
  const { data: session } = useSession()
  const [params] = useSearchParams()
  const next = appWaiting(params)
  const { app, isLoading } = useWaitingApp(params)

  if (!session?.user) return <Navigate to={withNext('/login', params)} replace />
  if (isLoading) {
    return (
      <Swap step="loading">
        <div className="flex justify-center">
          <LoadingSpinner />
        </div>
      </Swap>
    )
  }

  const name = app?.name ?? 'this app'
  const again = new URLSearchParams({ ...(next && { next }), again: '1' })
  return (
    <Swap step="ready">
      <PageContentBlock title="No access · Wisconsin AUV Auth" width="w-full max-w-sm">
        <div className="grid grid-cols-1 gap-6">
          <div className="mb-2 space-y-2 text-center">
            {app && (
              <div className="mb-4 flex justify-center">
                <AppIcon app={app} className="size-12 text-xl" />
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
          <div className="grid gap-3">
            <Button to={`/login?${again}`}>Use another account</Button>
            {next && (
              <Button outline onClick={() => leaveTo(next)}>
                Try again
              </Button>
            )}
            <Button plain to={`${session.idUrl}/`}>
              See your apps
            </Button>
          </div>
        </div>
      </PageContentBlock>
    </Swap>
  )
}
