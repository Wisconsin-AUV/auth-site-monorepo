import { useMutation } from '@connectrpc/connect-query'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError } from '@wisconsin-auv/ui/Callout'
import { Heading } from '@wisconsin-auv/ui/Heading'
import LoadingSpinner from '@wisconsin-auv/ui/LoadingSpinner'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { Text, TextButton } from '@wisconsin-auv/ui/Text'
import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { type Mark, PasskeyHero, type SetupState, WaysPreview } from '@/components/auth/PasskeyArt'
import { Swap } from '@/components/auth/Swap'
import { usePasskeySupport } from '@/components/usePasskeySupport'
import { type Passkey, PasskeyKind, PasskeyService } from '@/gen/wisconsinauv/auth/v1/passkey_pb'
import { Leave } from '@/layouts/Leave'
import { appWaiting, safeNext, useSession } from '@/lib/auth'
import {
  onlyOffer,
  passkeyError,
  type PasskeySupport,
  rememberOffered,
  rememberPasskey,
  type Unlock,
  usedPasskeyName,
  wasReplaced,
} from '@/lib/passkeys'

interface Way {
  mark: Mark
  title: string
  about: string
  // What it's called in the list of ways to sign in, and what it takes.
  label: string
  takes: string
  action: string
  // While the device or password manager has its own prompt open.
  prompt: { title: string; about: string }
}

const unlocks: Record<Unlock, Way> = {
  'touch-id': {
    mark: 'fingerprint',
    title: 'Use Touch ID next time',
    about: 'Sign in with a touch instead of a password. Your fingerprint stays on your Mac.',
    label: 'Touch ID',
    takes: 'One touch',
    action: 'Set up Touch ID',
    prompt: {
      title: 'Touch the sensor',
      about: 'You can also use your Mac’s password if it asks for it.',
    },
  },
  'face-id': {
    mark: 'face',
    title: 'Use Face\u00a0ID or Touch\u00a0ID next time',
    about: 'Sign in the way you unlock this device. Your face and fingerprint stay on it.',
    label: 'Face ID or Touch ID',
    takes: 'A look or a touch',
    action: 'Set it up',
    prompt: {
      title: 'Confirm it’s you',
      about: 'Your device will ask for your face, fingerprint, or passcode.',
    },
  },
  'windows-hello': {
    mark: 'face',
    title: 'Use Windows Hello next time',
    about: 'Sign in with your face, fingerprint, or PIN. They stay on this PC.',
    label: 'Windows Hello',
    takes: 'A look, touch, or PIN',
    action: 'Set up Windows Hello',
    prompt: {
      title: 'Confirm it’s you',
      about: 'Windows will ask for your face, fingerprint, or PIN.',
    },
  },
  'screen-lock': {
    mark: 'fingerprint',
    title: 'Use your screen lock next time',
    about: 'Sign in the way you unlock this device. Your face and fingerprint stay on it.',
    label: 'Screen lock',
    takes: 'Just unlock',
    action: 'Set it up',
    prompt: {
      title: 'Confirm it’s you',
      about: 'Your device will ask for your fingerprint, face, or PIN.',
    },
  },
}

const manager: Way = {
  mark: 'key',
  title: 'Skip the password next time',
  about: 'Save a passkey in your password manager, and it can sign you in anywhere you use it.',
  label: 'Password manager',
  takes: 'One click',
  action: 'Save a passkey',
  prompt: {
    title: 'Check your password manager',
    about: 'Save the passkey in its pop-up, or have it use your browser instead.',
  },
}

const elsewhere: Way = {
  mark: 'phone',
  title: 'Skip the password next time',
  about: 'Sign in by scanning a code with your phone, or with a security key.',
  label: 'Phone or security key',
  takes: 'A scan or a tap',
  action: 'Use a phone or security key',
  prompt: {
    title: 'Follow your browser’s steps',
    about: 'Scan the code with your phone, or plug in your security key.',
  },
}

function wayFor({ manager: hasManager, unlock }: PasskeySupport): Way {
  if (hasManager) return manager
  return unlock ? unlocks[unlock] : elsewhere
}

function useNext(): string {
  const { data } = useSession()
  const [params] = useSearchParams()
  return appWaiting(params) ?? (data?.idUrl ?? '') + safeNext(params.get('next'))
}

export function AddPasskeyPage() {
  const support = usePasskeySupport()
  const [leaving, setLeaving] = useState(false)
  const next = useNext()

  if (leaving) return <Leave to={next} />
  if (!support) return <LoadingSpinner />
  return (
    <PageContentBlock title="Add a passkey · Wisconsin AUV Auth" width="w-full max-w-md">
      <AddPasskey
        support={support}
        onLeave={() => {
          rememberOffered()
          setLeaving(true)
        }}
      />
    </PageContentBlock>
  )
}

function AddPasskey({ support, onLeave }: { support: PasskeySupport; onLeave: () => void }) {
  // Without add, they're here because they just signed in.
  const { data } = useSession()
  const asked = useSearchParams()[0].has('add')
  const main = wayFor(support)
  const [way, setWay] = useState(main)
  const [state, setState] = useState<SetupState>('ready')
  const [added, setAdded] = useState<Passkey>()
  const [error, setError] = useState<string | null>(null)
  const attempt = useRef(0)
  const { mutateAsync: start } = useMutation(PasskeyService.method.startPasskeySetup)
  const { mutateAsync: finish } = useMutation(PasskeyService.method.finishPasskeySetup)

  async function add(chosen: Way) {
    const mine = ++attempt.current
    const cancelled = () => mine !== attempt.current
    setError(null)
    setWay(chosen)
    setState('waiting')
    try {
      const [{ startRegistration }, { requestId, options }] = await Promise.all([
        import('@simplewebauthn/browser'),
        start({}),
      ])
      if (cancelled()) return
      const optionsJSON = JSON.parse(options)
      // A password manager shows its own choices, and only gets asked if it isn't ruled out.
      if (chosen !== manager) {
        const { authenticatorAttachment, hints } = onlyOffer(
          chosen === elsewhere ? 'elsewhere' : 'device',
        )
        optionsJSON.authenticatorSelection = {
          ...optionsJSON.authenticatorSelection,
          authenticatorAttachment,
        }
        optionsJSON.hints = hints
      }
      const credential = await startRegistration({ optionsJSON })
      if (cancelled()) return
      setState('saving')
      const { passkey } = await finish({ requestId, credential: JSON.stringify(credential) })
      rememberPasskey(passkey, credential.authenticatorAttachment)
      setAdded(passkey)
      setState('done')
    } catch (err) {
      if (cancelled()) return
      if (!wasReplaced(err)) setError(passkeyError(err))
      setWay(main)
      setState('ready')
    }
  }

  function cancel() {
    // Not every password manager closes its prompt when asked, so this doesn't wait for it.
    attempt.current++
    void import('@simplewebauthn/browser').then((h) => h.WebAuthnAbortService.cancelCeremony())
    setWay(main)
    setState('ready')
  }

  const onPhone = support.unlock === 'face-id' || support.unlock === 'screen-lock'
  const step = state === 'saving' ? 'waiting' : state
  return (
    <div className="grid grid-cols-1 gap-6">
      <PasskeyHero userId={data?.user?.id ?? ''} mark={way.mark} state={state} />
      {/* Every step keeps the first one's height, so the pictures stay put. */}
      <div className="mt-3 min-h-30 sm:min-h-22">
        <Swap step={step}>
          {step === 'ready' && <Words title={main.title} about={main.about} />}
          {step === 'waiting' && <Words {...way.prompt} focus />}
          {step === 'done' && <Words title="Passkey added" about={nextTime(added)} focus />}
        </Swap>
      </div>
      <WaysPreview
        mark={way.mark}
        label={way.label}
        value={way.takes}
        state={state}
        code={data?.emailCodesEnabled ?? false}
      />
      <FormError title="We couldn’t add a passkey" error={error} />
      <div className={main === elsewhere ? 'min-h-25 sm:min-h-9' : 'min-h-41 sm:min-h-19'}>
        <Swap step={step}>
          {step === 'ready' && (
            <div className="grid grid-cols-1 gap-4">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <Button onClick={() => void add(main)} className="sm:order-last">
                  {main.action}
                </Button>
                <Button outline onClick={onLeave}>
                  {asked ? 'Cancel' : 'Not now'}
                </Button>
              </div>
              {main !== elsewhere && (
                <TextButton onClick={() => void add(elsewhere)} className="justify-self-center">
                  {onPhone ? 'Use another device' : elsewhere.action}
                </TextButton>
              )}
            </div>
          )}
          {step === 'waiting' && (
            <Button outline onClick={cancel} disabled={state === 'saving'} className="w-full">
              Cancel
            </Button>
          )}
          {step === 'done' && (
            <Button onClick={onLeave} className="w-full">
              {asked ? 'Back to your account' : 'Continue'}
            </Button>
          )}
        </Swap>
      </div>
    </div>
  )
}

function nextTime(passkey: Passkey | undefined): string {
  const where = passkey?.kind === PasskeyKind.SECURITY_KEY ? 'your security key' : passkey?.provider
  const saved = where ? `It’s saved in ${where}.\n` : ''
  return `${saved}Next time, choose “Sign in with ${usedPasskeyName() ?? 'a passkey'}”.`
}

function Words({ title, about, focus = false }: { title: string; about: string; focus?: boolean }) {
  const ref = useRef<HTMLDivElement>(null)
  // The button they pressed to get here is gone. This also has screen readers say what's next.
  useEffect(() => {
    if (focus) ref.current?.focus()
  }, [focus])
  return (
    <div ref={ref} tabIndex={-1} className="space-y-2 text-center outline-hidden">
      <Heading className="text-balance">{title}</Heading>
      <Text className="text-balance whitespace-pre-line">{about}</Text>
    </div>
  )
}
