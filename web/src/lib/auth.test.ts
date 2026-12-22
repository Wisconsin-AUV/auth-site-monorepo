import { describe, expect, it } from 'vitest'
import { lastLoginMethod, safeNext } from './auth'

describe('safeNext', () => {
  it('keeps same-origin paths only', () => {
    expect(safeNext('/admin/invites?tab=emails')).toBe('/admin/invites?tab=emails')
    expect(safeNext('//evil.example')).toBe('/')
    expect(safeNext('/\\evil.example')).toBe('/')
    expect(safeNext('https://evil.example')).toBe('/')
    expect(safeNext(null)).toBe('/')
  })
})

describe('lastLoginMethod', () => {
  it('reads the cookie the API sets', () => {
    expect(lastLoginMethod('theme=dark; auth_last_login=slack')).toBe('slack')
    expect(lastLoginMethod('auth_last_login=other')).toBeNull()
    expect(lastLoginMethod('')).toBeNull()
  })
})
