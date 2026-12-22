import { useEffect } from 'react'
import { Navigate, useSearchParams } from 'react-router'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import { appWaiting, safeNext } from '@/lib/auth'
import { leaveTo } from '@/lib/leave'

// Moves on to the page in ?next=, which may be an app waiting for the sign-in.
export function GoNext() {
  const [params] = useSearchParams()
  const app = appWaiting(params)

  useEffect(() => {
    if (!app) return
    // The address only works once, and React runs effects twice in development.
    const t = setTimeout(() => leaveTo(app))
    return () => clearTimeout(t)
  }, [app])

  if (!app) return <Navigate to={safeNext(params.get('next'))} replace />
  return (
    <div className="flex h-svh items-center justify-center">
      <LoadingSpinner />
    </div>
  )
}
