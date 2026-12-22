import { describe, expect, it } from 'vitest'
import { formatBytes, formatRelative, plural } from './format'

describe('formatBytes', () => {
  it.each([
    [512, '512 B'],
    [1536, '1.5 KB'],
    [250 * 1024 * 1024, '250 MB'],
  ])('%s -> %s', (bytes, want) => {
    expect(formatBytes(bytes)).toBe(want)
  })
})

describe('formatRelative', () => {
  it('rounds to the largest unit', () => {
    const now = new Date('2026-01-10T12:00:00Z')
    expect(formatRelative(new Date('2026-01-10T11:59:30Z'), now)).toBe('just now')
    expect(formatRelative(new Date('2026-01-10T09:00:00Z'), now)).toBe('3 hours ago')
    expect(formatRelative(new Date('2026-01-09T12:00:00Z'), now)).toBe('yesterday')
  })
})

describe('plural', () => {
  it('picks the word form from the count', () => {
    expect(plural(1, 'session')).toBe('1 session')
    expect(plural(2, 'session')).toBe('2 sessions')
    expect(plural(1200, 'person', 'people')).toBe('1,200 people')
  })
})
