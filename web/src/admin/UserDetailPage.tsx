import { useMutation, useQuery } from '@connectrpc/connect-query'
import { Avatar } from '@wisconsin-auv/ui/Avatar'
import { BackLink } from '@wisconsin-auv/ui/BackLink'
import { Badge } from '@wisconsin-auv/ui/Badge'
import { Button } from '@wisconsin-auv/ui/Button'
import { QueryError } from '@wisconsin-auv/ui/Callout'
import {
  DescriptionDetails,
  DescriptionList,
  DescriptionTerm,
} from '@wisconsin-auv/ui/DescriptionList'
import { Heading, Subheading } from '@wisconsin-auv/ui/Heading'
import LoadingSpinner, { PageSpinner } from '@wisconsin-auv/ui/LoadingSpinner'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { flash } from '@wisconsin-auv/ui/flash'
import { useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { PasskeyFacts, PasskeyIcon, RemovePasskeyAlert } from '@/components/Passkeys'
import { SessionsTable } from '@/components/SessionsTable'
import { When } from '@/components/When'
import { UserLink } from '@/components/UserLink'
import { AuditService } from '@/gen/wisconsinauv/auth/v1/audit_pb'
import type { Passkey } from '@/gen/wisconsinauv/auth/v1/passkey_pb'
import { SessionService } from '@/gen/wisconsinauv/auth/v1/session_pb'
import { UserService, type User } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { useUser } from '@/lib/auth'
import { summarize } from '@/lib/audit'
import { userActivity } from '@/lib/pageData'
import { passkeyName } from '@/lib/passkeys'
import { invalidateService } from '@/lib/queryClient'
import { useRevokeSession } from '@/lib/sessions'
import { UserAttributes } from './UserAttributes'
import { UserAccess } from './UserAccess'
import { UserActions } from './UserActions'
import { UserBadges } from './UsersPage'

function Sessions({ user }: { user: User }) {
  const { data, isPending, error } = useQuery(SessionService.method.listSessions, {
    userId: user.id,
  })
  const revoke = useRevokeSession()
  if (isPending) return <LoadingSpinner className="mt-6 size-6 text-gray-500" />
  if (error) return <QueryError title="Could not load sessions" error={error} className="mt-6" />
  if (data.sessions.length === 0) {
    return <p className="mt-4 text-sm/6 text-zinc-500 dark:text-zinc-400">Not signed in</p>
  }
  return (
    <SessionsTable
      sessions={data.sessions}
      onRevoke={(s) => revoke.mutate({ id: s.id })}
      revoking={revoke.isPending ? revoke.variables?.id : undefined}
      className="mt-4"
    />
  )
}

function Passkeys({ user }: { user: User }) {
  const { data, isPending, error } = useQuery(UserService.method.listUserPasskeys, {
    userId: user.id,
  })
  const [removing, setRemoving] = useState<Passkey>()
  const remove = useMutation(UserService.method.removeUserPasskey, {
    onSuccess: async () => {
      await Promise.all([invalidateService(UserService), invalidateService(AuditService)])
      setRemoving(undefined)
      flash.success('Passkey removed')
    },
  })
  if (isPending) return <LoadingSpinner className="mt-6 size-6 text-gray-500" />
  if (error) return <QueryError title="Could not load passkeys" error={error} className="mt-6" />
  return (
    <>
      {data.passkeys.length === 0 ? (
        <p className="mt-4 text-sm/6 text-zinc-500 dark:text-zinc-400">No passkeys</p>
      ) : (
        <ul className="mt-4 divide-y divide-zinc-950/5 text-sm/6 dark:divide-white/5">
          {data.passkeys.map((p) => (
            <li key={p.id} className="flex items-center gap-3 py-2.5">
              <PasskeyIcon passkey={p} />
              <div className="min-w-0 flex-1">
                <span className="text-zinc-950 dark:text-white">{passkeyName(p)}</span>
                <div className="text-zinc-500 dark:text-zinc-400">
                  <PasskeyFacts passkey={p} />
                </div>
              </div>
              <Button
                plain
                onClick={() => {
                  remove.reset()
                  setRemoving(p)
                }}
                aria-label={`Remove ${passkeyName(p)}`}
              >
                Remove
              </Button>
            </li>
          ))}
        </ul>
      )}
      <RemovePasskeyAlert
        passkey={removing}
        onClose={() => setRemoving(undefined)}
        onConfirm={(p) => remove.mutate({ userId: user.id, passkeyId: p.id })}
        description={() =>
          `${user.name} can’t sign in with it after this. They stay signed in where they are now, so end their sessions too if it isn’t theirs.`
        }
        busy={remove.isPending}
        error={remove.error}
      />
    </>
  )
}

function Activity({ user }: { user: User }) {
  const { data, isPending, error } = useQuery(
    AuditService.method.listAuditLog,
    userActivity(user.id),
  )
  if (isPending) return <LoadingSpinner className="mt-6 size-6 text-gray-500" />
  if (error) return <QueryError title="Could not load activity" error={error} className="mt-6" />
  if (data.entries.length === 0) {
    return <p className="mt-4 text-sm/6 text-zinc-500 dark:text-zinc-400">No changes yet</p>
  }
  return (
    <ul className="mt-4 divide-y divide-zinc-950/5 text-sm/6 dark:divide-white/5">
      {data.entries.map((e) => (
        <li key={String(e.id)} className="flex flex-wrap items-center gap-x-3 py-2.5">
          <span className="font-mono text-xs text-zinc-950 dark:text-white">{e.action}</span>
          <span className="min-w-0 flex-1 truncate text-zinc-500 dark:text-zinc-400">
            {summarize(e.details)}
          </span>
          <span className="flex items-center gap-2 text-zinc-500 dark:text-zinc-400">
            <UserLink user={e.actor} fallback={e.actorName || 'System'} />
            <span>
              · <When at={e.at} />
            </span>
          </span>
        </li>
      ))}
    </ul>
  )
}

export function UserDetailPage() {
  const { id } = useParams()
  const me = useUser()
  const navigate = useNavigate()
  const { data, isPending, error } = useQuery(UserService.method.listUsers, {})
  const user = data?.users.find((u) => u.id === id)
  const self = user?.id === me?.id

  return (
    <PageContentBlock title={`${user?.name ?? 'User'} · Admin · Wisconsin AUV Auth`}>
      <BackLink to="/admin/users">Users</BackLink>

      {isPending ? (
        <PageSpinner />
      ) : error ? (
        <QueryError title="Could not load the user" error={error} className="mt-8" />
      ) : !user ? (
        <p className="py-16 text-center text-sm/6 text-zinc-500 dark:text-zinc-400">
          User not found
        </p>
      ) : (
        <>
          <div className="mt-4 flex flex-wrap items-center justify-between gap-4">
            <div className="flex min-w-0 items-center gap-4">
              <Avatar seed={user.id} className={user.disabled ? 'size-12 grayscale' : 'size-12'} />
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <Heading>{user.name}</Heading>
                  <UserBadges user={user} self={self} />
                </div>
                <p className="truncate text-sm/6 text-zinc-500 dark:text-zinc-400">
                  @{user.username} · {user.email}
                </p>
              </div>
            </div>
            {!self && <UserActions user={user} onDeleted={() => void navigate('/admin/users')} />}
          </div>

          <DescriptionList className="mt-10">
            <DescriptionTerm>Joined</DescriptionTerm>
            <DescriptionDetails>
              <When at={user.createdAt} />
            </DescriptionDetails>
            <DescriptionTerm>Last sign-in</DescriptionTerm>
            <DescriptionDetails>
              <When at={user.lastLoginAt} empty="Never" />
            </DescriptionDetails>
            <DescriptionTerm>Sign-in</DescriptionTerm>
            <DescriptionDetails>
              <span className="flex flex-wrap gap-1.5">
                {user.hasPassword && <Badge>Password</Badge>}
                {user.slackLinked && <Badge>Slack</Badge>}
                {user.hasPasskey && <Badge>Passkey</Badge>}
                {!user.hasPassword && !user.slackLinked && !user.hasPasskey && '—'}
              </span>
            </DescriptionDetails>
            {user.pendingEmail && (
              <>
                <DescriptionTerm>Pending email</DescriptionTerm>
                <DescriptionDetails>{user.pendingEmail}</DescriptionDetails>
              </>
            )}
          </DescriptionList>

          <UserAttributes user={user} />

          <UserAccess key={user.id} user={user} />

          <section className="mt-12">
            <Subheading>Passkeys</Subheading>
            <Passkeys user={user} />
          </section>

          <section className="mt-12">
            <Subheading>Sessions</Subheading>
            <Sessions user={user} />
          </section>

          <section className="mt-12">
            <Subheading>Activity</Subheading>
            <Activity user={user} />
          </section>
        </>
      )}
    </PageContentBlock>
  )
}
