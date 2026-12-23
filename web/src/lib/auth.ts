import { createConnectQueryKey, useQuery } from '@connectrpc/connect-query'
import { AuthService, type GetSessionResponse } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import type { User } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { invalidateService, queryClient } from './queryClient'

export function useSession() {
  return useQuery(AuthService.method.getSession, {}, { staleTime: Infinity, retry: false })
}

export function useUser(): User | undefined {
  return useSession().data?.user
}

export function refreshSession() {
  return invalidateService(AuthService)
}

// Asking for the session again could answer after someone picks another theme, and undo it.
export function setSessionTheme(theme: string) {
  queryClient.setQueriesData<GetSessionResponse>(
    {
      queryKey: createConnectQueryKey({
        schema: AuthService.method.getSession,
        cardinality: 'finite',
      }),
    },
    (session) => session && { ...session, theme },
  )
}

// Only same-origin paths, so ?next= can't send someone to another site.
export function safeNext(next: string | null): string {
  return next && /^\/(?![/\\])/.test(next) ? next : '/'
}

// An app waiting for someone to sign in, which the API sends them back to.
export function appWaiting(params: URLSearchParams): string | null {
  const next = params.get('next')
  return next?.startsWith('/authorize/continue?') ? next : null
}

// The ID of the sign-in an app is waiting for, or empty if there's none.
export function waitingRequest(params: URLSearchParams): string {
  const next = appWaiting(params)
  return next ? (new URLSearchParams(next.split('?')[1]).get('request') ?? '') : ''
}

// The app someone is signing in to, or undefined if there's none or it's unknown.
export function useWaitingApp(params: URLSearchParams) {
  const requestId = waitingRequest(params)
  const { data, isLoading } = useQuery(
    AuthService.method.getWaitingApp,
    { requestId },
    { enabled: requestId !== '', retry: false },
  )
  return { app: data?.app, isLoading }
}

// Keeps where someone is headed while they move between the sign-in pages.
export function withNext(
  path: string,
  params: URLSearchParams,
  extra: Record<string, string> = {},
): string {
  const query = new URLSearchParams(extra)
  for (const key of ['next', 'again']) {
    const value = params.get(key)
    if (value) query.set(key, value)
  }
  return query.size > 0 ? `${path}?${query}` : path
}

const loginMethods = ['password', 'code', 'slack', 'passkey'] as const
export type LoginMethod = (typeof loginMethods)[number]

// Set by the API after a successful sign-in.
export function lastLoginMethod(cookies = document.cookie): LoginMethod | null {
  const value = cookies
    .split('; ')
    .find((c) => c.startsWith('auth_last_login='))
    ?.split('=')[1]
  return loginMethods.find((m) => m === value) ?? null
}
