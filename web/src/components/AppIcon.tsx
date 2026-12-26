import { clsx } from 'clsx'
import type { AppSummary } from '@/gen/wisconsinauv/auth/v1/access_pb'

const colors = [
  'bg-sky-600',
  'bg-emerald-700',
  'bg-violet-600',
  'bg-rose-600',
  'bg-amber-700',
  'bg-teal-700',
  'bg-indigo-600',
  'bg-pink-600',
]

function colorOf(id: string) {
  let hash = 0
  for (const c of id) hash = (hash * 31 + c.charCodeAt(0)) >>> 0
  return colors[hash % colors.length]
}

// Always shown next to the app's name, so screen readers skip it.
export function AppIcon({
  app,
  className = 'size-8 text-sm',
}: {
  app: Pick<AppSummary, 'id' | 'name' | 'icon'> & Partial<Pick<AppSummary, 'internal'>>
  className?: string
}) {
  // This site's settings can't be edited, so nobody could upload an icon for it.
  const icon = app.internal ? '/favicon.svg' : app.icon
  if (icon) {
    return (
      <img src={icon} alt="" className={clsx(className, 'shrink-0 rounded-[22%] object-contain')} />
    )
  }
  return (
    <span
      aria-hidden="true"
      className={clsx(
        className,
        colorOf(app.id),
        'flex shrink-0 items-center justify-center rounded-[22%] font-semibold text-white select-none',
      )}
    >
      {[...app.name.trim()][0]?.toUpperCase()}
    </span>
  )
}
