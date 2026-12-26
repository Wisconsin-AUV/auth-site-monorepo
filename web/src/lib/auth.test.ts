import { describe, expect, it } from 'vitest'
import { appWaiting, lastLoginMethod, safeNext, withNext } from './auth'

describe('safeNext', () => {
  it('keeps same-origin paths only', () => {
    expect(safeNext('/admin/invites?tab=emails')).toBe('/admin/invites?tab=emails')
    expect(safeNext('//evil.example')).toBe('/')
    expect(safeNext('/\\evil.example')).toBe('/')
    expect(safeNext('https://evil.example')).toBe('/')
    expect(safeNext(null)).toBe('/')
  })
})

describe('withNext', () => {
  it('keeps where someone is headed', () => {
    const params = new URLSearchParams({
      next: '/authorize/continue?request=1',
      again: '1',
      x: '2',
    })
    expect(withNext('/register', params)).toBe(
      '/register?next=%2Fauthorize%2Fcontinue%3Frequest%3D1&again=1',
    )
    expect(withNext('/login', new URLSearchParams())).toBe('/login')
  })
})

describe('appWaiting', () => {
  it('only names the page that finishes an app sign-in', () => {
    const waiting = (next: string) => appWaiting(new URLSearchParams({ next }))
    expect(waiting('/authorize/continue?request=1')).toBe('/authorize/continue?request=1')
    expect(waiting('/account')).toBeNull()
    expect(waiting('https://evil.example/authorize/continue?request=1')).toBeNull()
  })
})

describe('lastLoginMethod', () => {
  it('reads the cookie the API sets', () => {
    expect(lastLoginMethod('theme=dark; auth_last_login=slack')).toBe('slack')
    expect(lastLoginMethod('auth_last_login=other')).toBeNull()
    expect(lastLoginMethod('')).toBeNull()
  })
})
