import {
  DevicePhoneMobileIcon,
  EllipsisHorizontalIcon,
  EnvelopeIcon,
  FingerPrintIcon,
  KeyIcon,
} from '@heroicons/react/24/outline'
import { Avatar } from '@wisconsin-auv/ui/Avatar'
import { clsx } from 'clsx'

export type Mark = 'fingerprint' | 'face' | 'key' | 'phone'
export type SetupState = 'ready' | 'waiting' | 'saving' | 'done'

type IconType = React.ComponentType<{ className?: string }>

function FaceIcon({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.5}
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
    >
      <path d="M3 8V6a3 3 0 0 1 3-3h2M16 3h2a3 3 0 0 1 3 3v2M21 16v2a3 3 0 0 1-3 3h-2M8 21H6a3 3 0 0 1-3-3v-2" />
      <path d="M8.5 8.75v1.5M15.5 8.75v1.5M12.25 8.75v3.5a.75.75 0 0 1-.75.75H11M8.75 15.75c1.9 1.5 4.6 1.5 6.5 0" />
    </svg>
  )
}

const icons: Record<Mark, IconType> = {
  fingerprint: FingerPrintIcon,
  face: FaceIcon,
  key: KeyIcon,
  phone: DevicePhoneMobileIcon,
}

function Check({ shown, className }: { shown: boolean; className?: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={3}
      strokeLinecap="round"
      strokeLinejoin="round"
      className={clsx(className, !shown && 'opacity-0')}
    >
      <path
        d="m5 12.75 5 5 9-11"
        pathLength={1}
        strokeDasharray={1}
        className={clsx(
          'motion-safe:transition-[stroke-dashoffset] motion-safe:delay-150 motion-safe:duration-300 motion-safe:ease-out',
          shown ? '[stroke-dashoffset:0]' : '[stroke-dashoffset:1]',
        )}
      />
    </svg>
  )
}

// A circle that is whole at rest, and a short arc going around while it waits.
function Ring({ state, width }: { state: SetupState; width: number }) {
  const busy = state === 'waiting' || state === 'saving'
  return (
    <svg
      viewBox="0 0 100 100"
      fill="none"
      strokeWidth={width}
      className={clsx('absolute inset-0 size-full -rotate-90', busy && 'motion-safe:animate-orbit')}
    >
      <circle
        cx="50"
        cy="50"
        r={50 - width / 2}
        className="stroke-zinc-950/10 dark:stroke-white/10"
      />
      <circle
        cx="50"
        cy="50"
        r={50 - width / 2}
        pathLength={1}
        strokeLinecap="round"
        strokeDasharray={busy ? '0.25 0.75' : '1 0'}
        className={clsx(
          'transition-[stroke-dasharray,stroke] duration-300 ease-out',
          state === 'done' ? 'stroke-emerald-500' : 'stroke-sky-500',
        )}
      />
    </svg>
  )
}

export function PasskeyHero({
  userId,
  mark,
  state,
}: {
  userId: string
  mark: Mark
  state: SetupState
}) {
  const Icon = icons[mark]
  const done = state === 'done'
  return (
    <>
      {/* Lights the top of the layout's card, which is what it's placed in. */}
      {(['sky', 'emerald'] as const).map((color) => (
        <div
          key={color}
          aria-hidden
          className={clsx(
            'pointer-events-none absolute -inset-x-2 -top-2 h-72 transition-opacity duration-350 ease-out lg:inset-x-0 lg:top-0 lg:rounded-t-lg starting:opacity-0',
            color === 'sky'
              ? 'bg-radial-[at_50%_0%] from-sky-500/15 to-transparent to-70% dark:from-sky-500/20'
              : 'bg-radial-[at_50%_0%] from-emerald-500/15 to-transparent to-70% dark:from-emerald-500/20',
            done !== (color === 'emerald') && 'opacity-0',
          )}
        />
      ))}
      <div aria-hidden className="relative mx-auto size-28">
        <Ring state={state} width={2} />
        <div className="absolute inset-3 rounded-full ring-1 ring-zinc-950/5 dark:ring-white/10" />
        <Avatar seed={userId} className="absolute inset-6 size-16" />
        <div
          className={clsx(
            'absolute -bottom-3.5 left-1/2 flex size-8 -translate-x-1/2 items-center justify-center rounded-full text-white ring-4 ring-white transition-colors duration-300 dark:ring-zinc-900',
            done ? 'bg-emerald-600' : 'bg-sky-600',
          )}
        >
          <Icon className={clsx('size-5 transition-opacity duration-200', done && 'opacity-0')} />
          <Check shown={done} className="absolute size-4.5" />
        </div>
      </div>
    </>
  )
}

function Row({
  icon: Icon,
  label,
  value,
  state,
}: {
  icon: IconType
  label: string
  value: string
  // Only the way being set up has one.
  state?: SetupState
}) {
  return (
    <div className="flex items-center gap-4 px-4 py-3">
      <span
        className={clsx(
          'relative flex size-11 shrink-0 items-center justify-center rounded-xl transition-colors duration-300',
          !state && 'bg-zinc-950/5 text-zinc-500 dark:bg-white/5 dark:text-zinc-400',
          state === 'done' && 'bg-emerald-600 text-white',
          state && state !== 'done' && 'bg-zinc-900 text-white dark:bg-white dark:text-zinc-900',
        )}
      >
        <Icon className={clsx('size-6', state === 'waiting' && 'motion-safe:opacity-30')} />
        {state === 'waiting' && (
          <Icon className="animate-scan absolute size-6 motion-reduce:hidden" />
        )}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm/5 text-zinc-500 dark:text-zinc-400">{label}</span>
        <span className="block truncate text-lg/6 font-semibold text-zinc-950 dark:text-white">
          {value}
        </span>
      </span>
      <span className="relative flex size-5 shrink-0 items-center justify-center text-emerald-600 dark:text-emerald-400">
        {state ? (
          <>
            <Ring state={state} width={12} />
            <Check shown={state === 'done'} className="size-3" />
          </>
        ) : (
          <span className="size-5 rounded-full border-2 border-zinc-950/10 dark:border-white/10" />
        )}
      </span>
    </div>
  )
}

// The new way to sign in, between the ones it saves them from.
export function WaysPreview({
  mark,
  label,
  value,
  state,
  code,
}: {
  mark: Mark
  label: string
  value: string
  state: SetupState
  code: boolean
}) {
  return (
    <div
      aria-hidden
      className="divide-y divide-zinc-950/10 border-x border-zinc-950/10 mask-y-from-65% mask-y-to-100% dark:divide-white/10 dark:border-white/10"
    >
      <Row icon={EllipsisHorizontalIcon} label="Password" value="••••••••••••" />
      <Row
        icon={icons[mark]}
        label={label}
        value={state === 'done' ? 'Ready to use' : value}
        state={state}
      />
      {code ? (
        <Row icon={EnvelopeIcon} label="Emailed code" value="4829 1370" />
      ) : (
        <div className="h-17" />
      )}
    </div>
  )
}
