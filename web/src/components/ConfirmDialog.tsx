import { useMutation } from '@connectrpc/connect-query'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError } from '@wisconsin-auv/ui/Callout'
import {
  Dialog,
  DialogActions,
  DialogBody,
  DialogDescription,
  DialogTitle,
} from '@wisconsin-auv/ui/Dialog'
import { Field, LabelRow } from '@wisconsin-auv/ui/Fieldset'
import { TextLink } from '@wisconsin-auv/ui/Text'
import { useRef, useState } from 'react'
import { useLocation } from 'react-router'
import { PasswordInput } from '@/components/PasswordInput'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { useUser } from '@/lib/auth'
import { useConfirm } from '@/lib/confirm'

function useSignInAgain() {
  const { pathname, search } = useLocation()
  return `/sign-in?again=1&next=${encodeURIComponent(pathname + search)}`
}

function PasswordForm({
  username,
  hasPasskey,
  inputRef,
  onAnswer,
}: {
  username: string
  hasPasskey: boolean
  inputRef: React.RefObject<HTMLInputElement | null>
  onAnswer: (confirmed: boolean) => void
}) {
  const [password, setPassword] = useState('')
  const [shake, setShake] = useState(0)
  const signInAgain = useSignInAgain()
  const confirm = useMutation(AuthService.method.confirmPassword, {
    // Nothing keeps the password after this unmounts.
    gcTime: 0,
    onSuccess: () => onAnswer(true),
    onError: () => {
      setShake((n) => n + 1)
      inputRef.current?.select()
    },
  })

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        confirm.mutate({ password })
      }}
    >
      <input type="text" name="username" autoComplete="username" value={username} readOnly hidden />
      <DialogTitle>Confirm it’s you</DialogTitle>
      <DialogDescription>
        Enter your password to continue. We won’t ask again for 10 minutes.
      </DialogDescription>
      <DialogBody>
        <Field>
          <LabelRow
            action={
              <TextLink to={signInAgain} reloadDocument className="text-sm/6">
                {hasPasskey ? 'Use a passkey instead' : 'Sign in again instead'}
              </TextLink>
            }
          >
            Password
          </LabelRow>
          <PasswordInput
            inputRef={inputRef}
            value={password}
            onChange={setPassword}
            shake={shake}
          />
        </Field>
        <FormError error={confirm.error} className="mt-6" />
      </DialogBody>
      <DialogActions>
        <Button plain onClick={() => onAnswer(false)}>
          Cancel
        </Button>
        <Button type="submit" disabled={!password || confirm.isPending}>
          Confirm
        </Button>
      </DialogActions>
    </form>
  )
}

function SignInAgain({ hasPasskey, onCancel }: { hasPasskey: boolean; onCancel: () => void }) {
  const signInAgain = useSignInAgain()
  return (
    <>
      <DialogTitle>Confirm it’s you</DialogTitle>
      <DialogDescription>
        {hasPasskey
          ? 'Sign in again with your passkey to continue.'
          : 'Your account has no password, so sign in again to continue.'}{' '}
        You’ll come back to this page.
      </DialogDescription>
      <DialogActions>
        <Button plain onClick={onCancel}>
          Cancel
        </Button>
        <Button to={signInAgain} reloadDocument>
          Sign in again
        </Button>
      </DialogActions>
    </>
  )
}

// ConfirmDialog asks for the password when a call needs it. See askToConfirm.
export function ConfirmDialog() {
  const user = useUser()
  const answer = useConfirm((s) => s.answer)
  const passwordRef = useRef<HTMLInputElement>(null)

  return (
    <Dialog
      open={answer !== null}
      onClose={() => answer?.(false)}
      initialFocus={passwordRef}
      size="md"
    >
      {user?.hasPassword ? (
        <PasswordForm
          username={user.username}
          hasPasskey={user.hasPasskey}
          inputRef={passwordRef}
          onAnswer={(confirmed) => answer?.(confirmed)}
        />
      ) : (
        <SignInAgain hasPasskey={user?.hasPasskey ?? false} onCancel={() => answer?.(false)} />
      )}
    </Dialog>
  )
}
