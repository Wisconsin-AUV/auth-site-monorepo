import { useMutation, useQuery } from '@connectrpc/connect-query'
import { EnvelopeIcon, KeyIcon, PlusIcon } from '@heroicons/react/20/solid'
import { useId, useRef, useState } from 'react'
import { CODE_LENGTH, CodeInput } from '@/components/auth/CodeInput'
import { ResendCode } from '@/components/auth/ResendCode'
import { SlackLogo } from '@/components/auth/SlackButton'
import { useCodeSubmit } from '@/components/auth/useCodeSubmit'
import { Facts, PasskeyFacts, PasskeyIcon, RemovePasskeyAlert } from '@/components/Passkeys'
import { PasswordInput } from '@/components/PasswordInput'
import { usePasskeySupport } from '@/components/usePasskeySupport'
import { DeviceIcon } from '@/components/SessionsTable'
import { When } from '@/components/When'
import { Avatar } from '@/components/ui/Avatar'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { FormError, QueryError } from '@/components/ui/Callout'
import {
  Dialog,
  DialogActions,
  DialogBody,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/Dialog'
import { Description, Field, FieldGroup, Label } from '@/components/ui/Fieldset'
import { Heading, Subheading } from '@/components/ui/Heading'
import { Input } from '@/components/ui/Input'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import PageContentBlock from '@/components/ui/PageContentBlock'
import { Strong, Text, TextButton } from '@/components/ui/Text'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { type Passkey, PasskeyService } from '@/gen/wisconsinauv/auth/v1/passkey_pb'
import { SessionService, type Session } from '@/gen/wisconsinauv/auth/v1/session_pb'
import type { User } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { refreshSession, useSession, useUser } from '@/lib/auth'
import { flash } from '@/lib/flash'
import { passkeyName, passkeysWork, unlockNames } from '@/lib/passkeys'
import { usePasswordCheck } from '@/lib/password'
import { invalidateService } from '@/lib/queryClient'
import { isActive } from '@/lib/sessions'

const card = 'rounded-xl ring-1 ring-zinc-950/10 dark:ring-white/10'

function Section({
  title,
  description,
  children,
}: {
  title: string
  description: string
  children: React.ReactNode
}) {
  return (
    <section className="mt-10">
      <Subheading>{title}</Subheading>
      <Text>{description}</Text>
      <div className="mt-4">{children}</div>
    </section>
  )
}

function Rows({
  label,
  ref,
  children,
}: {
  label: string
  ref?: React.Ref<HTMLUListElement>
  children: React.ReactNode
}) {
  return (
    <ul
      ref={ref}
      aria-label={label}
      tabIndex={ref ? -1 : undefined}
      className={`${card} divide-y divide-zinc-950/5 px-4 focus:outline-hidden sm:px-5 dark:divide-white/5`}
    >
      {children}
    </ul>
  )
}

function Row({
  icon,
  title,
  detail,
  detailId,
  action,
}: {
  icon: React.ReactNode
  title: React.ReactNode
  detail: React.ReactNode
  detailId?: string
  action?: React.ReactNode
}) {
  return (
    <li className="flex items-center gap-4 py-4">
      <span
        aria-hidden
        className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-zinc-950/5 *:size-5 max-sm:hidden dark:bg-white/5"
      >
        {icon}
      </span>
      <div className="min-w-0 flex-1 text-base/6 sm:text-sm/6">
        <div className="flex flex-wrap items-center gap-x-2 font-medium text-zinc-950 dark:text-white">
          {title}
        </div>
        <div id={detailId} className="break-words text-zinc-500 dark:text-zinc-400">
          {detail}
        </div>
      </div>
      {action}
    </li>
  )
}

const iconColor = 'fill-zinc-400 dark:fill-zinc-500'

function ProfileForm({
  user,
  nameRef,
  onClose,
}: {
  user: User
  nameRef: React.Ref<HTMLInputElement>
  onClose: () => void
}) {
  const [form, setForm] = useState({ name: user.name, username: user.username, email: user.email })
  const update = useMutation(AuthService.method.updateProfile, {
    onSuccess: async (res) => {
      await refreshSession()
      onClose()
      const waiting = res.user?.pendingEmail
      if (waiting) flash.info('Check your email', `Enter the code we sent to ${waiting}.`)
      else flash.success('Profile saved')
    },
  })
  const set = (key: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setForm((f) => ({ ...f, [key]: e.target.value }))
  const changed =
    form.name !== user.name || form.username !== user.username || form.email !== user.email

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        update.mutate(form)
      }}
    >
      <DialogTitle>Edit profile</DialogTitle>
      <DialogBody>
        <FieldGroup>
          <Field>
            <Label>Name</Label>
            <Input
              ref={nameRef}
              name="name"
              autoComplete="name"
              value={form.name}
              onChange={set('name')}
              required
              maxLength={100}
            />
          </Field>
          <Field>
            <Label>Username</Label>
            <Input
              name="username"
              autoComplete="username"
              value={form.username}
              onChange={set('username')}
              required
              maxLength={32}
            />
          </Field>
          <Field>
            <Label>Email</Label>
            <Input
              type="email"
              name="email"
              autoComplete="email"
              value={form.email}
              onChange={set('email')}
              required
            />
            {/* The API reads the current email as a request to stop changing it. */}
            {user.pendingEmail && form.email === user.email && (
              <Description>Saving cancels the change to {user.pendingEmail}.</Description>
            )}
          </Field>
          <FormError error={update.error} />
        </FieldGroup>
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={!changed || update.isPending}>
          Save
        </Button>
      </DialogActions>
    </form>
  )
}

function Profile({ user }: { user: User }) {
  const [editing, setEditing] = useState(false)
  const nameRef = useRef<HTMLInputElement>(null)
  const editRef = useRef<HTMLButtonElement>(null)
  return (
    <div className={`${card} mt-8`}>
      <div className="flex flex-wrap items-center gap-4 p-4 sm:p-5">
        <Avatar seed={user.id} className="size-16 shrink-0" />
        <div className="min-w-0 flex-1 text-base/6 sm:text-sm/6">
          <Subheading huge className="break-words">
            {user.name}
          </Subheading>
          <p className="break-words text-zinc-500 dark:text-zinc-400">
            @{user.username} · {user.email}
          </p>
          <p className="text-zinc-500 dark:text-zinc-400">
            Joined <When at={user.createdAt} />
          </p>
        </div>
        <Button ref={editRef} outline onClick={() => setEditing(true)} className="max-sm:w-full">
          Edit profile
        </Button>
      </div>
      {user.pendingEmail && (
        <PendingEmail
          key={user.pendingEmail}
          user={user}
          // This form goes away with the focus in it, so hand that to what's left.
          onDone={() => editRef.current?.focus()}
        />
      )}
      <Dialog open={editing} onClose={setEditing} initialFocus={nameRef} size="md">
        <ProfileForm user={user} nameRef={nameRef} onClose={() => setEditing(false)} />
      </Dialog>
    </div>
  )
}

function PendingEmail({ user, onDone }: { user: User; onDone: () => void }) {
  const verify = useMutation(AuthService.method.verifyEmail)
  const entry = useCodeSubmit(
    (code) => verify.mutateAsync({ code }),
    async () => {
      await refreshSession()
      onDone()
      flash.success('Email changed')
    },
  )
  const resend = useMutation(AuthService.method.sendVerificationCode, {
    onSuccess: () => flash.success('Code sent'),
  })
  const cancel = useMutation(AuthService.method.updateProfile, {
    onSuccess: async () => {
      await refreshSession()
      onDone()
      flash.success('Email change cancelled')
    },
  })

  return (
    <form
      className="space-y-6 border-t border-zinc-950/5 p-4 sm:p-5 dark:border-white/5"
      onSubmit={(e) => {
        e.preventDefault()
        void entry.submit()
      }}
    >
      <Field>
        <Label>Verify your new email</Label>
        <Description className="break-words">
          Enter the code sent to <Strong>{user.pendingEmail}</Strong>. Until then, your email stays
          the same.
        </Description>
        <div data-slot="control" className="max-w-md">
          <CodeInput value={entry.code} onChange={entry.autoSubmit} shake={entry.shake} />
        </div>
      </Field>
      <FormError error={verify.error ?? resend.error ?? cancel.error} />
      <div className="flex flex-wrap items-center gap-x-6 gap-y-4">
        <Button type="submit" disabled={entry.code.length !== CODE_LENGTH || entry.submitting}>
          Verify
        </Button>
        <ResendCode
          onResend={() => {
            verify.reset()
            return resend.mutateAsync({ resend: true })
          }}
        />
        <TextButton
          onClick={() =>
            cancel.mutate({ name: user.name, username: user.username, email: user.email })
          }
          disabled={cancel.isPending}
        >
          Cancel change
        </TextButton>
      </div>
    </form>
  )
}

function PasswordForm({
  user,
  firstRef,
  onClose,
}: {
  user: User
  firstRef: React.Ref<HTMLInputElement>
  onClose: () => void
}) {
  const [form, setForm] = useState({ current: '', next: '', confirm: '' })
  const change = useMutation(AuthService.method.changePassword, {
    // Nothing keeps the passwords after this unmounts.
    gcTime: 0,
    onSuccess: async () => {
      await Promise.all([refreshSession(), invalidateService(SessionService)])
      onClose()
      flash.success('Password changed', 'You were signed out everywhere else.')
    },
  })
  const set = (key: keyof typeof form) => (value: string) =>
    setForm((f) => ({ ...f, [key]: value }))
  const mismatch = form.confirm !== '' && form.confirm !== form.next
  const check = usePasswordCheck(form.next, [user.name, user.username, user.email])

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        change.mutate({ currentPassword: form.current, newPassword: form.next })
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
      <DialogTitle>{user.hasPassword ? 'Change password' : 'Set a password'}</DialogTitle>
      <DialogDescription>This signs you out on your other devices.</DialogDescription>
      <DialogBody>
        <FieldGroup>
          {user.hasPassword && (
            <Field>
              <Label>Current password</Label>
              <PasswordInput
                inputRef={firstRef}
                value={form.current}
                onChange={set('current')}
                name="current-password"
              />
            </Field>
          )}
          <Field>
            <Label>New password</Label>
            <PasswordInput
              inputRef={user.hasPassword ? undefined : firstRef}
              value={form.next}
              onChange={set('next')}
              check={check}
            />
          </Field>
          <Field error={mismatch ? 'Passwords do not match' : undefined}>
            <Label>Confirm new password</Label>
            <PasswordInput
              value={form.confirm}
              onChange={set('confirm')}
              name="confirm-password"
              autoComplete="new-password"
              invalid={mismatch}
            />
          </Field>
          <FormError error={change.error} />
        </FieldGroup>
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={mismatch || !form.confirm || !check.ok || change.isPending}>
          {user.hasPassword ? 'Change password' : 'Set password'}
        </Button>
      </DialogActions>
    </form>
  )
}

function SignInMethods({ user }: { user: User }) {
  const { data } = useSession()
  const [editing, setEditing] = useState(false)
  const firstRef = useRef<HTMLInputElement>(null)
  return (
    <Rows label="Sign-in methods">
      <Row
        icon={<KeyIcon className={iconColor} />}
        title="Password"
        detail={
          user.hasPassword ? 'Use it with your username or email.' : 'You haven’t set one yet.'
        }
        action={
          <Button
            outline
            onClick={() => setEditing(true)}
            aria-label={user.hasPassword ? 'Change password' : 'Set password'}
          >
            {user.hasPassword ? 'Change' : 'Set'}
          </Button>
        }
      />
      {data?.emailCodesEnabled && (
        <Row
          icon={<EnvelopeIcon className={iconColor} />}
          title="Emailed code"
          detail={`We send a code to ${user.email}.`}
        />
      )}
      {(data?.slackEnabled || user.slackLinked) && (
        <Row
          icon={<SlackLogo />}
          title="Slack"
          detail={
            user.slackLinked
              ? 'Linked to your Slack account.'
              : 'Use “Continue with Slack” on the sign-in page to link it.'
          }
          action={
            <Badge color={user.slackLinked ? 'emerald' : 'zinc'}>
              {user.slackLinked ? 'Linked' : 'Not linked'}
            </Badge>
          }
        />
      )}
      <Dialog open={editing} onClose={setEditing} initialFocus={firstRef} size="md">
        <PasswordForm user={user} firstRef={firstRef} onClose={() => setEditing(false)} />
      </Dialog>
    </Rows>
  )
}

function AddPasskey() {
  const { data } = useSession()
  const support = usePasskeySupport()
  if (!passkeysWork()) {
    return (
      <Row
        icon={<PlusIcon className={iconColor} />}
        title="Add a passkey"
        detail="This browser can’t use passkeys. Try another one."
      />
    )
  }
  const here = support?.manager
    ? 'your password manager'
    : support?.unlock && unlockNames[support.unlock]
  return (
    <Row
      icon={<PlusIcon className={iconColor} />}
      title="Add a passkey"
      detail={here ? `Use ${here}, a phone, or a security key.` : 'Use a phone or a security key.'}
      action={
        <Button
          outline
          // Passkeys belong to the sign-in site, so only its pages can make one.
          to={`${data?.authUrl}/passkey?add=1&next=%2Faccount`}
          reloadDocument
          aria-label="Add a passkey"
        >
          Add
        </Button>
      }
    />
  )
}

function Passkeys() {
  const { data, isPending, error } = useQuery(PasskeyService.method.listMyPasskeys, {})
  const listRef = useRef<HTMLUListElement>(null)
  const [removing, setRemoving] = useState<Passkey>()
  const remove = useMutation(PasskeyService.method.removeMyPasskey, {
    onSuccess: async () => {
      await Promise.all([invalidateService(PasskeyService), refreshSession()])
      setRemoving(undefined)
      listRef.current?.focus({ preventScroll: true })
      flash.success('Passkey removed')
    },
  })
  if (isPending) {
    return (
      <output className={`${card} flex justify-center py-10`}>
        <LoadingSpinner />
        <span className="sr-only">Loading passkeys</span>
      </output>
    )
  }
  if (error) return <QueryError title="Could not load your passkeys" error={error} />
  return (
    <>
      <Rows label="Passkeys" ref={listRef}>
        {data.passkeys.map((p) => (
          <Row
            key={p.id}
            icon={<PasskeyIcon passkey={p} />}
            title={
              <>
                {passkeyName(p)}
                {p.synced && <Badge>Synced</Badge>}
              </>
            }
            detail={<PasskeyFacts passkey={p} />}
            action={
              <Button
                outline
                onClick={() => {
                  remove.reset()
                  setRemoving(p)
                }}
                aria-label={`Remove ${passkeyName(p)}`}
              >
                Remove
              </Button>
            }
          />
        ))}
        <AddPasskey />
      </Rows>
      <RemovePasskeyAlert
        passkey={removing}
        onClose={() => setRemoving(undefined)}
        onConfirm={(p) => remove.mutate({ id: p.id })}
        description={(p) =>
          `You can’t sign in with it after this. ${p.provider ? `Delete it from ${p.provider} too, or it will keep being suggested.` : 'It may still be suggested until you delete it from your device.'}`
        }
        busy={remove.isPending}
        error={remove.error}
      />
    </>
  )
}

function Device({ session: s, onSignedOut }: { session: Session; onSignedOut: () => void }) {
  const detailId = useId()
  const revoke = useMutation(SessionService.method.revokeMySession, {
    onSuccess: async () => {
      await invalidateService(SessionService)
      onSignedOut()
      flash.success(`Signed out ${s.device}`)
    },
    onError: (err) => flash.error(`Could not sign out ${s.device}`, err),
  })
  return (
    <Row
      icon={<DeviceIcon device={s.device} />}
      detailId={detailId}
      title={
        <>
          <span title={s.userAgent || undefined}>{s.device}</span>
          {s.current && <Badge color="sky">This device</Badge>}
        </>
      }
      detail={
        <Facts>
          <span>
            {isActive(s) ? (
              'Active now'
            ) : (
              <>
                Last active <When at={s.lastSeenAt} />
              </>
            )}
          </span>
          <span>
            Signed in <When at={s.createdAt} />
          </span>
          {s.ip && <span>{s.ip}</span>}
        </Facts>
      }
      action={
        !s.current && (
          <Button
            outline
            disabled={revoke.isPending}
            onClick={() => revoke.mutate({ id: s.id })}
            aria-label={`Sign out ${s.device}`}
            // Tells apart two devices with the same name.
            aria-describedby={detailId}
            className="shrink-0"
          >
            Sign out
          </Button>
        )
      }
    />
  )
}

function Devices() {
  const { data, isPending, error } = useQuery(SessionService.method.listMySessions, {})
  const listRef = useRef<HTMLUListElement>(null)
  if (isPending) {
    return (
      <output className={`${card} flex justify-center py-10`}>
        <LoadingSpinner />
        <span className="sr-only">Loading devices</span>
      </output>
    )
  }
  if (error) return <QueryError title="Could not load your devices" error={error} />
  const sessions = data.sessions.toSorted((a, b) => Number(b.current) - Number(a.current))
  return (
    <Rows label="Devices" ref={listRef}>
      {sessions.map((s) => (
        <Device
          key={s.id}
          session={s}
          // The focused button goes away with its device, which would send the
          // keyboard back to the top of the page.
          onSignedOut={() => listRef.current?.focus({ preventScroll: true })}
        />
      ))}
    </Rows>
  )
}

export function AccountPage() {
  const user = useUser()
  if (!user) return null

  return (
    <PageContentBlock title="Account · Wisconsin AUV Auth" width="max-w-3xl p-6 lg:p-10">
      <Heading>Account</Heading>
      <Profile user={user} />
      <Section title="Sign-in methods" description="The ways you can get into your account.">
        <SignInMethods user={user} />
      </Section>
      <Section
        title="Passkeys"
        description="Sign in with your fingerprint, face, or password manager instead of a password."
      >
        <Passkeys />
      </Section>
      <Section
        title="Devices"
        description={`Where you’re signed in. ${user.hasPassword ? 'Changing your' : 'Setting a'} password signs out every device but this one.`}
      >
        <Devices />
      </Section>
    </PageContentBlock>
  )
}
