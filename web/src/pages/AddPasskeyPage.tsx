import { useMutation } from '@connectrpc/connect-query'
import {
  CheckIcon,
  DevicePhoneMobileIcon,
  FaceSmileIcon,
  FingerPrintIcon,
  LockClosedIcon,
} from '@heroicons/react/24/outline'
import { clsx } from 'clsx'
import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { Swap } from '@/components/auth/Swap'
import { usePasskeySupport } from '@/components/usePasskeySupport'
import { Button } from '@/components/ui/Button'
import { FormError } from '@/components/ui/Callout'
import { Heading } from '@/components/ui/Heading'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import PageContentBlock from '@/components/ui/PageContentBlock'
import { Text, TextButton } from '@/components/ui/Text'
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

type Icon = typeof FingerPrintIcon

interface Way {
  icon: Icon
  title: string
  about: string
  note?: string
  action: string
  waiting: string
}

const unlocks: Record<Unlock, Way> = {
  'touch-id': {
    icon: FingerPrintIcon,
    title: 'Sign in with Touch ID',
    about: 'Touch the sensor on your Mac instead of typing a password.',
    note: 'No Touch ID on this Mac? You can use its password. Your fingerprint never leaves it.',
    action: 'Set up Touch ID',
    waiting: 'Touch the sensor…',
  },
  'face-id': {
    icon: FaceSmileIcon,
    title: 'Sign in with Face\u00a0ID or Touch\u00a0ID',
    about: 'Unlock your account the way you unlock this device.',
    note: 'Your face and fingerprint never leave your device.',
    action: 'Set it up',
    waiting: 'Waiting for your device…',
  },
  'windows-hello': {
    icon: FaceSmileIcon,
    title: 'Sign in with Windows Hello',
    about: 'Use your face, fingerprint, or PIN instead of typing a password.',
    note: 'Your face and fingerprint never leave this PC.',
    action: 'Set up Windows Hello',
    waiting: 'Waiting for Windows Hello…',
  },
  'screen-lock': {
    icon: FingerPrintIcon,
    title: 'Sign in with your screen lock',
    about: 'Use the fingerprint, face, or PIN that unlocks this device.',
    note: 'Your face and fingerprint never leave your device.',
    action: 'Set it up',
    waiting: 'Waiting for your device…',
  },
}

const manager: Way = {
  icon: LockClosedIcon,
  title: 'Save a passkey',
  about: 'Your password manager can sign you in without a password, wherever you use it.',
  note: 'Its pop-up can also hand over to your browser, if you’d rather keep the passkey there.',
  action: 'Create passkey',
  waiting: 'Waiting for your password manager…',
}

const elsewhere: Way = {
  icon: DevicePhoneMobileIcon,
  title: 'Use a phone or security key',
  about: 'Scan a code with your phone, or plug in a key, to sign in without a password.',
  action: 'Create passkey',
  waiting: 'Follow your browser’s steps…',
}

function wayFor({ manager: hasManager, unlock }: PasskeySupport): Way {
  if (hasManager) return manager
  return unlock ? unlocks[unlock] : elsewhere
}

function BigIcon({ icon: Icon, busy, done }: { icon: Icon; busy?: boolean; done?: boolean }) {
  return (
    <div
      aria-hidden
      className={clsx(
        'mx-auto flex size-16 items-center justify-center rounded-full',
        done
          ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
          : 'bg-zinc-950/5 text-zinc-700 dark:bg-white/5 dark:text-zinc-300',
        busy && 'motion-safe:animate-pulse',
      )}
    >
      <Icon className="size-8" />
    </div>
  )
}

function useNext(): string {
  const { data } = useSession()
  const [params] = useSearchParams()
  return appWaiting(params) ?? (data?.idUrl ?? '') + safeNext(params.get('next'))
}

export function AddPasskeyPage() {
  const support = usePasskeySupport()
  const [added, setAdded] = useState<Passkey>()
  const [leaving, setLeaving] = useState(false)
  const next = useNext()

  function leave() {
    rememberOffered()
    setLeaving(true)
  }
  if (leaving) return <Leave to={next} />
  if (!support) return <LoadingSpinner />
  return (
    <Swap step={added ? 'added' : 'add'}>
      <PageContentBlock title="Add a passkey · Wisconsin AUV Auth" width="w-full max-w-sm">
        {added ? (
          <Added passkey={added} onDone={leave} />
        ) : (
          <Add support={support} onAdded={setAdded} onSkip={leave} />
        )}
      </PageContentBlock>
    </Swap>
  )
}

function Add({
  support,
  onAdded,
  onSkip,
}: {
  support: PasskeySupport
  onAdded: (p: Passkey | undefined) => void
  onSkip: () => void
}) {
  // Without add, they're here because they just signed in.
  const asked = useSearchParams()[0].has('add')
  const [other, setOther] = useState(false)
  const [waiting, setWaiting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const { mutateAsync: start } = useMutation(PasskeyService.method.startPasskeySetup)
  const { mutateAsync: finish } = useMutation(PasskeyService.method.finishPasskeySetup)
  const main = wayFor(support)
  const way = other ? elsewhere : main

  async function add() {
    setError(null)
    setWaiting(true)
    try {
      const [{ startRegistration }, { requestId, options }] = await Promise.all([
        import('@simplewebauthn/browser'),
        start({}),
      ])
      const optionsJSON = JSON.parse(options)
      // A password manager shows its own choices, and only gets asked if it isn't ruled out.
      if (way === elsewhere || !support.manager) {
        const { authenticatorAttachment, hints } = onlyOffer(
          way === elsewhere ? 'elsewhere' : 'device',
        )
        optionsJSON.authenticatorSelection = {
          ...optionsJSON.authenticatorSelection,
          authenticatorAttachment,
        }
        optionsJSON.hints = hints
      }
      const credential = await startRegistration({ optionsJSON })
      const { passkey } = await finish({ requestId, credential: JSON.stringify(credential) })
      rememberPasskey(passkey, credential.authenticatorAttachment)
      onAdded(passkey)
    } catch (err) {
      if (!wasReplaced(err)) setError(passkeyError(err))
      setWaiting(false)
    }
  }

  return (
    <div className="grid grid-cols-1 gap-6">
      <BigIcon icon={way.icon} busy={waiting} />
      <div className="space-y-2 text-center">
        <Heading className="text-balance">{way.title}</Heading>
        <Text className="text-pretty">{way.about}</Text>
      </div>
      <FormError title="We couldn’t add a passkey" error={error} />
      <div className="grid grid-cols-1 gap-3">
        <Button onClick={() => void add()} disabled={waiting} className="w-full">
          {waiting ? (
            <>
              <LoadingSpinner className="my-1 size-4 shrink-0 self-center" />
              {way.waiting}
            </>
          ) : (
            way.action
          )}
        </Button>
        <Button plain onClick={onSkip} disabled={waiting} className="w-full">
          {asked ? 'Cancel' : 'Not now'}
        </Button>
      </div>
      {way.note && <Text className="text-center text-pretty">{way.note}</Text>}
      {main !== elsewhere && (
        <div className="text-center">
          <TextButton onClick={() => setOther(!other)} disabled={waiting}>
            {other ? 'Go back' : 'Use another device or security key instead'}
          </TextButton>
        </div>
      )}
    </div>
  )
}

function Added({ passkey, onDone }: { passkey: Passkey; onDone: () => void }) {
  const asked = useSearchParams()[0].has('add')
  const doneRef = useRef<HTMLButtonElement>(null)
  // The button they pressed to get here is gone.
  useEffect(() => doneRef.current?.focus(), [])
  const where = passkey.kind === PasskeyKind.SECURITY_KEY ? 'your security key' : passkey.provider
  return (
    <div className="grid grid-cols-1 gap-6">
      <BigIcon icon={CheckIcon} done />
      <output className="block space-y-2 text-center">
        <Heading>Passkey added</Heading>
        <Text className="text-pretty">
          {where ? `It’s saved in ${where}. ` : ''}Next time, choose “Sign in with{' '}
          {usedPasskeyName() ?? 'a passkey'}”.
        </Text>
      </output>
      <Button ref={doneRef} onClick={onDone} className="w-full">
        {asked ? 'Back to your account' : 'Continue'}
      </Button>
    </div>
  )
}
