import {
  CheckCircleIcon,
  ExclamationCircleIcon,
  ExclamationTriangleIcon,
} from '@heroicons/react/20/solid'
import { clsx } from 'clsx'
import { useEffect, useRef } from 'react'
import { errorMessage, isCancelled } from '@/lib/errors'

const styles = {
  error: 'bg-red-500/10 text-red-700 dark:bg-red-500/15 dark:text-red-400',
  warning: 'bg-amber-500/10 text-amber-800 dark:bg-amber-400/10 dark:text-amber-200',
  success: 'bg-green-500/10 text-green-800 dark:bg-green-400/10 dark:text-green-300',
}

const icons = {
  error: ExclamationCircleIcon,
  warning: ExclamationTriangleIcon,
  success: CheckCircleIcon,
}

const roles = { error: 'alert', warning: undefined, success: 'status' }

export function Callout({
  type = 'error',
  title,
  action,
  className,
  children,
}: {
  type?: keyof typeof styles
  title?: string
  action?: React.ReactNode
  className?: string
  children: React.ReactNode
}) {
  const Icon = icons[type]
  return (
    <div
      role={roles[type]}
      className={clsx(
        className,
        'flex items-start gap-3 rounded-lg px-4 py-3 text-base/6 sm:text-sm/6',
        styles[type],
      )}
    >
      <Icon className="mt-0.5 size-5 shrink-0" aria-hidden="true" />
      <div className="min-w-0 flex-1 break-words">
        {title && <p className="font-medium">{title}</p>}
        {children}
      </div>
      {action}
    </div>
  )
}

// title says what didn't happen, and the message why and what to do about it.
export function FormError({
  title,
  error,
  className,
}: {
  title?: string
  error: unknown
  className?: string
}) {
  const ref = useRef<HTMLDivElement>(null)
  // On a phone the button that failed can be a screen below this.
  useEffect(() => {
    if (error) ref.current?.scrollIntoView?.({ block: 'nearest' })
  }, [error])

  if (!error || isCancelled(error)) return null
  return (
    <div ref={ref} className={clsx(className, 'scroll-my-6')}>
      <Callout title={title}>{errorMessage(error)}</Callout>
    </div>
  )
}

export function QueryError({
  title,
  error,
  className,
}: {
  title: string
  error: unknown
  className?: string
}) {
  return (
    <Callout title={title} className={className}>
      {errorMessage(error)}
    </Callout>
  )
}
