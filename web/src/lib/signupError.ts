import { Code, ConnectError } from '@connectrpc/connect'

export type SignupField = 'name' | 'username' | 'email' | 'password'

// The field a sign-up error is about, going by the words the API uses, so it
// can be shown there. Null for problems with no one field, such as a limit.
export function fieldOf(err: unknown): SignupField | null {
  if (!(err instanceof ConnectError)) return null
  if (err.code !== Code.InvalidArgument && err.code !== Code.AlreadyExists) return null
  const word = /\b(username|password|email|name)\b/.exec(err.rawMessage)?.[1]
  return (word as SignupField | undefined) ?? null
}
