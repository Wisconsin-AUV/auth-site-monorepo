import { Code, ConnectError } from '@connectrpc/connect'
import { useMutation } from '@connectrpc/connect-query'
import { EnvelopeIcon, FingerPrintIcon } from '@heroicons/react/24/outline'
import { Button } from '@wisconsin-auv/ui/Button'
import { Callout, FormError } from '@wisconsin-auv/ui/Callout'
import { Field, Label, LabelRow } from '@wisconsin-auv/ui/Fieldset'
import { Heading } from '@wisconsin-auv/ui/Heading'
import { Input } from '@wisconsin-auv/ui/Input'
import LoadingSpinner from '@wisconsin-auv/ui/LoadingSpinner'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { Strong, Text, TextButton } from '@wisconsin-auv/ui/Text'
import { flash } from '@wisconsin-auv/ui/flash'
import { AnimatePresence } from 'motion/react'
import * as m from 'motion/react-m'
import { useEffect, useRef, useState } from 'react'
import { useLocation, useSearchParams } from 'react-router'
import { CODE_LENGTH, CodeInput } from '@/components/auth/CodeInput'
import { ResendCode } from '@/components/auth/ResendCode'
import { useCodeSubmit } from '@/components/auth/useCodeSubmit'
import { usePasskeySignIn } from '@/components/auth/usePasskeySignIn'
import { useStep } from '@/components/auth/useStep'
import { LastUsedBadge } from '@/components/auth/LastUsedBadge'
import { OrDivider } from '@/components/auth/OrDivider'
import {
  atLeastContinue,
  besidePassword,
  besidePasswordNoGap,
  CONTINUE_MS,
  revealPassword,
} from '@/components/auth/motion'
import { SlackButton } from '@/components/auth/SlackButton'
import { BigLink } from '@/components/auth/BigLink'
import { Swap } from '@/components/auth/Swap'
import { PasswordInput } from '@/components/PasswordInput'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { lastLoginMethod, refreshSession, useSession, useWaitingApp, withNext } from '@/lib/auth'
import { passkeysWork, usedPasskeyName } from '@/lib/passkeys'
import { signInError } from '@/lib/signInError'

export function LoginPage() {
  const { data } = useSession()
  const [params, setParams] = useSearchParams()
  const { app } = useWaitingApp(params)
  const signedOut = useLocation().state?.signedOut === true
  const [login, setLogin] = useState(params.get('login') ?? '')
  const [password, setPassword] = useState('')

  const { step: historyStep, goTo, back } = useStep<'login' | 'password' | 'code'>('login')
  // Who each later step was opened for, so the browser's Forward button can't
  // show it for someone else.
  const [passwordFor, setPasswordFor] = useState('')
  const [codeFor, setCodeFor] = useState('')
  const openedFor = { login, password: passwordFor, code: codeFor }[historyStep]
  const step = login && openedFor === login ? historyStep : 'login'
  const [codeAfterPassword, setCodeAfterPassword] = useState(false)
  const [continuing, setContinuing] = useState(false)
  const [error, setError] = useState<{ title: string; error: unknown } | null>(() => {
    const slack = signInError(params.get('error'))
    return slack ? { title: 'We couldn’t sign you in with Slack', error: slack } : null
  })
  const [wrong, setWrong] = useState(false)
  const [shake, setShake] = useState(0)
  const [lastUsed] = useState(lastLoginMethod)
  const loginRef = useRef<HTMLInputElement>(null)
  const passwordRef = useRef<HTMLInputElement>(null)
  const passkeyRef = useRef<HTMLButtonElement>(null)

  const signIn = useMutation(AuthService.method.login, {
    onSuccess: () => refreshSession(),
    onError: (err) => {
      setError({ title: 'We couldn’t sign you in', error: err })
      // Anything else, like a lost connection, doesn't mean the password is wrong.
      if (ConnectError.from(err).code !== Code.Unauthenticated) return
      setWrong(true)
      setShake((n) => n + 1)
      passwordRef.current?.select()
    },
  })

  const requestCode = useMutation(AuthService.method.requestSignInCode)
  const [sendingCode, setSendingCode] = useState(false)

  async function emailCode() {
    if (!loginRef.current?.reportValidity()) return
    setSendingCode(true)
    try {
      await atLeastContinue(requestCode.mutateAsync({ login }))
      setError(null)
      setCodeFor(login)
      setCodeAfterPassword(step === 'password')
      goTo('code')
    } catch (err) {
      setError({ title: 'We couldn’t send a code', error: err })
    } finally {
      setSendingCode(false)
    }
  }

  useEffect(() => {
    if (!params.has('error')) return
    setParams(
      (p) => {
        p.delete('error')
        return p
      },
      { replace: true },
    )
  }, [params, setParams])

  useEffect(() => {
    if (!continuing) return
    const t = setTimeout(() => {
      setContinuing(false)
      setPasswordFor(login)
      goTo('password')
    }, CONTINUE_MS)
    return () => clearTimeout(t)
  }, [continuing, login, goTo])

  // Also runs when the browser's Back button changes the step.
  const [shownStep, setShownStep] = useState(step)
  if (step !== shownStep) {
    setShownStep(step)
    setError(null)
    setWrong(false)
    if (step === 'login') setPassword('')
  }
  useEffect(() => {
    if (step === 'password') passwordRef.current?.focus()
    else (passkeyRef.current ?? loginRef.current)?.focus()
  }, [step])

  const passkey = usePasskeySignIn({
    suggest: step === 'login',
    onError: (message) =>
      setError(
        message ? { title: 'We couldn’t sign you in with a passkey', error: message } : null,
      ),
  })
  const passkeyFirst = lastUsed === 'passkey' && passkeysWork()

  const onPasswordStep = step === 'password'
  const slack = data?.slackEnabled && !onPasswordStep
  const offerPasskey = passkeysWork() && !passkeyFirst
  if (step === 'code') {
    return (
      <Swap step="code">
        <CodeSignIn
          login={login}
          onUsePassword={() => {
            if (codeAfterPassword) return back()
            setPasswordFor(login)
            goTo('password', { replace: true })
          }}
        />
      </Swap>
    )
  }

  return (
    <Swap step="form">
      <PageContentBlock title="Sign in · Wisconsin AUV Auth" width="w-full max-w-sm">
        <form
          className="relative flex flex-col gap-6"
          onSubmit={(e) => {
            e.preventDefault()
            if (!onPasswordStep) {
              setError(null)
              setContinuing(true)
              return
            }
            signIn.mutate({ login, password })
          }}
        >
          <div className="mb-2 space-y-2 text-center">
            <Heading className="text-balance break-words">
              {app && !app.internal ? `Sign in to ${app.name}` : 'Sign in'}
            </Heading>
            <Text>
              {params.has('again') ? 'Sign in again to continue' : 'Use your Wisconsin AUV account'}
            </Text>
          </div>
          <AnimatePresence initial={false}>
            {signedOut && !error && !onPasswordStep && (
              <m.div key="signed-out" {...besidePassword}>
                <Callout type="success">You’re signed out.</Callout>
              </m.div>
            )}
          </AnimatePresence>
          {error && <FormError {...error} />}
          <AnimatePresence initial={false}>
            {passkeyFirst && !onPasswordStep && (
              <m.div key="passkey" {...besidePassword} className="grid grid-cols-1 gap-6">
                <PasskeyButton ref={passkeyRef} {...passkey} lastUsed />
                <OrDivider />
              </m.div>
            )}
          </AnimatePresence>
          <Field>
            <LabelRow action={onPasswordStep && <TextButton onClick={back}>Change</TextButton>}>
              Username or email
            </LabelRow>
            <Input
              ref={loginRef}
              name="username"
              value={login}
              onChange={(e) => setLogin(e.target.value)}
              // Browsers suggest passkeys here too, but only if this ends with webauthn.
              autoComplete="username webauthn"
              required
              readOnly={onPasswordStep}
              tabIndex={onPasswordStep ? -1 : undefined}
            />
          </Field>
          <AnimatePresence initial={false}>
            {onPasswordStep && (
              <m.div key="password" {...revealPassword}>
                <Field>
                  <LabelRow
                    action={
                      data?.emailCodesEnabled && (
                        <BigLink
                          to={withNext('/reset-password', params, { login })}
                          className="text-base/6 sm:text-sm/6"
                        >
                          Forgot password?
                        </BigLink>
                      )
                    }
                  >
                    Password
                  </LabelRow>
                  <PasswordInput
                    inputRef={passwordRef}
                    value={password}
                    onChange={(v) => {
                      setPassword(v)
                      setWrong(false)
                    }}
                    invalid={wrong}
                    shake={shake}
                  />
                </Field>
              </m.div>
            )}
          </AnimatePresence>
          <div className="relative">
            <Button
              type="submit"
              className="w-full"
              disabled={signIn.isPending || continuing}
              {...buttonLook(passkeyFirst && !onPasswordStep)}
            >
              {signIn.isPending || continuing ? (
                <>
                  <LoadingSpinner className="my-1 size-4" />
                  <span className="sr-only">Signing in</span>
                </>
              ) : onPasswordStep ? (
                'Sign in'
              ) : (
                'Continue'
              )}
            </Button>
            {lastUsed === 'password' && <LastUsedBadge />}
          </div>
          <AnimatePresence initial={false}>
            {(slack || data?.emailCodesEnabled || (offerPasskey && !onPasswordStep)) && (
              <m.div key="other" {...besidePassword} className="grid grid-cols-1 gap-6">
                {!(passkeyFirst && !onPasswordStep) && <OrDivider />}
                <div>
                  <AnimatePresence initial={false}>
                    {offerPasskey && !onPasswordStep && (
                      <m.div key="passkey" {...besidePasswordNoGap}>
                        <div className={slack || data?.emailCodesEnabled ? 'pb-3' : undefined}>
                          <PasskeyButton outline {...passkey} />
                        </div>
                      </m.div>
                    )}
                    {slack && (
                      <m.div key="slack" {...besidePasswordNoGap}>
                        <div className={data.emailCodesEnabled ? 'pb-3' : undefined}>
                          <SlackButton
                            label="Continue with Slack"
                            lastUsed={lastUsed === 'slack'}
                          />
                        </div>
                      </m.div>
                    )}
                  </AnimatePresence>
                  {data?.emailCodesEnabled && (
                    <div className="relative">
                      <Button
                        type="button"
                        outline
                        className="w-full"
                        onClick={emailCode}
                        disabled={sendingCode}
                      >
                        {sendingCode ? (
                          <>
                            <LoadingSpinner className="my-1 size-4" />
                            <span className="sr-only">Sending code</span>
                          </>
                        ) : (
                          <>
                            <EnvelopeIcon data-slot="icon" />
                            Email sign-in code
                          </>
                        )}
                      </Button>
                      {lastUsed === 'code' && <LastUsedBadge />}
                    </div>
                  )}
                </div>
              </m.div>
            )}
            {(data?.signupEnabled || data?.approvedSignupOpen) && !onPasswordStep && (
              <m.div key="sign-up" {...besidePassword}>
                <Text className="text-center">
                  Don’t have an account?{' '}
                  <BigLink to={withNext('/register', params)}>
                    <Strong>Sign up</Strong>
                  </BigLink>
                </Text>
              </m.div>
            )}
          </AnimatePresence>
        </form>
      </PageContentBlock>
    </Swap>
  )
}

function buttonLook(outline: boolean) {
  return outline ? { outline: true as const } : { color: 'dark/zinc' as const }
}

function PasskeyButton({
  ref,
  signIn,
  waiting,
  lastUsed = false,
  outline = false,
}: ReturnType<typeof usePasskeySignIn> & {
  ref?: React.Ref<HTMLElement>
  lastUsed?: boolean
  outline?: boolean
}) {
  const [name] = useState(usedPasskeyName)
  return (
    <div className="relative">
      <Button
        ref={ref}
        type="button"
        className="w-full"
        onClick={() => void signIn()}
        disabled={waiting}
        {...buttonLook(outline)}
      >
        {waiting ? (
          <>
            <LoadingSpinner className="my-1 size-4 shrink-0 self-center" />
            Waiting for {name ?? 'your passkey'}…
          </>
        ) : (
          <>
            <FingerPrintIcon data-slot="icon" />
            Sign in with {name ?? 'a passkey'}
          </>
        )}
      </Button>
      {lastUsed && <LastUsedBadge />}
    </div>
  )
}

function CodeSignIn({ login, onUsePassword }: { login: string; onUsePassword: () => void }) {
  const signIn = useMutation(AuthService.method.signInWithCode)
  const entry = useCodeSubmit((code) => signIn.mutateAsync({ login, code }), refreshSession)
  const resend = useMutation(AuthService.method.requestSignInCode, {
    onSuccess: () => {
      flash.success('Code requested')
      entry.inputRef.current?.focus()
    },
  })

  return (
    <PageContentBlock title="Sign in · Wisconsin AUV Auth" width="w-full max-w-sm">
      <form
        className="grid grid-cols-1 gap-6"
        onSubmit={(e) => {
          e.preventDefault()
          void entry.submit()
        }}
      >
        <div className="mb-2 space-y-2 text-center">
          <Heading>Check your email</Heading>
          <Text className="text-pretty break-words">
            If <Strong>{login}</Strong> has an account, we emailed it a code. It works for 10
            minutes.
          </Text>
        </div>
        <FormError
          title={signIn.error ? 'We couldn’t sign you in' : 'We couldn’t send a new code'}
          error={signIn.error ?? resend.error}
        />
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
              <span className="sr-only">Signing in</span>
            </>
          ) : (
            'Sign in'
          )}
        </Button>
        <div className="flex justify-between">
          <ResendCode
            onResend={() => {
              signIn.reset()
              return resend.mutateAsync({ login })
            }}
          />
          <TextButton onClick={onUsePassword}>Use password</TextButton>
        </div>
      </form>
    </PageContentBlock>
  )
}
