import { useQuery } from '@connectrpc/connect-query'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import type { User } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { invalidateService } from './queryClient'

export function useSession() {
  return useQuery(AuthService.method.getSession, {}, { staleTime: Infinity, retry: false })
}

export function useUser(): User | undefined {
  return useSession().data?.user
}

export function refreshSession() {
  return invalidateService(AuthService)
}

// Only same-origin paths, so ?next= can't send someone to another site.
export function safeNext(next: string | null): string {
  return next && /^\/(?![/\\])/.test(next) ? next : '/'
}

export function withNext(path: string, params: URLSearchParams): string {
  const next = params.get('next')
  return next ? `${path}?next=${encodeURIComponent(next)}` : path
}

export type LoginMethod = 'password' | 'code' | 'slack'

// Set by the API after a successful sign-in.
export function lastLoginMethod(cookies = document.cookie): LoginMethod | null {
  const value = cookies
    .split('; ')
    .find((c) => c.startsWith('auth_last_login='))
    ?.split('=')[1]
  return value === 'password' || value === 'code' || value === 'slack' ? value : null
}
