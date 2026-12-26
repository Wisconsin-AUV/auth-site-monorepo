import type { PublicKeyCredentialHint } from '@simplewebauthn/browser'
import { errorMessage } from '@wisconsin-auv/ui/errors'
import { type Passkey, PasskeyKind } from '@/gen/wisconsinauv/auth/v1/passkey_pb'

// How a device unlocks its own passkeys, which is how people know them.
export type Unlock = 'touch-id' | 'face-id' | 'windows-hello' | 'screen-lock'

export const unlockNames: Record<Unlock, string> = {
  'touch-id': 'Touch ID',
  'face-id': 'Face ID or Touch ID',
  'windows-hello': 'Windows Hello',
  'screen-lock': 'your screen lock',
}

export interface PasskeySupport {
  // A password manager's extension will answer before the browser does.
  manager: boolean
  unlock: Unlock | null
}

export function passkeysWork(): boolean {
  return typeof window.PublicKeyCredential === 'function' && 'credentials' in navigator
}

// Extensions like Bitwarden put their own functions over the browser's. There's no way to tell
// which one it is until it has made a passkey.
function hasManager(): boolean {
  const { credentials } = navigator
  return (
    Object.hasOwn(credentials, 'create') ||
    !Function.prototype.toString.call(credentials.create).includes('[native code]')
  )
}

export function unlockFor({
  userAgent,
  maxTouchPoints,
}: Pick<Navigator, 'userAgent' | 'maxTouchPoints'>): Unlock | null {
  if (/iPhone|iPad/.test(userAgent)) return 'face-id'
  // iPads say they're Macs, which don't have touchscreens.
  if (userAgent.includes('Macintosh')) return maxTouchPoints > 1 ? 'face-id' : 'touch-id'
  if (userAgent.includes('Windows')) return 'windows-hello'
  if (userAgent.includes('Android')) return 'screen-lock'
  return null
}

// Browsers have hung here, and nobody should wait for it to sign in.
const DETECT_MS = 1000

export async function detectPasskeys(): Promise<PasskeySupport> {
  if (!passkeysWork()) return { manager: false, unlock: null }
  // Extensions also claim the device has an unlock of its own, so this isn't enough to know that
  // it does.
  const available = await Promise.race([
    PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable().catch(() => false),
    new Promise<boolean>((resolve) => setTimeout(() => resolve(false), DETECT_MS)),
  ])
  return { manager: hasManager(), unlock: available ? unlockFor(navigator) : null }
}

// Which kind of passkey this browser last signed in with, so its button can name it.
const USED_KEY = 'passkey_used'
const HERE = 'here'

export function rememberPasskey(passkey: Passkey | undefined, attachment: string | undefined) {
  let used = ''
  if (passkey?.kind === PasskeyKind.PASSWORD_MANAGER) used = `in ${passkey.provider}`
  // A phone's passkey can sign in here too, but not with this device's unlock.
  else if (attachment === 'platform') used = HERE
  localStorage.setItem(USED_KEY, used)
}

// What this browser's passkey is unlocked with, or null if that isn't known.
export function usedPasskeyName(): string | null {
  const used = localStorage.getItem(USED_KEY) ?? ''
  if (used.startsWith('in ')) return used.slice(3)
  const unlock = used === HERE ? unlockFor(navigator) : null
  return unlock && unlockNames[unlock]
}

const OFFERED = 'auth_passkey_offered'
const DAY_S = 24 * 60 * 60

// A cookie, so the API knows not to stop here on the way back from Slack.
export function rememberOffered(days = 365) {
  const secure = window.location.protocol === 'https:' ? '; secure' : ''
  document.cookie = `${OFFERED}=1; path=/; max-age=${days * DAY_S}; samesite=lax${secure}`
}

export function wasOffered(): boolean {
  return document.cookie.split('; ').some((c) => c.startsWith(`${OFFERED}=`))
}

// Has the browser skip its list of places to keep a passkey.
export function onlyOffer(where: 'device' | 'elsewhere') {
  return where === 'device'
    ? { authenticatorAttachment: 'platform' as const, hints: ['client-device'] as Hints }
    : {
        authenticatorAttachment: 'cross-platform' as const,
        hints: ['hybrid', 'security-key'] as Hints,
      }
}
type Hints = PublicKeyCredentialHint[]

function errorName(err: unknown): string {
  const cause = err instanceof Error && err.cause instanceof Error ? err.cause : err
  return cause instanceof Error ? cause.name : ''
}

// Another passkey prompt took this one's place, or its page went away.
export function wasReplaced(err: unknown): boolean {
  return errorName(err) === 'AbortError'
}

export function passkeyError(err: unknown): string {
  switch (errorName(err)) {
    // Browsers don't say which, so that sites can't find out who has a passkey.
    case 'NotAllowedError':
      return 'It was cancelled, timed out, or there’s no passkey here. Try again or use another way.'
    case 'InvalidStateError':
      return 'Your account already has a passkey there.'
    case 'ConstraintError':
      return 'That device needs a PIN, fingerprint, or face set up first.'
  }
  return errorMessage(err)
}

export function passkeyName(p: Passkey): string {
  if (p.kind === PasskeyKind.SECURITY_KEY) return 'Security key'
  return p.provider || `Passkey from ${p.device}`
}
