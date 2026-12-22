import { useMutation, useQuery } from '@connectrpc/connect-query'
import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { SlackButton } from '@/components/auth/SlackButton'
import { PasswordInput } from '@/components/PasswordInput'
import { Button } from '@/components/ui/Button'
import { FormError } from '@/components/ui/Callout'
import { Description, Field, Label } from '@/components/ui/Fieldset'
import { Heading } from '@/components/ui/Heading'
import { Input } from '@/components/ui/Input'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import PageContentBlock from '@/components/ui/PageContentBlock'
import { Strong, Text, TextLink } from '@/components/ui/Text'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { InviteService } from '@/gen/wisconsinauv/auth/v1/invite_pb'
import { refreshSession, useSession, withNext } from '@/lib/auth'
import { usePasswordCheck } from '@/lib/password'

export function RegisterPage() {
  const { data } = useSession()
  const [params] = useSearchParams()
  const invite = params.get('invite') ?? ''
  const checked = useQuery(
    InviteService.method.checkInvite,
    { token: invite },
    { enabled: invite !== '' },
  )
  const [form, setForm] = useState({ name: '', username: '', email: '', password: '' })
  const [prefilled, setPrefilled] = useState(false)
  if (!prefilled && checked.data?.email) {
    setPrefilled(true)
    setForm((f) => ({ ...f, email: checked.data.email }))
  }
  const check = usePasswordCheck(form.password, [form.name, form.username, form.email])
  const register = useMutation(AuthService.method.register, {
    onSuccess: () => refreshSession(),
  })
  const set = (key: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setForm((f) => ({ ...f, [key]: e.target.value }))

  const signInLink = (
    <Text className="text-center">
      Already have an account?{' '}
      <TextLink to={withNext('/login', params)}>
        <Strong>Sign in</Strong>
      </TextLink>
    </Text>
  )

  if (invite && checked.isPending) {
    return (
      <div className="flex justify-center py-16">
        <LoadingSpinner />
      </div>
    )
  }

  if (invite && !checked.data?.valid) {
    return (
      <PageContentBlock title="Sign up · Wisconsin AUV Auth" width="w-full max-w-sm">
        <div className="grid grid-cols-1 gap-6">
          <div className="mb-2 space-y-2 text-center">
            <Heading>This invite has expired</Heading>
            <Text>Ask an admin for a new link.</Text>
          </div>
          {signInLink}
        </div>
      </PageContentBlock>
    )
  }

  if (!invite && !data?.signupEnabled && !data?.approvedSignupOpen) {
    return (
      <PageContentBlock title="Sign up · Wisconsin AUV Auth" width="w-full max-w-sm">
        <div className="grid grid-cols-1 gap-6">
          <div className="mb-2 space-y-2 text-center">
            <Heading>Sign-up is closed</Heading>
            <Text>Ask an admin for an invite.</Text>
          </div>
          {data?.slackEnabled && <SlackButton label="Continue with Slack" />}
          {signInLink}
        </div>
      </PageContentBlock>
    )
  }

  // An invite or an approved email can be at any domain.
  const domain = !invite && data?.signupEnabled && data.signupEmailDomain

  return (
    <PageContentBlock title="Sign up · Wisconsin AUV Auth" width="w-full max-w-sm">
      <form
        className="grid grid-cols-1 gap-6"
        onSubmit={(e) => {
          e.preventDefault()
          register.mutate({ ...form, inviteToken: invite })
        }}
      >
        <Heading className="mb-2 text-center text-balance">
          Create your Wisconsin AUV account
        </Heading>
        <FormError error={register.error} />
        <Field>
          <Label>Name</Label>
          <Input
            name="name"
            value={form.name}
            onChange={set('name')}
            autoComplete="name"
            required
            maxLength={100}
          />
        </Field>
        <Field>
          <Label>Username</Label>
          <Input
            name="username"
            value={form.username}
            onChange={set('username')}
            autoComplete="username"
            required
            minLength={2}
            maxLength={32}
            pattern="[A-Za-z0-9][A-Za-z0-9_.\-]*"
          />
        </Field>
        <Field>
          <Label>Email</Label>
          {domain && <Description>Use your @{domain} email.</Description>}
          <Input
            type="email"
            name="email"
            value={form.email}
            onChange={set('email')}
            autoComplete="email"
            required
          />
        </Field>
        <Field>
          <Label>Password</Label>
          <PasswordInput
            value={form.password}
            onChange={(password) => setForm((f) => ({ ...f, password }))}
            check={check}
            placement="right"
          />
        </Field>
        <Button type="submit" className="w-full" disabled={register.isPending || !check.ok}>
          Create account
        </Button>
        {data?.slackEnabled && (
          <SlackButton label="Continue with Slack" invite={invite || undefined} />
        )}
        {signInLink}
      </form>
    </PageContentBlock>
  )
}
