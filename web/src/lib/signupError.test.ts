import { Code, ConnectError } from '@connectrpc/connect'
import { expect, it } from 'vitest'
import { fieldOf } from './signupError'

it.each([
  ['that username is taken. Try another', Code.AlreadyExists, 'username'],
  ['an account with that email already exists', Code.AlreadyExists, 'email'],
  [
    "that email isn't at wisc.edu. Use your @wisc.edu email, or ask an admin for an invite",
    Code.InvalidArgument,
    'email',
  ],
  ['name is required', Code.InvalidArgument, 'name'],
  ['password must be at least 8 characters', Code.InvalidArgument, 'password'],
  [
    "the email didn't go out because of a problem on our end. Try again in a minute",
    Code.Aborted,
    null,
  ],
  ['this invite has been used up', Code.FailedPrecondition, null],
] as const)('puts “%s” on its field', (message, code, field) => {
  expect(fieldOf(new ConnectError(message, code))).toBe(field)
})

it('has no field for other errors', () => {
  expect(fieldOf(null)).toBeNull()
  expect(fieldOf(new Error('email'))).toBeNull()
})
