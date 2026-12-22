import { useSearchParams } from 'react-router'
import { Button } from '@/components/ui/Button'
import { Heading } from '@/components/ui/Heading'
import PageContentBlock from '@/components/ui/PageContentBlock'
import { Text } from '@/components/ui/Text'
import { useUser } from '@/lib/auth'

const problems = {
  app: {
    heading: 'We couldn’t sign you in to that app',
    why: 'The app isn’t connected to Wisconsin AUV Auth correctly, so we stopped before sharing anything with it. Your account is fine.',
    fix: 'Trying again won’t help until this is fixed. Tell an admin that the app’s client ID or redirect address isn’t registered.',
  },
  expired: {
    heading: 'Your sign-in timed out',
    why: 'It was open for more than 10 minutes, or it was already used. Your account is fine.',
    fix: 'Go back to the app and sign in again.',
  },
  'sign-out': {
    heading: 'We couldn’t sign you out',
    why: 'Something was wrong with the app’s sign-out request, so you may still be signed in.',
    fix: 'You can sign out here instead.',
  },
  other: {
    heading: 'We couldn’t finish what the app asked for',
    why: 'Something went wrong while we were handling its request. Your account is fine.',
    fix: 'Go back and try again. If it keeps happening, tell an admin.',
  },
}

export function ErrorPage() {
  const [params] = useSearchParams()
  const user = useUser()
  const reason = params.get('reason') ?? ''
  const { heading, why, fix } = Object.hasOwn(problems, reason)
    ? problems[reason as keyof typeof problems]
    : problems.other
  // The app is the page before this one, unless this is a new tab.
  const canGoBack = window.history.length > 1

  return (
    <PageContentBlock title={`${heading} · Wisconsin AUV Auth`} width="w-full max-w-md">
      <div className="grid grid-cols-1 gap-8">
        <div className="space-y-4">
          <Heading>{heading}</Heading>
          <Text>{why}</Text>
          <Text>{fix}</Text>
        </div>
        <div className="flex flex-wrap gap-3">
          {reason === 'sign-out' ? (
            <Button color="sky" to="/sign-out">
              Sign out here
            </Button>
          ) : (
            canGoBack && (
              <Button color="sky" onClick={() => window.history.back()}>
                Go back
              </Button>
            )
          )}
          {reason !== 'sign-out' && (
            <Button outline to={user ? '/account' : '/login'}>
              {user ? 'Go to your account' : 'Sign in to your account'}
            </Button>
          )}
        </div>
      </div>
    </PageContentBlock>
  )
}
