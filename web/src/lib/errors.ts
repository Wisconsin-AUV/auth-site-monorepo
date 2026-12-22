import { Code, ConnectError } from '@connectrpc/connect'

// Server messages follow Go style and start lowercase.
export function sentenceCase(message: string): string {
  return message.charAt(0).toUpperCase() + message.slice(1)
}

// Someone who changed their mind doesn't need to be told it didn't work.
export function isCancelled(err: unknown): boolean {
  return err instanceof ConnectError && err.code === Code.Canceled
}

export function errorMessage(err: unknown): string {
  if (err instanceof ConnectError) {
    if (err.code === Code.Unavailable) return 'Could not reach the server'
    if (err.code === Code.Internal || err.code === Code.Unknown) return 'Something went wrong'
    return sentenceCase(err.rawMessage)
  }
  if (err instanceof Error) return err.message
  return String(err)
}
