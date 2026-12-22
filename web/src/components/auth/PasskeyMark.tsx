import { DevicePhoneMobileIcon, FingerPrintIcon, KeyIcon } from '@heroicons/react/24/outline'
import { clsx } from 'clsx'

export type Mark = 'fingerprint' | 'face' | 'key' | 'phone'

function FaceIcon(props: React.ComponentPropsWithoutRef<'svg'>) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.5}
      strokeLinecap="round"
      strokeLinejoin="round"
      {...props}
    >
      <path d="M3 8V6a3 3 0 0 1 3-3h2M16 3h2a3 3 0 0 1 3 3v2M21 16v2a3 3 0 0 1-3 3h-2M8 21H6a3 3 0 0 1-3-3v-2" />
      <path d="M8.5 8.75v1.5M15.5 8.75v1.5M12.25 8.75v3.5a.75.75 0 0 1-.75.75H11M8.75 15.75c1.9 1.5 4.6 1.5 6.5 0" />
    </svg>
  )
}

const icons = {
  fingerprint: FingerPrintIcon,
  face: FaceIcon,
  key: KeyIcon,
  phone: DevicePhoneMobileIcon,
}

// Stays on screen from the first step to the last, so it's what shows the progress.
export function PasskeyMark({
  mark,
  state,
}: {
  mark: Mark
  state: 'ready' | 'waiting' | 'saving' | 'done'
}) {
  const Icon = icons[mark]
  const done = state === 'done'
  return (
    <div
      aria-hidden
      className={clsx(
        'relative mx-auto size-20 rounded-3xl bg-linear-to-b shadow-sm ring-1 transition-colors duration-300',
        done
          ? 'from-emerald-50 to-emerald-100 text-emerald-600 ring-emerald-600/20 dark:from-emerald-400/10 dark:to-emerald-400/20 dark:text-emerald-400 dark:ring-emerald-400/25'
          : 'from-white to-zinc-100 text-sky-600 ring-zinc-950/10 dark:from-zinc-800 dark:to-zinc-800/50 dark:text-sky-400 dark:ring-white/10',
      )}
    >
      <div
        className={clsx(
          'absolute inset-0 flex items-center justify-center transition duration-200 ease-out',
          done && 'opacity-0 motion-safe:scale-90',
        )}
      >
        <Icon
          className={clsx(
            'size-10 transition-opacity duration-200',
            state === 'waiting' && 'motion-safe:opacity-25',
          )}
        />
        {state === 'waiting' && (
          <Icon className="animate-scan absolute size-10 motion-reduce:hidden" />
        )}
      </div>
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth={2}
        strokeLinecap="round"
        strokeLinejoin="round"
        className={clsx('absolute inset-5 size-10', !done && 'opacity-0')}
      >
        <path
          d="m5 12.75 5 5 9-11"
          pathLength={1}
          strokeDasharray={1}
          className={clsx(
            'motion-safe:transition-[stroke-dashoffset] motion-safe:delay-100 motion-safe:duration-300 motion-safe:ease-out',
            done ? '[stroke-dashoffset:0]' : '[stroke-dashoffset:1]',
          )}
        />
      </svg>
    </div>
  )
}
