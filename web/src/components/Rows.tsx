import { clsx } from 'clsx'
import type React from 'react'

export const card = 'rounded-xl ring-1 ring-zinc-950/10 dark:ring-white/10'

export function Rows({
  label,
  ref,
  children,
}: {
  label: string
  ref?: React.Ref<HTMLUListElement>
  children: React.ReactNode
}) {
  return (
    <ul
      ref={ref}
      aria-label={label}
      tabIndex={ref ? -1 : undefined}
      className={`${card} divide-y divide-zinc-950/5 px-4 focus:outline-hidden sm:px-5 dark:divide-white/5`}
    >
      {children}
    </ul>
  )
}

export function Row({
  icon,
  title,
  detail,
  detailId,
  action,
  stacked = false,
}: {
  icon?: React.ReactNode
  title: React.ReactNode
  detail: React.ReactNode
  detailId?: string
  action?: React.ReactNode
  // Puts the action under the text on a phone, for one that's too wide to go beside it.
  stacked?: boolean
}) {
  return (
    <li
      className={clsx(
        'flex gap-x-4 gap-y-3 py-4 sm:items-center',
        stacked ? 'max-sm:flex-col' : 'items-center',
      )}
    >
      {icon && (
        <span
          aria-hidden
          className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-zinc-950/5 *:size-5 max-sm:hidden dark:bg-white/5"
        >
          {icon}
        </span>
      )}
      <div className="min-w-0 flex-1 text-base/6 sm:text-sm/6">
        <div className="flex flex-wrap items-center gap-x-2 font-medium text-zinc-950 dark:text-white">
          {title}
        </div>
        <div id={detailId} className="break-words text-zinc-500 dark:text-zinc-400">
          {detail}
        </div>
      </div>
      {action}
    </li>
  )
}
