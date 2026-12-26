import { useMutation } from '@connectrpc/connect-query'
import {
  ArrowRightStartOnRectangleIcon,
  CheckBadgeIcon,
  EllipsisHorizontalIcon,
  EnvelopeIcon,
  KeyIcon,
  NoSymbolIcon,
  ArrowUturnLeftIcon,
  TrashIcon,
} from '@heroicons/react/20/solid'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError } from '@wisconsin-auv/ui/Callout'
import { ConfirmAlert } from '@wisconsin-auv/ui/ConfirmAlert'
import { Dialog, DialogActions, DialogBody, DialogTitle } from '@wisconsin-auv/ui/Dialog'
import {
  Dropdown,
  DropdownButton,
  DropdownDivider,
  DropdownItem,
  DropdownLabel,
  DropdownMenu,
} from '@wisconsin-auv/ui/Dropdown'
import { Description, Field, Label } from '@wisconsin-auv/ui/Fieldset'
import { flash } from '@wisconsin-auv/ui/flash'
import { useCallback, useEffect, useState } from 'react'
import { PasswordInput } from '@/components/PasswordInput'
import { SessionService } from '@/gen/wisconsinauv/auth/v1/session_pb'
import { UserService, type User } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { useSession } from '@/lib/auth'
import { plural } from '@/lib/format'
import { usePasswordCheck } from '@/lib/password'
import { invalidateService, refreshAccess } from '@/lib/queryClient'

function PasswordForm({ user, onClose }: { user: User; onClose: () => void }) {
  const [password, setPassword] = useState('')
  const check = usePasswordCheck(password, [user.name, user.username, user.email])
  const set = useMutation(UserService.method.setUserPassword, {
    // Nothing keeps the password after this unmounts.
    gcTime: 0,
    onSuccess: async () => {
      await invalidateService(SessionService)
      flash.success('Password set', `${user.name} was signed out everywhere.`)
      onClose()
    },
  })

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        set.mutate({ id: user.id, password })
      }}
    >
      <input
        type="text"
        name="username"
        autoComplete="username"
        value={user.username}
        readOnly
        hidden
      />
      <DialogTitle>Set password for {user.name}</DialogTitle>
      <DialogBody>
        <Field>
          <Label>New password</Label>
          <Description>Share it with them directly. They can change it later.</Description>
          <PasswordInput value={password} onChange={setPassword} check={check} />
        </Field>
        <FormError error={set.error} className="mt-6" />
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={set.isPending || !check.ok}>
          Set password
        </Button>
      </DialogActions>
    </form>
  )
}

function refresh() {
  return Promise.all([refreshAccess(), invalidateService(SessionService)])
}

type DialogName = 'password' | 'deactivate' | 'delete'

function MenuItems({
  user,
  onOpen,
  onPick,
}: {
  user: User
  onOpen: () => void
  onPick: (dialog: DialogName) => void
}) {
  // Unverified emails only matter when sign-up checks them with a code.
  const verifying = useSession().data?.emailVerificationRequired ?? false
  useEffect(onOpen, [onOpen])

  const signOut = useMutation(UserService.method.signOutUser, {
    onSuccess: async () => {
      await refresh()
      flash.success('Signed out', `${user.name} will need to sign in again.`)
    },
    onError: (err) => flash.error('Could not sign out user', err),
  })
  const verify = useMutation(UserService.method.markEmailVerified, {
    onSuccess: () => invalidateService(UserService),
    onError: (err) => flash.error('Could not verify email', err),
  })
  const reset = useMutation(UserService.method.sendPasswordReset, {
    onSuccess: () => flash.success('Reset code sent', user.email),
    onError: (err) => flash.error('Could not send a reset code', err),
  })
  const reactivate = useMutation(UserService.method.reactivateUser, {
    onSuccess: async () => {
      await refresh()
      flash.success(`${user.name} reactivated`)
    },
    onError: (err) => flash.error('Could not reactivate user', err),
  })

  return (
    <>
      <DropdownItem onClick={() => onPick('password')}>
        <KeyIcon data-slot="icon" />
        <DropdownLabel>Set password</DropdownLabel>
      </DropdownItem>
      <DropdownItem onClick={() => reset.mutate({ id: user.id })} disabled={user.disabled}>
        <EnvelopeIcon data-slot="icon" />
        <DropdownLabel>Email a reset code</DropdownLabel>
      </DropdownItem>
      {verifying && !user.emailVerified && (
        <DropdownItem onClick={() => verify.mutate({ id: user.id, email: user.email })}>
          <CheckBadgeIcon data-slot="icon" />
          <DropdownLabel>Mark email verified</DropdownLabel>
        </DropdownItem>
      )}
      <DropdownItem
        onClick={() => signOut.mutate({ id: user.id })}
        disabled={user.activeSessions === 0}
      >
        <ArrowRightStartOnRectangleIcon data-slot="icon" />
        <DropdownLabel>
          {user.activeSessions > 0
            ? `Sign out of ${plural(user.activeSessions, 'session')}`
            : 'Not signed in'}
        </DropdownLabel>
      </DropdownItem>
      <DropdownDivider />
      {user.disabled ? (
        <DropdownItem onClick={() => reactivate.mutate({ id: user.id })}>
          <ArrowUturnLeftIcon data-slot="icon" />
          <DropdownLabel>Reactivate</DropdownLabel>
        </DropdownItem>
      ) : (
        <DropdownItem onClick={() => onPick('deactivate')}>
          <NoSymbolIcon data-slot="icon" />
          <DropdownLabel>Deactivate</DropdownLabel>
        </DropdownItem>
      )}
      <DropdownItem onClick={() => onPick('delete')}>
        <TrashIcon data-slot="icon" />
        <DropdownLabel>Delete</DropdownLabel>
      </DropdownItem>
    </>
  )
}

function Dialogs({
  user,
  open,
  onClose,
  onDeleted,
}: {
  user: User
  open: DialogName | null
  onClose: () => void
  onDeleted?: () => void
}) {
  const deactivate = useMutation(UserService.method.deactivateUser, {
    onSuccess: async (res) => {
      await refresh()
      onClose()
      flash.success(`${user.name} deactivated`, `${plural(res.sessionsEnded, 'session')} ended.`)
    },
  })
  const remove = useMutation(UserService.method.deleteUser, {
    onSuccess: async () => {
      await refresh()
      onClose()
      onDeleted?.()
    },
  })

  return (
    <>
      <Dialog open={open === 'password'} onClose={onClose} size="md">
        <PasswordForm user={user} onClose={onClose} />
      </Dialog>
      <ConfirmAlert
        open={open === 'deactivate'}
        onClose={() => {
          onClose()
          deactivate.reset()
        }}
        onConfirm={() => deactivate.mutate({ id: user.id })}
        busy={deactivate.isPending}
        error={deactivate.error}
        title={`Deactivate ${user.name}?`}
        description="Signs them out everywhere. They can’t sign in until you reactivate them."
        confirmLabel="Deactivate"
      />
      <ConfirmAlert
        open={open === 'delete'}
        onClose={() => {
          onClose()
          remove.reset()
        }}
        onConfirm={() => remove.mutate({ id: user.id })}
        busy={remove.isPending}
        error={remove.error}
        title={`Delete ${user.name}?`}
        description="This can’t be undone. Deactivate the account instead if they might come back."
        confirmLabel="Delete user"
      />
    </>
  )
}

// UserActions is the menu of things an admin can do to another account. The list of users has one in
// every row, so everything but the button waits until the menu is opened.
export function UserActions({ user, onDeleted }: { user: User; onDeleted?: () => void }) {
  const [dialog, setDialog] = useState<DialogName | null>(null)
  const [used, setUsed] = useState(false)
  const onOpen = useCallback(() => setUsed(true), [])

  return (
    <>
      <Dropdown>
        <DropdownButton plain aria-label={`Options for ${user.name}`}>
          <EllipsisHorizontalIcon data-slot="icon" />
        </DropdownButton>
        <DropdownMenu anchor="bottom end">
          <MenuItems user={user} onOpen={onOpen} onPick={setDialog} />
        </DropdownMenu>
      </Dropdown>
      {used && (
        <Dialogs user={user} open={dialog} onClose={() => setDialog(null)} onDeleted={onDeleted} />
      )}
    </>
  )
}
