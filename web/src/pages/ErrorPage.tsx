import { Button } from '@wisconsin-auv/ui/Button'
import { Heading } from '@wisconsin-auv/ui/Heading'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { Text } from '@wisconsin-auv/ui/Text'
import { useSearchParams } from 'react-router'
import { useSession } from '@/lib/auth'

const problems = {
  app: {
    heading: 'We couldn’t sign you in to that app',
    why: 'The app isn’t connected to Wisconsin AUV Auth correctly, so we stopped before sharing anything with it. Your account is fine.',
    fix: 'Trying again won’t help until this is fixed. Tell an admin that the app’s client ID or redirect address isn’t registered.',
  },
  expired: {
    heading: 'Your sign-in timed out',
    why: 'Each sign-in works once and lasts 10 minutes. Your account is fine.',
    fix: 'Go back to the app and sign in again.',
  },
  'sign-out': {
    heading: 'We couldn’t sign you out',
    why: 'The app’s sign-out request wasn’t valid, so you may still be signed in.',
    fix: 'You can sign out here instead.',
  },
  'sign-in': {
    heading: 'We couldn’t sign you in',
    why: 'The last step of signing in didn’t finish. Your account is fine.',
    fix: 'Try again. If it keeps happening, tell an admin.',
  },
  other: {
    heading: 'We couldn’t finish what the app asked for',
    why: 'Its request didn’t go through. Your account is fine.',
    fix: 'Go back and try again. If it keeps happening, tell an admin.',
  },
}

export function ErrorPage() {
  const [params] = useSearchParams()
  const { data } = useSession()
  const reason = params.get('reason') ?? ''
  const { heading, why, fix } = Object.hasOwn(problems, reason)
    ? problems[reason as keyof typeof problems]
    : problems.other
  // The app is the page before this one, unless this is a new tab.
  const canGoBack = window.history.length > 1

  return (
    <PageContentBlock title={`${heading} · Wisconsin AUV Auth`} width="w-full max-w-md">
      <div className="grid grid-cols-1 gap-8">
        <div className="space-y-4 text-center text-balance">
          <Heading>{heading}</Heading>
          <Text>{why}</Text>
          <Text>{fix}</Text>
        </div>
        <div className="flex flex-wrap justify-center gap-3">
          {reason === 'sign-out' ? (
            <Button to={`${data?.authUrl ?? ''}/sign-out`}>Sign out here</Button>
          ) : reason === 'sign-in' ? (
            <Button to={`${data?.idUrl ?? ''}/sign-in`} reloadDocument>
              Try again
            </Button>
          ) : (
            <>
              {canGoBack && <Button onClick={() => window.history.back()}>Go back</Button>}
              <Button outline to={`${data?.idUrl ?? ''}/account`}>
                {data?.user ? 'Go to your account' : 'Sign in to your account'}
              </Button>
            </>
          )}
        </div>
      </div>
    </PageContentBlock>
  )
}
