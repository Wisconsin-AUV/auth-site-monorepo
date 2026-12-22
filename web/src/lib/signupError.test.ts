import { Code, ConnectError } from '@connectrpc/connect'
import { expect, it } from 'vitest'
import { fieldOf } from './signupError'

it.each([
  ['that username is taken', Code.AlreadyExists, 'username'],
  ['an account with that email already exists', Code.AlreadyExists, 'email'],
  ['sign up with your @wisc.edu email', Code.InvalidArgument, 'email'],
  ['name is required', Code.InvalidArgument, 'name'],
  ['password must be at least 8 characters', Code.InvalidArgument, 'password'],
  ['could not send the email; try again', Code.Aborted, null],
  ['this invite has been used up', Code.FailedPrecondition, null],
] as const)('puts “%s” on its field', (message, code, field) => {
  expect(fieldOf(new ConnectError(message, code))).toBe(field)
})

it('has no field for other errors', () => {
  expect(fieldOf(null)).toBeNull()
  expect(fieldOf(new Error('email'))).toBeNull()
})
