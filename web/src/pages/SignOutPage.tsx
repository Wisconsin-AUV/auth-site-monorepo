import { useMutation } from '@connectrpc/connect-query'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError } from '@wisconsin-auv/ui/Callout'
import { Heading } from '@wisconsin-auv/ui/Heading'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { Strong, Text } from '@wisconsin-auv/ui/Text'
import { Navigate, useNavigate } from 'react-router'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { useUser } from '@/lib/auth'
import { queryClient } from '@/lib/queryClient'

// Asked when an app sends someone to sign out without proving they came from
// it, so a link on another site can't do it.
export function SignOutPage() {
  const user = useUser()
  const navigate = useNavigate()
  const logout = useMutation(AuthService.method.logout, {
    onSuccess: () => {
      queryClient.clear()
      navigate('/login', { replace: true, state: { signedOut: true } })
    },
  })

  if (!user) return <Navigate to="/login" replace state={{ signedOut: true }} />

  return (
    <PageContentBlock title="Sign out · Wisconsin AUV Auth" width="w-full max-w-sm">
      <div className="grid grid-cols-1 gap-6">
        <div className="mb-2 space-y-2 text-center">
          <Heading>Sign out?</Heading>
          <Text>
            You’re signed in as <Strong>{user.email}</Strong>.
          </Text>
        </div>
        <FormError title="We couldn’t sign you out" error={logout.error} />
        <div className="grid gap-3">
          <Button onClick={() => logout.mutate({})} disabled={logout.isPending}>
            Sign out
          </Button>
          <Button outline to="/">
            Stay signed in
          </Button>
        </div>
      </div>
    </PageContentBlock>
  )
}
