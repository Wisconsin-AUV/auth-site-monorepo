import { Code, ConnectError } from '@connectrpc/connect'
import { expect, it } from 'vitest'
import { errorMessage } from './errors'

it('tells a lost connection from a problem on the server', () => {
  expect(errorMessage(ConnectError.from(new TypeError('Failed to fetch')))).toMatch(
    /^We couldn’t reach/,
  )
  expect(errorMessage(new ConnectError('', Code.Unavailable))).toMatch(/isn’t responding/)
  expect(errorMessage(new ConnectError('load user: oops', Code.Internal))).toMatch(/on our end/)
})

it('punctuates messages from the server', () => {
  const message = (text: string) => errorMessage(new ConnectError(text, Code.InvalidArgument))
  expect(message('name is required')).toBe('Name is required')
  expect(message('that username is taken. Try another')).toBe(
    'That username is taken. Try another.',
  )
})
