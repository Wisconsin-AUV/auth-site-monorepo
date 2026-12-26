import { ConnectError } from '@connectrpc/connect'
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
import { useSearchParams } from 'react-router'
import { CODE_LENGTH, CodeInput } from '@/components/auth/CodeInput'
import { ResendCode } from '@/components/auth/ResendCode'
import { useCodeSubmit } from '@/components/auth/useCodeSubmit'
import { Swap } from '@/components/auth/Swap'
import { useStep } from '@/components/auth/useStep'
import { atLeastContinue } from '@/components/auth/motion'
import { BigLink } from '@/components/auth/BigLink'
import { PasswordInput } from '@/components/PasswordInput'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { refreshSession, useSession, withNext } from '@/lib/auth'
import { usePasswordCheck } from '@/lib/password'

export function ResetPasswordPage() {
  const { data } = useSession()
  const [params] = useSearchParams()
  const [login, setLogin] = useState(params.get('login') ?? '')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const steps = useStep<'request' | 'code' | 'password'>('request')
  // Who a code was last asked for, so going forward can't skip asking for one.
  const [codeFor, setCodeFor] = useState('')
  // The code that was right, which choosing a password needs.
  const [goodCode, setGoodCode] = useState('')
  let step = steps.step
  if (step === 'password' && !goodCode) step = 'code'
  if (!login || codeFor !== login) step = 'request'
  const check = usePasswordCheck(password, [login])
  const loginRef = useRef<HTMLInputElement>(null)
  const passwordRef = useRef<HTMLInputElement>(null)
  const confirmRef = useRef<HTMLInputElement>(null)
  const [weak, setWeak] = useState(false)
  useEffect(() => {
    if (step === 'request') loginRef.current?.focus()
    if (step === 'password') passwordRef.current?.focus()
  }, [step])
  const mismatch = confirm !== '' && confirm !== password

  const request = useMutation(AuthService.method.requestPasswordReset)
  const [sending, setSending] = useState(false)
  async function sendCode() {
    setSending(true)
    try {
      await atLeastContinue(request.mutateAsync({ login }))
      setCodeFor(login)
      setGoodCode('')
      steps.goTo('code')
    } catch {
      // Shown from request.error.
    } finally {
      setSending(false)
    }
  }
  const resend = useMutation(AuthService.method.requestPasswordReset, {
    onSuccess: () => {
      flash.success('Code requested')
      entry.inputRef.current?.focus()
    },
  })

  const reset = useMutation(AuthService.method.resetPassword)
  const checkCode = useMutation(AuthService.method.checkResetCode)
  const entry = useCodeSubmit(
    async (code) => {
      await checkCode.mutateAsync({ login, code })
      setGoodCode(code)
    },
    () => {
      reset.reset()
      steps.goTo('password')
    },
  )

  const [resetting, setResetting] = useState(false)
  async function resetPassword() {
    if (!check.ok) {
      setWeak(true)
      passwordRef.current?.focus()
      return
    }
    if (mismatch) {
      confirmRef.current?.focus()
      return
    }
    setResetting(true)
    try {
      await atLeastContinue(reset.mutateAsync({ login, code: goodCode, newPassword: password }))
      // A new session cookie is set, so the auth layout moves on to the app.
      await refreshSession()
    } catch (err) {
      // The code ran out while choosing a password, so ask for it again.
      if (err instanceof ConnectError && err.rawMessage === BAD_CODE) {
        entry.setCode('')
        setGoodCode('')
        steps.back()
      }
    } finally {
      setResetting(false)
    }
  }

  const signInLink = (
    <Text className="text-center">
      <BigLink to={withNext('/login', params)}>
        <Strong>Back to sign in</Strong>
      </BigLink>
    </Text>
  )

  if (!data?.emailCodesEnabled) {
    return (
      <PageContentBlock title="Reset password · Wisconsin AUV Auth" width="w-full max-w-sm">
        <div className="grid grid-cols-1 gap-6">
          <div className="mb-2 space-y-2 text-center">
            <Heading>Password reset is off</Heading>
            <Text>Ask an admin to set a new password for you.</Text>
          </div>
          {signInLink}
        </div>
      </PageContentBlock>
    )
  }

  if (step === 'request') {
    return (
      <Swap step={step}>
        <PageContentBlock title="Reset password · Wisconsin AUV Auth" width="w-full max-w-sm">
          <form
            className="grid grid-cols-1 gap-6"
            onSubmit={(e) => {
              e.preventDefault()
              void sendCode()
            }}
          >
            <Heading className="mb-2 text-center text-balance">Reset your password</Heading>
            <FormError title="We couldn’t send a code" error={request.error} />
            <Field>
              <Label>Username or email</Label>
              <Input
                ref={loginRef}
                name="username"
                value={login}
                onChange={(e) => setLogin(e.target.value)}
                autoComplete="username"
                required
              />
            </Field>
            <Button type="submit" className="w-full" disabled={sending}>
              <Spinning when={sending} label="Sending code">
                Send code
              </Spinning>
            </Button>
            {signInLink}
          </form>
        </PageContentBlock>
      </Swap>
    )
  }

  return (
    <Swap step={step}>
      <PageContentBlock title="Reset password · Wisconsin AUV Auth" width="w-full max-w-sm">
        <form
          className="grid grid-cols-1 gap-6"
          onSubmit={(e) => {
            e.preventDefault()
            if (step === 'code') void entry.submit()
            else void resetPassword()
          }}
        >
          <div className="mb-2 space-y-2 text-center">
            <Heading>Reset your password</Heading>
            <Text className="text-pretty break-words">
              {step === 'code' ? (
                <>
                  If <Strong>{login}</Strong> has an account, we emailed it a code. It works for 10
                  minutes.
                </>
              ) : (
                <>
                  Choose a new password for <Strong>{login}</Strong>.
                </>
              )}
            </Text>
          </div>
          <FormError
            title={
              reset.error
                ? 'We couldn’t reset your password'
                : checkCode.error
                  ? 'We couldn’t accept that code'
                  : 'We couldn’t send a new code'
            }
            error={reset.error ?? checkCode.error ?? resend.error}
          />
          <input
            type="text"
            name="username"
            autoComplete="username"
            value={login}
            readOnly
            hidden
          />
          {step === 'code' ? (
            <>
              <Field>
                <Label>Code</Label>
                <CodeInput
                  inputRef={entry.inputRef}
                  value={entry.code}
                  onChange={entry.autoSubmit}
                  shake={entry.shake}
                />
              </Field>
              <Button
                type="submit"
                className="w-full"
                disabled={entry.code.length !== CODE_LENGTH || entry.submitting}
              >
                <Spinning when={entry.submitting} label="Checking code">
                  Continue
                </Spinning>
              </Button>
              <div className="flex justify-between">
                <ResendCode
                  onResend={() => {
                    checkCode.reset()
                    reset.reset()
                    return resend.mutateAsync({ login })
                  }}
                />
                <TextButton
                  onClick={() => {
                    entry.setCode('')
                    steps.back()
                  }}
                >
                  Change account
                </TextButton>
              </div>
            </>
          ) : (
            <>
              <Field>
                <Label>New password</Label>
                <PasswordInput
                  inputRef={passwordRef}
                  invalid={weak && !check.ok}
                  value={password}
                  onChange={setPassword}
                  check={check}
                  placement="right"
                />
              </Field>
              <Field error={mismatch ? 'Passwords do not match' : undefined}>
                <Label>Confirm new password</Label>
                <PasswordInput
                  inputRef={confirmRef}
                  value={confirm}
                  onChange={setConfirm}
                  name="confirm-password"
                  autoComplete="new-password"
                  invalid={mismatch}
                />
              </Field>
              <Button type="submit" className="w-full" disabled={resetting}>
                <Spinning when={resetting} label="Resetting password">
                  Reset password
                </Spinning>
              </Button>
            </>
          )}
          {signInLink}
        </form>
      </PageContentBlock>
    </Swap>
  )
}

const BAD_CODE = 'that code is wrong or has expired. Check the newest email, or send a new code'

function Spinning({
  when,
  label,
  children,
}: {
  when: boolean
  label: string
  children: React.ReactNode
}) {
  if (!when) return children
  return (
    <>
      <LoadingSpinner className="my-1 size-4" />
      <span className="sr-only">{label}</span>
    </>
  )
}
