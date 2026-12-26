import {
  DevicePhoneMobileIcon,
  FingerPrintIcon,
  KeyIcon,
  LockClosedIcon,
} from '@heroicons/react/20/solid'
import { ConfirmAlert } from '@wisconsin-auv/ui/ConfirmAlert'
import { useState } from 'react'
import { When } from '@/components/When'
import { type Passkey, PasskeyKind } from '@/gen/wisconsinauv/auth/v1/passkey_pb'

const icons: Record<PasskeyKind, typeof KeyIcon> = {
  [PasskeyKind.UNSPECIFIED]: DevicePhoneMobileIcon,
  [PasskeyKind.BUILT_IN]: FingerPrintIcon,
  [PasskeyKind.PASSWORD_MANAGER]: LockClosedIcon,
  [PasskeyKind.SECURITY_KEY]: KeyIcon,
}

export function PasskeyIcon({ passkey }: { passkey: Passkey }) {
  const Icon = icons[passkey.kind]
  return <Icon className="size-5 shrink-0 fill-zinc-400 dark:fill-zinc-500" aria-hidden />
}

// One line of facts with dots between them, or a line each on a phone.
export function Facts({ children }: { children: React.ReactNode }) {
  return (
    <span className="flex flex-col sm:flex-row sm:flex-wrap sm:[&>*+*]:before:whitespace-pre sm:[&>*+*]:before:content-['_·_']">
      {children}
    </span>
  )
}

export function PasskeyFacts({ passkey: p }: { passkey: Passkey }) {
  return (
    <Facts>
      <span>
        Added <When at={p.createdAt} /> from {p.device}
      </span>
      <span>
        {p.lastUsedAt ? (
          <>
            Last used <When at={p.lastUsedAt} />
          </>
        ) : (
          'Never used'
        )}
      </span>
    </Facts>
  )
}

export function RemovePasskeyAlert({
  passkey,
  onClose,
  onConfirm,
  description,
  busy,
  error,
}: {
  passkey: Passkey | undefined
  onClose: () => void
  onConfirm: (p: Passkey) => void
  description: (p: Passkey) => string
  busy: boolean
  error: unknown
}) {
  // Keeps its words while it fades out.
  const [shown, setShown] = useState(passkey)
  if (passkey && passkey !== shown) setShown(passkey)
  return (
    <ConfirmAlert
      open={passkey !== undefined}
      onClose={onClose}
      onConfirm={() => passkey && onConfirm(passkey)}
      title={shown?.provider ? `Remove the ${shown.provider} passkey?` : 'Remove this passkey?'}
      description={shown ? description(shown) : ''}
      confirmLabel="Remove"
      busy={busy}
      error={error}
    />
  )
}
