import type { ConnectError } from '@connectrpc/connect'
import { useMutation, useQuery } from '@connectrpc/connect-query'
import type { UseQueryResult } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { OrDivider } from '@/components/auth/OrDivider'
import { SlackButton } from '@/components/auth/SlackButton'
import { BigLink } from '@/components/auth/BigLink'
import { Swap } from '@/components/auth/Swap'
import { PasswordInput } from '@/components/PasswordInput'
import { Button } from '@/components/ui/Button'
import { FormError } from '@/components/ui/Callout'
import { Description, Field, Label, LabelRow } from '@/components/ui/Fieldset'
import { Heading } from '@/components/ui/Heading'
import { Input } from '@/components/ui/Input'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import PageContentBlock from '@/components/ui/PageContentBlock'
import { Strong, Text } from '@/components/ui/Text'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { type CheckInviteResponse, InviteService } from '@/gen/wisconsinauv/auth/v1/invite_pb'
import { refreshSession, useSession, withNext } from '@/lib/auth'
import { errorMessage } from '@/lib/errors'
import { fieldOf, type SignupField } from '@/lib/signupError'
import { usePasswordCheck } from '@/lib/password'

export function RegisterPage() {
  const [params] = useSearchParams()
  const invite = params.get('invite') ?? ''
  const checked = useQuery(
    InviteService.method.checkInvite,
    { token: invite },
    { enabled: invite !== '' },
  )

  return (
    <Swap step={checked.status}>
      <Register invite={invite} checked={checked} />
    </Swap>
  )
}

function Register({
  invite,
  checked,
}: {
  invite: string
  checked: UseQueryResult<CheckInviteResponse, ConnectError>
}) {
  const { data } = useSession()
  const [params] = useSearchParams()
  const [form, setForm] = useState({ name: '', username: '', email: '', password: '' })
  const [prefilled, setPrefilled] = useState(false)
  if (!prefilled && checked.data?.email) {
    setPrefilled(true)
    setForm((f) => ({ ...f, email: checked.data.email }))
  }
  const check = usePasswordCheck(form.password, [form.name, form.username, form.email])
  const register = useMutation(AuthService.method.register, {
    onSuccess: () => refreshSession(),
    onError: (err) => {
      const field = fieldOf(err)
      if (field) inputs.current[field]?.focus()
    },
  })
  const inputs = useRef<Partial<Record<SignupField, HTMLInputElement | null>>>({})
  const [weak, setWeak] = useState(false)
  const ready = !invite || checked.data?.valid
  useEffect(() => {
    if (ready) inputs.current.name?.focus()
  }, [ready])
  const badField = fieldOf(register.error)
  const errorOf = (field: SignupField) =>
    badField === field ? errorMessage(register.error) : undefined

  function change(key: SignupField, value: string) {
    setForm((f) => ({ ...f, [key]: value }))
    if (badField === key) register.reset()
  }
  const input = (key: SignupField) => ({
    ref: (el: HTMLInputElement | null) => {
      inputs.current[key] = el
    },
    name: key,
    value: form[key],
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => change(key, e.target.value),
    required: true,
  })

  const signInLink = (
    <Text className="text-center">
      Already have an account?{' '}
      <BigLink to={withNext('/login', params)}>
        <Strong>Sign in</Strong>
      </BigLink>
    </Text>
  )

  if (invite && checked.isPending) {
    return (
      <div className="flex justify-center py-16">
        <LoadingSpinner />
      </div>
    )
  }

  if (checked.error) {
    return (
      <PageContentBlock title="Sign up · Wisconsin AUV Auth" width="w-full max-w-sm">
        <div className="grid grid-cols-1 gap-6">
          <div className="mb-2 space-y-2 text-center">
            <Heading>We couldn’t check your invite</Heading>
            <Text>Your invite may still be good. {errorMessage(checked.error)}</Text>
          </div>
          <Button className="w-full" onClick={() => checked.refetch()}>
            Try again
          </Button>
          {signInLink}
        </div>
      </PageContentBlock>
    )
  }

  if (invite && !checked.data?.valid) {
    return (
      <PageContentBlock title="Sign up · Wisconsin AUV Auth" width="w-full max-w-sm">
        <div className="grid grid-cols-1 gap-6">
          <div className="mb-2 space-y-2 text-center">
            <Heading>This invite doesn’t work anymore</Heading>
            <Text>It expired, was used up, or was cancelled. Ask an admin for a new one.</Text>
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
            <Text>Only people with an invite can sign up right now. Ask an admin for one.</Text>
          </div>
          {data?.slackEnabled && (
            <>
              <OrDivider />
              <SlackButton label="Continue with Slack" />
            </>
          )}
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
          if (!check.ok) {
            setWeak(true)
            inputs.current.password?.focus()
            return
          }
          register.mutate({ ...form, inviteToken: invite })
        }}
      >
        <Heading className="mb-2 text-center text-balance">
          Create your Wisconsin AUV account
        </Heading>
        <FormError
          title="We couldn’t create your account"
          error={badField ? null : register.error}
        />
        <Field error={errorOf('name')}>
          <Label>Name</Label>
          <Input {...input('name')} autoComplete="name" maxLength={100} />
        </Field>
        <Field error={errorOf('username')}>
          <Label>Username</Label>
          <Input
            {...input('username')}
            autoComplete="username"
            autoCapitalize="none"
            minLength={2}
            maxLength={32}
            pattern="[A-Za-z0-9][A-Za-z0-9_.\-]*"
          />
        </Field>
        <Field error={errorOf('email')}>
          <LabelRow
            action={
              domain && <Description className="font-normal">Use your @{domain} email</Description>
            }
          >
            Email
          </LabelRow>
          <Input {...input('email')} type="email" autoComplete="email" />
        </Field>
        <Field error={errorOf('password')}>
          <Label>Password</Label>
          <PasswordInput
            inputRef={input('password').ref}
            value={form.password}
            onChange={(password) => change('password', password)}
            invalid={weak && !check.ok}
            check={check}
            placement="right"
          />
        </Field>
        <Button type="submit" className="w-full" disabled={register.isPending}>
          Create account
        </Button>
        {data?.slackEnabled && (
          <>
            <OrDivider /> <SlackButton label="Continue with Slack" invite={invite || undefined} />
          </>
        )}
        {signInLink}
      </form>
    </PageContentBlock>
  )
}
