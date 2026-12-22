import { useEffect } from 'react'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import { leaveTo } from '@/lib/leave'

export function FullPageSpinner() {
  return (
    <div className="flex h-svh items-center justify-center">
      <LoadingSpinner />
    </div>
  )
}

// Loads another page in place of this app.
export function Leave({ to }: { to: string }) {
  useEffect(() => {
    // Some addresses only work once, and React runs effects twice in development.
    const t = setTimeout(() => leaveTo(to))
    return () => clearTimeout(t)
  }, [to])

  return <FullPageSpinner />
}
