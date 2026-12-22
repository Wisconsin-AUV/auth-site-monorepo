import { Code, ConnectError } from '@connectrpc/connect'
import { useMutation } from '@connectrpc/connect-query'
import { useCallback, useEffect, useEffectEvent, useState } from 'react'
import { PasskeyService } from '@/gen/wisconsinauv/auth/v1/passkey_pb'
import { refreshSession } from '@/lib/auth'
import { passkeyError, passkeysWork, rememberPasskey, wasReplaced } from '@/lib/passkeys'

const loadHelper = () => import('@simplewebauthn/browser')

// Has password managers stop suggesting a passkey that was removed from the account.
async function forget(rpId: string | undefined, credentialId: string) {
  const { signalUnknownCredential } = PublicKeyCredential as unknown as {
    signalUnknownCredential?: (o: { rpId?: string; credentialId: string }) => Promise<void>
  }
  await signalUnknownCredential?.call(PublicKeyCredential, { rpId, credentialId }).catch(() => {})
}

// Signs in with a passkey, from a button or, while suggest is true, from the browser's suggestions
// in the username box.
export function usePasskeySignIn({
  suggest,
  onError,
}: {
  suggest: boolean
  onError: (message: string | null) => void
}) {
  const { mutateAsync: start } = useMutation(PasskeyService.method.startPasskeySignIn)
  const { mutateAsync: finish } = useMutation(PasskeyService.method.finishPasskeySignIn)
  const [waiting, setWaiting] = useState(false)

  // Null if it stopped being wanted before the browser was asked. Asking anyway would close the
  // prompt that took its place.
  const ask = useCallback(
    async (useBrowserAutofill: boolean, wanted: () => boolean = () => true) => {
      const [{ startAuthentication }, { requestId, options }] = await Promise.all([
        loadHelper(),
        start({}),
      ])
      if (!wanted()) return null
      const optionsJSON = JSON.parse(options)
      const credential = await startAuthentication({ optionsJSON, useBrowserAutofill })
      return { requestId, rpId: optionsJSON.rpId as string | undefined, credential }
    },
    [start],
  )

  const send = useCallback(
    async ({ requestId, rpId, credential }: NonNullable<Awaited<ReturnType<typeof ask>>>) => {
      try {
        const { passkey } = await finish({ requestId, credential: JSON.stringify(credential) })
        rememberPasskey(passkey, credential.authenticatorAttachment)
      } catch (err) {
        if (ConnectError.from(err).code === Code.NotFound) await forget(rpId, credential.id)
        throw err
      }
      await refreshSession()
    },
    [finish],
  )

  const showError = useEffectEvent((err: unknown) => onError(passkeyError(err)))
  useEffect(() => {
    if (!suggest || waiting || !passkeysWork()) return
    let active = true
    void (async () => {
      const { browserSupportsWebAuthnAutofill } = await loadHelper()
      if (!(await browserSupportsWebAuthnAutofill()) || !active) return
      // Suggests again after a passkey that didn't work.
      for (;;) {
        // Nobody asked for the suggestions, so it's fine if there are none.
        const picked = await ask(true, () => active).catch(() => null)
        if (!picked) return
        try {
          await send(picked)
          return
        } catch (err) {
          if (active) showError(err)
        }
      }
    })()
    return () => {
      active = false
      void loadHelper().then((h) => h.WebAuthnAbortService.cancelCeremony())
    }
  }, [suggest, waiting, ask, send])

  async function signIn() {
    onError(null)
    setWaiting(true)
    try {
      const picked = await ask(false)
      if (picked) await send(picked)
    } catch (err) {
      if (!wasReplaced(err)) onError(passkeyError(err))
    } finally {
      setWaiting(false)
    }
  }

  return { signIn, waiting }
}
