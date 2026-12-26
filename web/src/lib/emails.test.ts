import { describe, expect, it } from 'vitest'
import { looksLikeEmail, parseEmails } from './emails'

describe('parseEmails', () => {
  it.each([
    ['flagg@wisc.edu, giddey@wisc.edu;wemby@wisc.edu', 3],
    ['flagg@wisc.edu\ngiddey@wisc.edu\r\n\twemby@wisc.edu\n', 3],
    ['Flagg@wisc.edu flagg@WISC.edu mailto:flagg@wisc.edu', 1],
    [' , ;\n', 0],
  ])('splits %j', (text, count) => {
    expect(parseEmails(text)).toEqual(
      ['flagg@wisc.edu', 'giddey@wisc.edu', 'wemby@wisc.edu'].slice(0, count),
    )
  })

  it('drops the names in a list copied from a mail app', () => {
    expect(
      parseEmails(
        '"Flagg, Cooper" <flagg@wisc.edu>; Josh Giddey <giddey@wisc.edu>, wemby@wisc.edu',
      ),
    ).toEqual(['flagg@wisc.edu', 'giddey@wisc.edu', 'wemby@wisc.edu'])
  })

  it('keeps words that aren’t emails', () => {
    expect(parseEmails('flagg@wisc.edu, giddey')).toEqual(['flagg@wisc.edu', 'giddey'])
  })
})

describe('looksLikeEmail', () => {
  it.each(['flagg@wisc.edu', 'c.flagg+auv@cs.wisc.edu'])('accepts %s', (email) => {
    expect(looksLikeEmail(email)).toBe(true)
  })

  it.each([
    'flagg',
    'flagg@wisc',
    '@wisc.edu',
    'flagg@@wisc.edu',
    'flagg@wisc..edu',
    'flagg@wisc.',
  ])('rejects %s', (email) => {
    expect(looksLikeEmail(email)).toBe(false)
  })
})
