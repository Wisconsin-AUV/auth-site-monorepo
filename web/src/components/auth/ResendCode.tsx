import { TextButton } from '@wisconsin-auv/ui/Text'
import { useEffect, useState } from 'react'

// How long the API waits between codes. It doesn't say when it skips one, since
// that would tell that the account exists, so the button counts it down.
const COOLDOWN_MS = 60_000

const secondsUntil = (time: number) => Math.max(0, Math.ceil((time - Date.now()) / 1000))

// Shown once a code has been sent, so it starts out waiting.
export function ResendCode({ onResend }: { onResend: () => Promise<unknown> }) {
  const [readyAt, setReadyAt] = useState(() => Date.now() + COOLDOWN_MS)
  const [left, setLeft] = useState(() => secondsUntil(readyAt))
  const [sending, setSending] = useState(false)

  useEffect(() => {
    const t = setInterval(() => {
      const seconds = secondsUntil(readyAt)
      setLeft(seconds)
      if (seconds === 0) clearInterval(t)
    }, 250)
    return () => clearInterval(t)
  }, [readyAt])

  async function resend() {
    setSending(true)
    try {
      await onResend()
      const next = Date.now() + COOLDOWN_MS
      setReadyAt(next)
      setLeft(secondsUntil(next))
    } catch {
      // Shown by the page, from the mutation.
    } finally {
      setSending(false)
    }
  }

  return (
    <TextButton onClick={resend} disabled={sending || left > 0} className="tabular-nums">
      {left > 0 ? `Send a new code in ${left}s` : 'Send a new code'}
    </TextButton>
  )
}
