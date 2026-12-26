import { useMutation } from '@connectrpc/connect-query'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError } from '@wisconsin-auv/ui/Callout'
import { Field, Label } from '@wisconsin-auv/ui/Fieldset'
import { Heading } from '@wisconsin-auv/ui/Heading'
import { Input } from '@wisconsin-auv/ui/Input'
import LoadingSpinner from '@wisconsin-auv/ui/LoadingSpinner'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { Strong, Text, TextButton } from '@wisconsin-auv/ui/Text'
import { flash } from '@wisconsin-auv/ui/flash'
import { useEffect, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router'
import { CODE_LENGTH, CodeInput } from '@/components/auth/CodeInput'
import { ResendCode } from '@/components/auth/ResendCode'
import { useCodeSubmit } from '@/components/auth/useCodeSubmit'
import { Swap } from '@/components/auth/Swap'
import { useStep } from '@/components/auth/useStep'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { refreshSession, useUser, withNext } from '@/lib/auth'
import { queryClient } from '@/lib/queryClient'

export function VerifyEmailPage() {
  const user = useUser()
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const { step, goTo, back } = useStep<'code' | 'email'>('code')
  const editing = step === 'email'
  const [email, setEmail] = useState('')
  const emailRef = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (editing) emailRef.current?.focus()
  }, [editing])

  const send = useMutation(AuthService.method.sendVerificationCode)
  const resend = useMutation(AuthService.method.sendVerificationCode, {
    onSuccess: () => {
      flash.success('Code sent')
      entry.inputRef.current?.focus()
    },
  })
  const verify = useMutation(AuthService.method.verifyEmail)
  const entry = useCodeSubmit((code) => verify.mutateAsync({ code }), refreshSession)
  const update = useMutation(AuthService.method.updateProfile, {
    onSuccess: async () => {
      back()
      entry.setCode('')
      await refreshSession()
    },
  })
  const logout = useMutation(AuthService.method.logout, {
    onSuccess: () => {
      queryClient.clear()
      navigate(withNext('/login', params))
    },
  })

  // Sends a code only when there is no live one, so reloading the page
  // doesn't invalidate the code already in the inbox.
  const { mutate: sendCode } = send
  useEffect(() => {
    sendCode({})
  }, [sendCode])

  if (!user) return null
  const target = user.pendingEmail || user.email

  if (editing) {
    return (
      <Swap step={step}>
        <PageContentBlock title="Verify your email · Wisconsin AUV Auth" width="w-full max-w-sm">
          <form
            className="grid grid-cols-1 gap-6"
            onSubmit={(e) => {
              e.preventDefault()
              update.mutate({ name: user.name, username: user.username, email })
            }}
          >
            <Heading className="mb-2 text-center text-balance">Change your email</Heading>
            <FormError title="We couldn’t change your email" error={update.error} />
            <Field>
              <Label>Email</Label>
              <Input
                ref={emailRef}
                type="email"
                name="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                autoComplete="email"
                required
              />
            </Field>
            <Button type="submit" className="w-full" disabled={update.isPending}>
              Send code
            </Button>
            <TextButton onClick={back}>Back</TextButton>
          </form>
        </PageContentBlock>
      </Swap>
    )
  }

  return (
    <Swap step={step}>
      <PageContentBlock title="Verify your email · Wisconsin AUV Auth" width="w-full max-w-sm">
        <form
          className="grid grid-cols-1 gap-6"
          onSubmit={(e) => {
            e.preventDefault()
            void entry.submit()
          }}
        >
          <div className="mb-2 space-y-2 text-center">
            <Heading>Verify your email</Heading>
            <Text className="text-pretty break-words">
              Enter the code sent to <Strong>{target}</Strong>. It works for 10 minutes.
            </Text>
          </div>
          <FormError
            title={verify.error ? 'We couldn’t verify your email' : 'We couldn’t send a code'}
            error={verify.error ?? resend.error ?? send.error}
          />
          <FormError title="We couldn’t sign you out" error={logout.error} />
          <Field>
            <Label>Code</Label>
            <CodeInput
              inputRef={entry.inputRef}
              shake={entry.shake}
              value={entry.code}
              onChange={entry.autoSubmit}
            />
          </Field>
          <Button
            type="submit"
            className="w-full"
            disabled={entry.code.length !== CODE_LENGTH || entry.submitting}
          >
            {entry.submitting ? (
              <>
                <LoadingSpinner className="my-1 size-4" />
                <span className="sr-only">Verifying</span>
              </>
            ) : (
              'Verify'
            )}
          </Button>
          <div className="flex justify-between">
            <ResendCode
              onResend={() => {
                verify.reset()
                send.reset()
                return resend.mutateAsync({ resend: true })
              }}
            />
            <TextButton
              onClick={() => {
                setEmail(target)
                goTo('email')
              }}
            >
              Change email
            </TextButton>
          </div>
          <TextButton onClick={() => logout.mutate({})} disabled={logout.isPending}>
            Sign out
          </TextButton>
        </form>
      </PageContentBlock>
    </Swap>
  )
}
