import { Code, ConnectError } from '@connectrpc/connect'

// Server messages follow Go style: they start lowercase and don't end in a
// period, which reads oddly after more than one sentence.
export function sentenceCase(message: string): string {
  const text = message.charAt(0).toUpperCase() + message.slice(1)
  return text.includes('. ') && !/[.?!]$/.test(text) ? text + '.' : text
}

// Someone who changed their mind doesn't need to be told it didn't work.
export function isCancelled(err: unknown): boolean {
  return err instanceof ConnectError && err.code === Code.Canceled
}

// Says why something failed and what to do about it. What failed goes in a title
// next to it.
export function errorMessage(err: unknown): string {
  if (err instanceof ConnectError) {
    // fetch throws a TypeError when it gets no answer at all.
    if (err.cause instanceof TypeError) {
      return 'We couldn’t reach the server. Check your internet connection, then try again.'
    }
    if (err.code === Code.Unavailable) {
      return 'The server isn’t responding. Wait a minute, then try again.'
    }
    if (err.code === Code.Internal || err.code === Code.Unknown) {
      return 'There was a problem on our end. Try again, and tell an admin if it keeps happening.'
    }
    return sentenceCase(err.rawMessage)
  }
  if (err instanceof Error) return err.message
  return String(err)
}
